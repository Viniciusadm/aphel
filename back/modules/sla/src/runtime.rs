use std::collections::HashMap;
use std::sync::Arc;

use async_trait::async_trait;
use serde_json::Value;
use uuid::Uuid;

use crate::engine;
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::calendar::working_time::WorkingTime;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::shared::{Actor, JobContext, JobHandler};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;

pub(crate) const EVALUATE_JOB: &str = "sla.evaluate";
const EVALUATE_CRON: &str = "0 * * * * *";
const BATCH: u32 = 1_000;

pub(crate) fn evaluate_schedule() -> ScheduledJobDefinition {
    ScheduledJobDefinition::new(EVALUATE_JOB, EVALUATE_CRON)
        .expect("the SLA evaluation cron expression is valid")
        .with_max_attempts(1)
}

pub(crate) struct Evaluate {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Evaluate {
    pub(crate) fn new(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Self {
        Self { pool, catalog }
    }

    async fn run(&self) -> Result<usize, AppError> {
        let scope = AccessScope::system();
        let ctx = Ctx::from_parts(
            &scope,
            self.pool.clone(),
            self.catalog.registry().await?,
            Arc::new(MySqlEventPublisher::new()),
            Arc::new(MySqlAuditLog::new()),
        );
        let now = chrono::Utc::now();
        let mut calendars: HashMap<(Option<Uuid>, Option<Uuid>), WorkingTime> = HashMap::new();
        let mut changed = 0;
        for mut clock in store::running(&self.pool, BATCH).await? {
            let key = (clock.calendar_id, clock.team_id);
            if let std::collections::hash_map::Entry::Vacant(entry) = calendars.entry(key) {
                entry.insert(engine::working(&ctx, clock.calendar_id, clock.team_id).await?);
            }
            let Some(working) = calendars.get(&key) else {
                continue;
            };
            let level = engine::level(working, &clock, now);
            if level == clock.level {
                continue;
            }
            let previous = std::mem::replace(&mut clock.level, level.to_owned());
            let mut tx = ctx.begin().await?;
            engine::announce(&mut tx, Actor::System, &mut clock, &previous, now).await?;
            store::save_clock(&mut tx, &clock, now).await?;
            tx.commit().await?;
            changed += 1;
        }
        Ok(changed)
    }
}

#[async_trait]
impl JobHandler for Evaluate {
    fn kind(&self) -> &str {
        EVALUATE_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let changed = self.run().await?;
        if changed > 0 {
            tracing::debug!(changed, "SLA levels updated");
        }
        Ok(())
    }
}

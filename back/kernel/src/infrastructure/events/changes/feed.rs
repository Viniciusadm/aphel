use std::collections::HashMap;
use std::sync::Arc;

use async_trait::async_trait;
use serde_json::Value;
use sqlx::MySqlPool;
use uuid::Uuid;

use crate::application::access::Authorizer;
use crate::application::fields::RecordTypeRegistry;
use crate::application::files::RecordAccessChecker;
use crate::application::jobs::ScheduledJobDefinition;
use crate::application::shared::{
    CHANGES_CONSUMER, CHANGES_MAX_PAGE as MAX_PAGE, CHANGES_PRUNE_CRON, CHANGES_PRUNE_JOB,
    CHANGES_RETENTION_HOURS as RETENTION_HOURS, ChangeFilter, ChangeResponse, ChangesPage,
    NewChange, change_audience, changed_fields,
};
use crate::application::shared::{
    DomainEvent, EventConsumer, JobContext, JobHandler, RecordRef, RecordType,
};
use crate::domain::access::{AccessScope, RecordScope};
use crate::errors::AppError;
use crate::infrastructure::records::MySqlRecordAccessChecker;

pub struct ChangeFeedConsumer {
    pool: MySqlPool,
}

impl ChangeFeedConsumer {
    pub fn shared(pool: MySqlPool) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool })
    }
}

#[async_trait]
impl EventConsumer for ChangeFeedConsumer {
    fn name(&self) -> &str {
        CHANGES_CONSUMER
    }

    fn accepts(&self, _event_type: &str) -> bool {
        true
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        super::insert(
            &self.pool,
            NewChange {
                event_id: event.id.to_string(),
                event_type: event.event_type.clone(),
                record_type: event
                    .record
                    .as_ref()
                    .map(|record| record.record_type.as_str().to_owned()),
                record_id: event
                    .record
                    .as_ref()
                    .map(|record| record.record_id.to_string()),
                audience_user_id: change_audience(&event.payload),
                fields: changed_fields(&event.payload),
                occurred_at: event.occurred_at.naive_utc(),
            },
        )
        .await
    }
}

pub fn changes_prune_schedule() -> ScheduledJobDefinition {
    ScheduledJobDefinition::new(CHANGES_PRUNE_JOB, CHANGES_PRUNE_CRON)
        .expect("the change feed prune cron expression is valid")
        .with_max_attempts(1)
}

pub struct ChangesPruneHandler {
    pool: MySqlPool,
}

impl ChangesPruneHandler {
    pub fn shared(pool: MySqlPool) -> Arc<dyn JobHandler> {
        Arc::new(Self { pool })
    }
}

#[async_trait]
impl JobHandler for ChangesPruneHandler {
    fn kind(&self) -> &str {
        CHANGES_PRUNE_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let pruned = super::prune(&self.pool, RETENTION_HOURS).await?;
        tracing::info!(pruned, "change feed prune finished");
        Ok(())
    }
}

pub async fn current_seq(pool: &MySqlPool) -> Result<u64, AppError> {
    super::latest_seq(pool).await
}

pub async fn page(
    pool: &MySqlPool,
    registry: &Arc<RecordTypeRegistry>,
    scope: &AccessScope,
    filter: &ChangeFilter,
    since: u64,
    limit: u32,
) -> Result<ChangesPage, AppError> {
    let oldest = super::oldest_seq(pool, filter).await?;
    let reset = since > 0 && oldest.is_some_and(|oldest| oldest > since + 1);
    let rows = super::after(pool, filter, since, limit.clamp(1, MAX_PAGE)).await?;
    let checker = MySqlRecordAccessChecker::new(pool.clone(), registry.clone());
    let mut readable_types: HashMap<String, Option<RecordScope>> = HashMap::new();
    let mut next = since;
    let mut data = Vec::with_capacity(rows.len());
    for row in rows {
        next = row.seq;
        if let Some(record_type) = &row.record_type {
            let reach = match readable_types.get(record_type) {
                Some(reach) => *reach,
                None => {
                    let reach = registry
                        .require(record_type)
                        .ok()
                        .and_then(|definition| scope.require(&definition.read_permission).ok());
                    readable_types.insert(record_type.clone(), reach);
                    reach
                }
            };
            let Some(reach) = reach else {
                continue;
            };
            if reach != RecordScope::Organization {
                let record = row
                    .record_id
                    .as_deref()
                    .and_then(|id| Uuid::parse_str(id).ok())
                    .zip(RecordType::parse(record_type).ok())
                    .map(|(id, record_type)| RecordRef::new(record_type, id));
                let visible = match (&record, registry.require(record_type)) {
                    (Some(record), Ok(definition)) => checker
                        .can_with(scope, record, &definition.read_permission)
                        .await
                        .unwrap_or(false),
                    _ => false,
                };
                if !visible {
                    continue;
                }
            }
        }
        data.push(ChangeResponse::from(row));
    }
    Ok(ChangesPage { data, next, reset })
}

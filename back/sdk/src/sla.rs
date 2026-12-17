use std::sync::Arc;

use async_trait::async_trait;

use aphel_kernel::application::shared::RecordRef;
use aphel_kernel::database::transaction::Tx;
use aphel_kernel::modules::Services;

use crate::{AppError, Ctx};

pub const KEY: &str = "sla";
pub const METRIC_FIRST_RESPONSE: &str = "first_response";
pub const METRIC_RESOLUTION: &str = "resolution";
pub const METRICS: [&str; 2] = [METRIC_FIRST_RESPONSE, METRIC_RESOLUTION];
pub const SLA_WARNING: &str = "sla.warning";
pub const SLA_BREACHED: &str = "sla.breached";
pub const LEVEL_NORMAL: &str = "normal";
pub const LEVEL_WARNING: &str = "warning";
pub const LEVEL_CRITICAL: &str = "critical";
pub const LEVEL_BREACHED: &str = "breached";

#[async_trait]
pub trait SlaMilestones: Send + Sync {
    async fn reach(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        record: &RecordRef,
        metric: &str,
    ) -> Result<(), AppError>;
}

pub fn milestones(services: &Services) -> Option<Arc<dyn SlaMilestones>> {
    services.get::<dyn SlaMilestones>()
}

pub trait SlaExemption: Send + Sync {
    fn exempt(&self, record_type: &str, values: &serde_json::Value, metric: &str) -> bool;
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SlaClockView {
    pub record_id: uuid::Uuid,
    pub metric: String,
    pub due_at: chrono::DateTime<chrono::Utc>,
    pub level: String,
    pub paused: bool,
}

#[async_trait]
pub trait SlaReader: Send + Sync {
    async fn running(
        &self,
        pool: &aphel_kernel::database::Db,
        record_type: &str,
        limit: u32,
    ) -> Result<Vec<SlaClockView>, AppError>;
}

pub fn reader(services: &Services) -> Option<Arc<dyn SlaReader>> {
    services.get::<dyn SlaReader>()
}

pub fn level_rank(level: &str) -> u8 {
    match level {
        LEVEL_BREACHED => 3,
        LEVEL_CRITICAL => 2,
        LEVEL_WARNING => 1,
        _ => 0,
    }
}

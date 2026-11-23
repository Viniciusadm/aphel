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

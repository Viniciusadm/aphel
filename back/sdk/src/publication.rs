use std::sync::Arc;

use async_trait::async_trait;

use aphel_kernel::application::shared::RecordRef;
use aphel_kernel::database::transaction::Tx;
use aphel_kernel::modules::Services;

use crate::{AppError, Ctx};

#[async_trait]
pub trait Publisher: Send + Sync {
    async fn publish_in_tx(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        record: &RecordRef,
        reason: &str,
    ) -> Result<(), AppError>;
}

pub fn publisher(services: &Services) -> Option<Arc<dyn Publisher>> {
    services.get::<dyn Publisher>()
}

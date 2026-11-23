use std::sync::Arc;

use async_trait::async_trait;

pub use aphel_contract_dependencies::*;

use aphel_kernel::application::shared::RecordRef;
use aphel_kernel::database::transaction::Tx;

use crate::{AppError, Ctx};

#[async_trait]
pub trait DependencyWriter: Send + Sync {
    async fn add(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        record: &RecordRef,
        depends_on: &RecordRef,
    ) -> Result<(), AppError>;

    async fn depends_on(
        &self,
        ctx: &Ctx<'_>,
        record: &RecordRef,
    ) -> Result<Vec<RecordRef>, AppError>;

    async fn dependents(
        &self,
        ctx: &Ctx<'_>,
        record: &RecordRef,
    ) -> Result<Vec<RecordRef>, AppError>;
}

pub fn writer(ctx: &Ctx<'_>) -> Option<Arc<dyn DependencyWriter>> {
    ctx.services().get::<dyn DependencyWriter>()
}

pub fn writer_in(services: &aphel_kernel::modules::Services) -> Option<Arc<dyn DependencyWriter>> {
    services.get::<dyn DependencyWriter>()
}

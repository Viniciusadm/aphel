use async_trait::async_trait;

use crate::{AppError, Ctx};

#[async_trait]
pub trait RecordCreationGuard: Send + Sync {
    async fn reserved_by(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
    ) -> Result<Option<String>, AppError>;
}

pub async fn creation_reserved_by(
    ctx: &Ctx<'_>,
    record_type: &str,
) -> Result<Option<String>, AppError> {
    for guard in ctx.app().contributions::<dyn RecordCreationGuard>() {
        if let Some(owner) = guard.reserved_by(ctx, record_type).await? {
            return Ok(Some(owner));
        }
    }
    Ok(None)
}

use uuid::Uuid;

use aphel_kernel::application::access::Authorizer;
use aphel_kernel::application::record_sharing::{RecordDirectory, record_not_found};
use aphel_kernel::application::shared::RecordRef;
use aphel_kernel::infrastructure::record_sharing::MySqlRecordDirectory;

use crate::{AppError, Ctx};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RecordAccess {
    Read,
    Update,
}

pub async fn accessible_record(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: &str,
    access: RecordAccess,
) -> Result<RecordRef, AppError> {
    let definition = ctx.registry().require(record_type)?;
    if !crate::records::enabled(ctx, &definition.record_type) {
        return Err(record_not_found());
    }
    let permission = match access {
        RecordAccess::Read => &definition.read_permission,
        RecordAccess::Update => definition
            .update_permission
            .as_ref()
            .unwrap_or(&definition.read_permission),
    };
    let visibility = ctx.scope.record_filter(permission)?;
    let id = Uuid::parse_str(record_id.trim()).map_err(|_| record_not_found())?;
    MySqlRecordDirectory::new(ctx.pool().clone())
        .header(ctx.scope, definition, &visibility, id)
        .await?
        .ok_or_else(record_not_found)?;
    Ok(RecordRef::new(definition.record_type.clone(), id))
}

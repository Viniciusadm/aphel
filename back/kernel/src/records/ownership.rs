use serde_json::Value;

use crate::application::access::PERMISSION_DENIED;
use crate::application::fields::{EntityDefinition, RecordWrite, WriteMode};
use crate::database::transaction::Tx;
use crate::domain::UserId;
use crate::domain::access::{AccessScope, RecordScope};
use crate::errors::AppError;

pub(crate) async fn check(
    tx: &mut Tx,
    scope: &AccessScope,
    definition: &EntityDefinition,
    write: &RecordWrite<'_>,
) -> Result<(), AppError> {
    if scope.is_system() || scope.service().is_some() {
        return Ok(());
    }
    let Some(column) = definition.owner_column.as_deref() else {
        return Ok(());
    };
    let field = definition
        .system_fields
        .iter()
        .find(|field| field.column == column && field.extension.is_none())
        .map_or(column, |field| field.key.as_str());
    if write.mode == WriteMode::Update && write.changed(field).is_none() {
        return Ok(());
    }
    let Some(owner) = write
        .values
        .get(field)
        .and_then(Value::as_str)
        .and_then(|value| UserId::new(value.to_owned()).ok())
    else {
        return Ok(());
    };
    if &owner == scope.user_id() {
        return Ok(());
    }
    let permission = match write.mode {
        WriteMode::Create => definition.create_permission.clone(),
        WriteMode::Update => definition.update_permission.clone(),
    }
    .unwrap_or_else(|| definition.read_permission.clone());
    let allowed = match scope.scope_for(&permission) {
        Some(RecordScope::Organization) => true,
        Some(RecordScope::Team) => {
            crate::records::store::ownership::belongs_to_any_team(tx, &owner, scope.team_ids())
                .await?
        }
        Some(RecordScope::Own) | None => false,
    };
    if allowed {
        return Ok(());
    }
    Err(AppError::forbidden_code(
        PERMISSION_DENIED,
        "you can only assign this record to yourself or to someone within your access scope",
    ))
}

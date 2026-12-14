use std::collections::BTreeSet;

use serde::Serialize;
use serde_json::{Value, json};

use crate::manifest::{ManagedAction, ManagedRecordSpec};
use crate::registry;
use aphel_kernel::errors::{AppError, CodedKind};
use aphel_kernel::modules::HookCtx;
use aphel_kernel::records::{ChangedRecord, RemovedRecord};
use aphel_sdk::platform::application::fields::WriteMode;
use aphel_sdk::platform::application::shared::Actor;
use aphel_sdk::platform::domain::access::AccessScope;

pub const RECORD_MANAGED: &str = "record_managed";

#[derive(Debug, Clone, Serialize, utoipa::ToSchema)]
pub struct ManagedRecordPolicy {
    pub owner: String,
    pub owner_name: String,
    pub record_type: String,
    pub when_field: Option<String>,
    pub create: ManagedAction,
    pub delete: ManagedAction,
    pub archive: ManagedAction,
    pub fields: Vec<String>,
}

#[derive(Clone, Copy)]
pub(crate) enum Removal {
    Delete,
    Archive,
    Restore,
}

impl Removal {
    fn action(self, spec: &ManagedRecordSpec) -> ManagedAction {
        match self {
            Self::Delete => spec.delete,
            Self::Archive | Self::Restore => spec.archive,
        }
    }

    fn name(self) -> &'static str {
        match self {
            Self::Delete => "delete",
            Self::Archive => "archive",
            Self::Restore => "restore",
        }
    }
}

pub(crate) fn policies(snapshot: &registry::Snapshot) -> Vec<ManagedRecordPolicy> {
    snapshot
        .plugins
        .iter()
        .flat_map(|plugin| {
            plugin
                .manifest
                .managed_records
                .iter()
                .map(|spec| ManagedRecordPolicy {
                    owner: plugin.key.clone(),
                    owner_name: plugin.manifest.name.clone(),
                    record_type: spec.record_type.clone(),
                    when_field: spec.when_field.clone(),
                    create: spec.create,
                    delete: spec.delete,
                    archive: spec.archive,
                    fields: spec.fields.clone(),
                })
        })
        .collect()
}

fn specs<'a>(
    snapshot: &'a registry::Snapshot,
    record_type: &'a str,
) -> impl Iterator<Item = (&'a str, &'a str, &'a ManagedRecordSpec)> + 'a {
    snapshot.plugins.iter().flat_map(move |plugin| {
        plugin
            .manifest
            .managed_records
            .iter()
            .filter(move |spec| spec.record_type == record_type)
            .map(|spec| (plugin.key.as_str(), plugin.manifest.name.as_str(), spec))
    })
}

fn by_person(scope: &AccessScope) -> bool {
    match Actor::from_scope(scope) {
        Actor::User(_) | Actor::ApiToken(_) => true,
        Actor::Service { kind, .. } => kind == Actor::AUTOMATION,
        Actor::System => false,
    }
}

fn exempt(scope: &AccessScope, owner: &str) -> bool {
    scope.is_system() || scope.plugin_key() == Some(owner)
}

fn value<'a>(snapshot: &'a Value, field: &str) -> Option<&'a Value> {
    snapshot
        .get("values")
        .and_then(|values| values.get(field))
        .or_else(|| {
            snapshot
                .get("custom_fields")
                .and_then(|values| values.get(field))
        })
}

fn filled(value: Option<&Value>) -> bool {
    match value {
        None | Some(Value::Null) => false,
        Some(Value::String(text)) => !text.trim().is_empty(),
        Some(Value::Array(items)) => !items.is_empty(),
        Some(_) => true,
    }
}

fn applies(spec: &ManagedRecordSpec, snapshots: &[&Value]) -> bool {
    match &spec.when_field {
        None => true,
        Some(field) => snapshots
            .iter()
            .any(|snapshot| filled(value(snapshot, field))),
    }
}

fn refused(owner: &str, name: &str, operation: &str, fields: Vec<String>) -> AppError {
    AppError::with_details(
        CodedKind::Conflict,
        RECORD_MANAGED,
        format!("this record is kept by {name} and cannot be changed here"),
        json!({ "owner": owner, "owner_name": name, "operation": operation, "fields": fields }),
    )
}

fn state(ctx: &HookCtx<'_>, record_type: &str, record_id: uuid::Uuid) -> Value {
    ctx.tx
        .record_states
        .get(&(record_type.to_owned(), record_id))
        .cloned()
        .unwrap_or(Value::Null)
}

fn changed_fields(changed: &ChangedRecord, before: &Value, proposed: &Value) -> BTreeSet<String> {
    let mut fields: BTreeSet<String> = changed
        .changes
        .iter()
        .map(|change| change.field.clone())
        .collect();
    for section in ["values", "custom_fields"] {
        let (Some(old), Some(new)) = (
            before.get(section).and_then(Value::as_object),
            proposed.get(section).and_then(Value::as_object),
        ) else {
            continue;
        };
        for (key, value) in new {
            let previous = old.get(key).unwrap_or(&Value::Null);
            if previous != value && (filled(Some(previous)) || filled(Some(value))) {
                fields.insert(key.clone());
            }
        }
    }
    fields
}

pub(crate) async fn validating(
    ctx: &mut HookCtx<'_>,
    changed: &ChangedRecord,
) -> Result<(), AppError> {
    if ctx.scope.is_system() {
        return Ok(());
    }
    let snapshot = registry::current(ctx.pool).await?;
    let record_type = changed.record_type.as_str();
    if specs(&snapshot, record_type).next().is_none() {
        return Ok(());
    }
    let state = state(ctx, record_type, changed.record.record_id);
    let before = state.get("before").cloned().unwrap_or(Value::Null);
    let mut proposed = state.get("proposed").cloned().unwrap_or(Value::Null);
    if proposed.is_null() {
        proposed = json!({ "values": changed.values });
    }
    for (owner, name, spec) in specs(&snapshot, record_type) {
        if exempt(ctx.scope, owner) {
            continue;
        }
        match changed.mode {
            WriteMode::Create => {
                let managed = applies(spec, &[&proposed, &changed.values]);
                if spec.create == ManagedAction::Owner && managed {
                    return Err(refused(owner, name, "create", Vec::new()));
                }
                if managed && spec.when_field.is_some() && by_person(ctx.scope) {
                    return Err(refused(
                        owner,
                        name,
                        "create",
                        spec.when_field.iter().cloned().collect(),
                    ));
                }
            }
            WriteMode::Update => {
                if !by_person(ctx.scope) || !applies(spec, &[&before, &proposed]) {
                    continue;
                }
                let locked: Vec<String> = changed_fields(changed, &before, &proposed)
                    .into_iter()
                    .filter(|field| spec.locks_field(field))
                    .collect();
                if !locked.is_empty() {
                    return Err(refused(owner, name, "update", locked));
                }
            }
        }
    }
    Ok(())
}

pub(crate) async fn removing(
    ctx: &mut HookCtx<'_>,
    removal: Removal,
    removed: &RemovedRecord,
) -> Result<(), AppError> {
    if ctx.scope.is_system() {
        return Ok(());
    }
    let snapshot = registry::current(ctx.pool).await?;
    let record_type = removed.record_type.as_str();
    let mut pending: Vec<(String, String, Option<String>)> = Vec::new();
    for (owner, name, spec) in specs(&snapshot, record_type) {
        if removal.action(spec) == ManagedAction::Owner && !exempt(ctx.scope, owner) {
            pending.push((owner.to_owned(), name.to_owned(), spec.when_field.clone()));
        }
    }
    if pending.is_empty() {
        return Ok(());
    }
    let mut before = state(ctx, record_type, removed.record.record_id)
        .get("before")
        .cloned()
        .unwrap_or(Value::Null);
    if before.is_null() {
        before = aphel_sdk::platform::records::snapshot::capture(
            ctx.tx,
            ctx.pool,
            &removed.registry,
            &removed.record,
        )
        .await?
        .unwrap_or(Value::Null);
    }
    for (owner, name, when_field) in pending {
        if when_field.is_none_or(|field| filled(value(&before, &field))) {
            return Err(refused(&owner, &name, removal.name(), Vec::new()));
        }
    }
    Ok(())
}

pub(crate) struct CreationGuard;

#[async_trait::async_trait]
impl aphel_sdk::records::RecordCreationGuard for CreationGuard {
    async fn reserved_by(
        &self,
        ctx: &aphel_sdk::Ctx<'_>,
        record_type: &str,
    ) -> Result<Option<String>, AppError> {
        if ctx.scope.is_system() {
            return Ok(None);
        }
        let snapshot = registry::current(ctx.pool()).await?;
        Ok(specs(&snapshot, record_type)
            .find(|(owner, _, spec)| {
                !exempt(ctx.scope, owner)
                    && spec.when_field.is_none()
                    && spec.create == ManagedAction::Owner
            })
            .map(|(_, name, _)| name.to_owned()))
    }
}

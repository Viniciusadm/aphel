use std::sync::Arc;
use std::time::Instant;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::manifest::RECORD_HOOKS;
use crate::registry::{self, LoadedPlugin};
use crate::runtime::{on_hook, scope_actor, wit};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    Effect, HookCtx, OperationEntry, OperationFuture, OperationHandler, OperationSpec, PluginHook,
    PluginHookCall, PluginHookDispatcher, PluginOperation, ProvidedEffect, RuntimeContribution,
    app, operation_input,
};
use aphel_kernel::records::RecordCtx;
use aphel_sdk::notifications::intern;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::{AccessScope, Permission};

const OPERATION_UNKNOWN: &str = "plugin_operation_unknown";
const OPERATION_NOT_DECLARED: &str = "plugin_operation_not_declared";
const OPERATION_TIMEOUT: &str = "plugin_operation_timeout";
const WRITE_IN_HOOK: &str = "plugin_write_in_hook";

struct ProvidedOperationHandler {
    plugin: Arc<LoadedPlugin>,
    key: String,
    read_only: bool,
    permission: Option<Permission>,
}

impl OperationHandler for ProvidedOperationHandler {
    fn call<'a>(&'a self, ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
        Box::pin(async move {
            let origin = ctx.scope.origin_scope();
            if let Some(permission) = &self.permission {
                origin.require(permission)?;
            }
            let output = crate::runtime::on_operation(
                &self.plugin,
                &origin,
                &self.key,
                &input.to_string(),
                self.read_only,
            )
            .await?;
            serde_json::from_str(&output).map_err(|_| {
                AppError::Internal(format!(
                    "the plugin {} answered operation {} with invalid JSON",
                    self.plugin.key, self.key
                ))
            })
        })
    }
}

pub fn provided_operations(plugin: &Arc<LoadedPlugin>) -> Result<Vec<OperationEntry>, AppError> {
    plugin
        .manifest
        .provides
        .operations
        .iter()
        .map(|operation| {
            let effect = match operation.effect {
                ProvidedEffect::Read => Effect::Read,
                ProvidedEffect::Write => Effect::Write,
                ProvidedEffect::External => Effect::External,
            };
            let mut spec = OperationSpec::read(intern(&operation.description));
            spec.effect = effect;
            spec.idempotent = operation.idempotent;
            spec.durable = operation.idempotent && effect != Effect::Read;
            spec.permission = operation.permission.as_deref().map(intern);
            spec.input_schema = operation.input_schema.clone();
            spec.output_schema = operation.output_schema.clone();
            if operation.ai {
                spec = spec.ai_tool();
            }
            let permission = operation
                .permission
                .as_ref()
                .map(|value| Permission::parse(value.clone()))
                .transpose()
                .map_err(|_| {
                    AppError::validation_code(
                        "plugin_operation_permission_invalid",
                        format!("operation {} requires an invalid permission", operation.key),
                    )
                })?;
            Ok(OperationEntry::runtime(
                intern(&operation.key),
                spec,
                Arc::new(ProvidedOperationHandler {
                    plugin: plugin.clone(),
                    key: operation.key.clone(),
                    read_only: effect == Effect::Read,
                    permission,
                }),
            ))
        })
        .collect()
}

struct ContributionHandler {
    plugin: Arc<LoadedPlugin>,
    point: String,
    name: String,
}

impl OperationHandler for ContributionHandler {
    fn call<'a>(&'a self, ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
        Box::pin(async move {
            call_contribution(&self.plugin, ctx, &self.point, &self.name, &input).await
        })
    }
}

pub fn provided_contributions(plugin: &Arc<LoadedPlugin>) -> Vec<RuntimeContribution> {
    plugin
        .manifest
        .contribute
        .iter()
        .map(|contribution| {
            RuntimeContribution::new(
                crate::KEY,
                intern(&contribution.point),
                intern(&contribution.name),
                contribution.title.clone(),
                contribution.data.clone(),
                Arc::new(ContributionHandler {
                    plugin: plugin.clone(),
                    point: contribution.point.clone(),
                    name: contribution.name.clone(),
                }),
            )
            .from_source(plugin.key.clone())
        })
        .collect()
}

pub async fn call_contribution(
    plugin: &Arc<LoadedPlugin>,
    ctx: &Ctx<'_>,
    point: &str,
    name: &str,
    input: &Value,
) -> Result<Value, AppError> {
    let declared = plugin
        .manifest
        .contribute
        .iter()
        .any(|contribution| contribution.point == point && contribution.name == name);
    if !declared {
        return Err(AppError::not_found_code(
            "plugin_contribution_unknown",
            format!(
                "plugin {} does not contribute {name} to {point}",
                plugin.key
            ),
        ));
    }
    let output =
        crate::runtime::on_contribution(plugin, ctx.scope, point, name, &input.to_string()).await?;
    serde_json::from_str(&output).map_err(|_| {
        AppError::Internal(format!(
            "the plugin {} answered contribution {name} with invalid JSON",
            plugin.key
        ))
    })
}

pub struct HostCatalogData {
    pub hooks: Vec<&'static str>,
    pub operations: Vec<&'static str>,
    pub snapshot: Arc<registry::Snapshot>,
}

impl HostCatalogData {
    pub fn points(&self) -> Vec<crate::manifest::CatalogPoint<'_>> {
        self.snapshot
            .plugins
            .iter()
            .flat_map(|plugin| plugin.manifest.catalog_points())
            .collect()
    }
}

pub fn host_catalog() -> HostCatalogData {
    let app = app();
    let mut hooks: Vec<&'static str> = RECORD_HOOKS.to_vec();
    hooks.extend(
        app.all_contributions::<PluginHook>()
            .into_iter()
            .map(|(_, hook)| hook.key),
    );
    let operations = app
        .all_contributions::<PluginOperation>()
        .into_iter()
        .map(|(_, operation)| operation.key)
        .collect();
    HostCatalogData {
        hooks,
        operations,
        snapshot: registry::cached(),
    }
}

#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct HookCatalogEntry {
    pub key: &'static str,
    pub module: &'static str,
    pub record_type: &'static str,
    pub kind: &'static str,
    pub description: &'static str,
    pub enabled: bool,
}

#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct HostOperationResponse {
    pub key: &'static str,
    pub module: &'static str,
    pub description: &'static str,
    pub writes: bool,
    pub durable: bool,
    pub external_query: bool,
    pub enabled: bool,
}

#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct PointCatalogEntry {
    pub key: String,
    pub plugin: String,
    pub description: String,
    pub backend: bool,
    #[schema(value_type = Option<Object>)]
    pub data_schema: Option<Value>,
    #[schema(value_type = Option<Object>)]
    pub input_schema: Option<Value>,
    #[schema(value_type = Option<Object>)]
    pub output_schema: Option<Value>,
}

#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct SlotCatalogEntry {
    pub key: String,
    pub plugin: String,
    pub description: String,
}

#[derive(Debug, Serialize, utoipa::ToSchema)]
pub struct HostCatalogResponse {
    pub hooks: Vec<HookCatalogEntry>,
    pub operations: Vec<HostOperationResponse>,
    pub points: Vec<PointCatalogEntry>,
    pub slots: Vec<SlotCatalogEntry>,
}

pub fn host_catalog_response() -> HostCatalogResponse {
    let app = app();
    let mut hooks: Vec<HookCatalogEntry> = RECORD_HOOKS
        .iter()
        .map(|key| HookCatalogEntry {
            key,
            module: crate::KEY,
            record_type: "*",
            kind: record_hook_kind(key),
            description: "Generic record pipeline hook",
            enabled: true,
        })
        .collect();
    hooks.extend(
        app.all_contributions::<PluginHook>()
            .into_iter()
            .filter(|(module, _)| *module != crate::KEY)
            .map(|(module, hook)| HookCatalogEntry {
                key: hook.key,
                module,
                record_type: hook.record_type,
                kind: hook.kind.as_str(),
                description: hook.description,
                enabled: app.is_enabled(module),
            }),
    );
    let snapshot = registry::cached();
    hooks.extend(snapshot.plugins.iter().flat_map(|plugin| {
        plugin
            .manifest
            .hooks
            .declare
            .iter()
            .map(|hook| HookCatalogEntry {
                key: intern(&hook.key),
                module: intern(&plugin.key),
                record_type: intern(&hook.record_type),
                kind: intern(&hook.kind),
                description: intern(&hook.description),
                enabled: true,
            })
    }));
    let points = snapshot
        .plugins
        .iter()
        .flat_map(|plugin| {
            plugin
                .manifest
                .points
                .iter()
                .map(|point| PointCatalogEntry {
                    key: point.key.clone(),
                    plugin: plugin.key.clone(),
                    description: point.description.clone(),
                    backend: point.backend,
                    data_schema: point.data_schema.clone(),
                    input_schema: point.input_schema.clone(),
                    output_schema: point.output_schema.clone(),
                })
        })
        .collect();
    let slots = snapshot
        .plugins
        .iter()
        .flat_map(|plugin| {
            plugin.manifest.slots.iter().map(|slot| SlotCatalogEntry {
                key: slot.key.clone(),
                plugin: plugin.key.clone(),
                description: slot.description.clone(),
            })
        })
        .collect();
    let mut operations: Vec<HostOperationResponse> = app
        .all_contributions::<PluginOperation>()
        .into_iter()
        .map(|(module, operation)| HostOperationResponse {
            key: operation.key,
            module,
            description: operation.description,
            writes: operation.writes,
            durable: operation.durable,
            external_query: operation.external_query,
            enabled: app.is_enabled(module),
        })
        .collect();
    operations.sort_by(|left, right| left.key.cmp(right.key));
    HostCatalogResponse {
        hooks,
        operations,
        points,
        slots,
    }
}

fn record_hook_kind(key: &str) -> &'static str {
    match key {
        "record.saving" => "filter",
        "record.validating" | "record.deleting" | "record.archiving" => "veto",
        _ => "action",
    }
}

pub(crate) async fn invoke(
    plugin: &LoadedPlugin,
    scope: &AccessScope,
    in_transaction: bool,
    deadline: Instant,
    operation: &str,
    input_json: &str,
) -> Result<String, AppError> {
    if !plugin.manifest.uses_operation(operation) {
        return Err(AppError::forbidden_code(
            OPERATION_NOT_DECLARED,
            format!("the plugin does not declare the operation {operation} in `operations`"),
        ));
    }
    let Some(found) = app()
        .contributions::<PluginOperation>()
        .into_iter()
        .find(|candidate| candidate.key == operation)
    else {
        return Err(AppError::not_found_code(
            OPERATION_UNKNOWN,
            format!("the operation {operation} does not exist or its module is disabled"),
        ));
    };
    if found.writes && in_transaction {
        return Err(AppError::conflict_code(
            WRITE_IN_HOOK,
            "plugins cannot call writing operations inside a hook; do it when the matching event arrives",
        ));
    }
    let input: Value = if input_json.trim().is_empty() {
        Value::Object(Default::default())
    } else {
        serde_json::from_str(input_json)
            .map_err(|_| AppError::Validation("the plugin sent invalid JSON".to_owned()))?
    };
    let state = aphel_sdk::runtime()?;
    let ctx = state.ctx(scope).await?;
    let remaining = deadline.saturating_duration_since(Instant::now());
    if found.external_query && !found.idempotent {
        return external_query(plugin, &ctx, &found, input, remaining).await;
    }
    let output = tokio::time::timeout(remaining, found.invoke(&ctx, input))
        .await
        .map_err(|_| {
            AppError::unavailable_code(
                OPERATION_TIMEOUT,
                format!("the operation {operation} did not finish within the plugin call time"),
            )
        })??;
    Ok(output.to_string())
}

pub struct Dispatcher;

#[async_trait]
impl PluginHookDispatcher for Dispatcher {
    fn subscribed(&self, hook: &str, record_type: &str) -> bool {
        let snapshot = registry::cached();
        snapshot.version.is_none() || !snapshot.hook_subscribers(hook, record_type).is_empty()
    }

    async fn dispatch(
        &self,
        ctx: &mut HookCtx<'_>,
        call: PluginHookCall<'_>,
    ) -> Result<Vec<Value>, AppError> {
        let snapshot = registry::current(ctx.pool).await?;
        let call = wit::HookCall {
            hook: call.hook.to_owned(),
            record_type: call.record_type.to_owned(),
            record_id: call.record_id,
            mode: None,
            actor: scope_actor(ctx.scope),
            changes: Vec::new(),
            values_json: call.values.to_string(),
            custom_fields_json: "{}".to_owned(),
        };
        let subscribers = snapshot.hook_subscribers(&call.hook, &call.record_type);
        run_subscribers(&subscribers, ctx, call)
            .await
            .map(|(_, outcomes)| outcomes)
    }
}

pub(crate) async fn run_subscribers(
    subscribers: &[Arc<LoadedPlugin>],
    ctx: &mut HookCtx<'_>,
    mut call: wit::HookCall,
) -> Result<(String, Vec<Value>), AppError> {
    let mut outcomes = Vec::new();
    for plugin in subscribers {
        let outcome = on_hook(plugin, ctx, &call).await?;
        if let Ok(value @ Value::Object(_)) = serde_json::from_str::<Value>(&outcome.values_json)
            && value.as_object().is_some_and(|object| !object.is_empty())
        {
            call.values_json = merged(&call.values_json, &value);
            outcomes.push(value);
        }
    }
    Ok((call.values_json, outcomes))
}

fn merged(current: &str, patch: &Value) -> String {
    let mut base = serde_json::from_str::<Value>(current).unwrap_or_else(|_| json!({}));
    if let (Some(base), Some(patch)) = (base.as_object_mut(), patch.as_object()) {
        for (key, value) in patch {
            base.insert(key.clone(), value.clone());
        }
    }
    base.to_string()
}

#[derive(Deserialize)]
struct RecordTarget {
    record_type: String,
    id: Uuid,
}

fn archive<'a>(ctx: &'a Ctx<'_>, input: Value) -> aphel_kernel::modules::OperationFuture<'a> {
    Box::pin(async move {
        let target: RecordTarget = operation_input(input)?;
        let state = aphel_sdk::runtime()?;
        let handler = ctx.registry().handler(&target.record_type)?;
        handler
            .archive(&RecordCtx::from_runtime(ctx.scope, &state), target.id)
            .await?;
        Ok(json!({ "archived": true }))
    })
}

fn restore<'a>(ctx: &'a Ctx<'_>, input: Value) -> aphel_kernel::modules::OperationFuture<'a> {
    Box::pin(async move {
        let target: RecordTarget = operation_input(input)?;
        let state = aphel_sdk::runtime()?;
        let handler = ctx.registry().handler(&target.record_type)?;
        handler
            .restore(&RecordCtx::from_runtime(ctx.scope, &state), target.id)
            .await?;
        Ok(json!({ "restored": true }))
    })
}

pub fn record_operations() -> Vec<Arc<PluginOperation>> {
    vec![
        Arc::new(
            PluginOperation::write(
                "records.archive",
                "Archive a record (hides it from default lists; not a deletion): { record_type, id }. Supported by contact, company, deal and custom object (custom.*) records; other types fail with 422 record_operation_not_supported",
                archive,
            )
            .with_durable_mutations(),
        ),
        Arc::new(
            PluginOperation::write(
                "records.restore",
                "Unarchive an archived record (not a trash restore): { record_type, id }. Supported by contact, company, deal and custom object (custom.*) records; other types fail with 422 record_operation_not_supported",
                restore,
            )
            .with_durable_mutations(),
        ),
    ]
}

async fn external_query(
    plugin: &LoadedPlugin,
    ctx: &Ctx<'_>,
    operation: &PluginOperation,
    input: Value,
    remaining: std::time::Duration,
) -> Result<String, AppError> {
    use aphel_sdk::platform::application::shared::ExecutionContext;
    let execution = ExecutionContext::current().ok_or_else(|| {
        AppError::Internal("external plugin queries require an execution context".to_owned())
    })?;
    let hash = aphel_sdk::platform::application::files::sha256_hex(input.to_string().as_bytes());
    let authority_hash =
        aphel_sdk::platform::application::files::sha256_hex(format!("{:?}", ctx.scope).as_bytes());
    let execution_id = execution.id.to_string();
    let key = crate::store::external_queries::QueryKey {
        plugin_key: &plugin.key,
        execution_id: &execution_id,
        operation: operation.key,
        input_hash: &hash,
    };
    if !crate::store::external_queries::start(ctx.pool(), &key, &authority_hash).await? {
        let row = crate::store::external_queries::find(ctx.pool(), &key).await?;
        if row.authority_hash != authority_hash {
            return Err(AppError::forbidden_code(
                "plugin_query_authority_changed",
                "the authority of the cached external query has changed",
            ));
        }
        if row.status == "completed" {
            return Ok(row.output.unwrap_or(Value::Null).to_string());
        }
        return Err(AppError::conflict_code(
            "plugin_query_outcome_unknown",
            "the external query already started and has no completed result; it will not be called again automatically",
        ));
    }
    let result = tokio::time::timeout(remaining, operation.invoke(ctx, input))
        .await
        .map_err(|_| {
            AppError::unavailable_code(
                OPERATION_TIMEOUT,
                "the external query exceeded the plugin call time",
            )
        })?;
    match result {
        Ok(output) => {
            crate::store::external_queries::complete(ctx.pool(), &key, &output).await?;
            Ok(output.to_string())
        }
        Err(error) => {
            crate::store::external_queries::fail(ctx.pool(), &key).await?;
            Err(error)
        }
    }
}

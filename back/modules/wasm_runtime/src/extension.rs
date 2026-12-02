use std::sync::Arc;
use std::time::Instant;

use serde_json::Value;
use uuid::Uuid;

use crate::registry::{self, LoadedPlugin};
use crate::runtime::{scope_actor, wit};
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{HookCtx, app};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::state::runtime_pool;

pub const HOOK_NOT_DECLARED: &str = "plugin_hook_not_declared";
const HOOK_TIMEOUT: &str = "plugin_hook_timeout";
const MAX_HOOK_PAYLOAD_BYTES: usize = 64 * 1024;

pub(crate) async fn run_hook(
    plugin: &Arc<LoadedPlugin>,
    scope: &AccessScope,
    deadline: Instant,
    key: &str,
    record_type: Option<String>,
    record_id: Option<String>,
    values_json: &str,
) -> Result<String, AppError> {
    let Some(declared) = plugin.manifest.declared_hook(key) else {
        return Err(AppError::not_found_code(
            HOOK_NOT_DECLARED,
            format!("the plugin does not declare the hook {key} in [[hooks.declare]]"),
        ));
    };
    if values_json.len() > MAX_HOOK_PAYLOAD_BYTES {
        return Err(AppError::Validation(format!(
            "the hook payload exceeds {MAX_HOOK_PAYLOAD_BYTES} bytes"
        )));
    }
    let values: Value = if values_json.trim().is_empty() {
        Value::Object(Default::default())
    } else {
        serde_json::from_str(values_json)
            .map_err(|_| AppError::Validation("the plugin sent invalid JSON".to_owned()))?
    };
    if !values.is_object() {
        return Err(AppError::Validation(
            "the hook values must be a JSON object".to_owned(),
        ));
    }
    let record_type = record_type.unwrap_or_default();
    if declared.record_type != "*" && declared.record_type != record_type {
        return Err(AppError::Validation(format!(
            "the hook {key} is declared for {}",
            declared.record_type
        )));
    }
    let record_id = match record_id {
        Some(id) if record_type.is_empty() => {
            return Err(AppError::Validation(format!(
                "record_id {id} needs a record_type"
            )));
        }
        Some(id) => Uuid::parse_str(&id)
            .map_err(|_| AppError::Validation("the record id is invalid".to_owned()))?
            .to_string(),
        None => String::new(),
    };
    let pool = runtime_pool()?;
    let snapshot = registry::current(&pool).await?;
    let subscribers = snapshot.hook_subscribers(key, &record_type);
    if subscribers.is_empty() {
        return Ok(values.to_string());
    }
    let origin = scope.origin_scope();
    let call = wit::HookCall {
        hook: key.to_owned(),
        record_type,
        record_id,
        mode: None,
        actor: scope_actor(&origin),
        changes: Vec::new(),
        values_json: values.to_string(),
        custom_fields_json: "{}".to_owned(),
    };
    let filter = declared.kind == "filter";
    let remaining = deadline.saturating_duration_since(Instant::now());
    let mut tx = Tx::from(pool.begin().await?);
    let result = {
        let mut ctx = HookCtx::new(&mut tx, &pool, &origin, app().services(), crate::KEY);
        tokio::time::timeout(
            remaining,
            crate::bridge::run_subscribers(&subscribers, &mut ctx, call),
        )
        .await
        .map_err(|_| {
            AppError::unavailable_code(
                HOOK_TIMEOUT,
                format!("the subscribers of {key} did not finish within the plugin call time"),
            )
        })??
    };
    tx.commit().await?;
    Ok(if filter { result.0 } else { values.to_string() })
}

pub const POINT_NOT_OWNED: &str = "plugin_point_not_owned";
const CONTRIBUTION_TIMEOUT: &str = "plugin_contribution_timeout";

fn owned_point<'a>(
    plugin: &'a LoadedPlugin,
    point: &str,
) -> Result<&'a crate::manifest::PointSpec, AppError> {
    plugin.manifest.declared_point(point).ok_or_else(|| {
        AppError::forbidden_code(
            POINT_NOT_OWNED,
            format!("the plugin does not declare the point {point} in [[points]]"),
        )
    })
}

pub(crate) async fn contributions(
    plugin: &LoadedPlugin,
    point: &str,
) -> Result<Vec<wit::Contribution>, AppError> {
    owned_point(plugin, point)?;
    let snapshot = registry::current(&runtime_pool()?).await?;
    let mut found: Vec<wit::Contribution> = snapshot
        .plugins
        .iter()
        .flat_map(|contributor| {
            contributor
                .manifest
                .contribute
                .iter()
                .filter(|contribution| contribution.point == point)
                .map(|contribution| wit::Contribution {
                    plugin: contributor.key.clone(),
                    name: contribution.name.clone(),
                    title: contribution.title.clone(),
                    data_json: contribution.data.to_string(),
                })
        })
        .collect();
    found.sort_by(|left, right| {
        left.plugin
            .cmp(&right.plugin)
            .then(left.name.cmp(&right.name))
    });
    Ok(found)
}

pub(crate) async fn call_contribution(
    plugin: &LoadedPlugin,
    scope: &AccessScope,
    deadline: Instant,
    point: &str,
    contributor: &str,
    name: &str,
    input_json: &str,
) -> Result<String, AppError> {
    if !owned_point(plugin, point)?.backend {
        return Err(AppError::Validation(format!(
            "the point {point} only carries data; read it with contributions"
        )));
    }
    let input: Value = if input_json.trim().is_empty() {
        Value::Object(Default::default())
    } else {
        serde_json::from_str(input_json)
            .map_err(|_| AppError::Validation("the plugin sent invalid JSON".to_owned()))?
    };
    let snapshot = registry::current(&runtime_pool()?).await?;
    let target = snapshot.plugin(contributor).ok_or_else(|| {
        AppError::not_found_code(
            "plugin_contribution_unknown",
            format!("the plugin {contributor} is not installed or is disabled"),
        )
    })?;
    let state = aphel_sdk::runtime()?;
    let origin = scope.origin_scope();
    let ctx = state.ctx(&origin).await?;
    let remaining = deadline.saturating_duration_since(Instant::now());
    let output = tokio::time::timeout(
        remaining,
        crate::bridge::call_contribution(target, &ctx, point, name, &input),
    )
    .await
    .map_err(|_| {
        AppError::unavailable_code(
            CONTRIBUTION_TIMEOUT,
            format!(
                "the contribution {contributor}.{name} did not finish within the plugin call time"
            ),
        )
    })??;
    Ok(output.to_string())
}

use std::collections::{BTreeSet, HashMap};

use chrono::{DateTime, Utc};
use rust_decimal::Decimal;
use serde::Serialize;
use serde_json::json;
use uuid::Uuid;

use crate::provider::Protocol;
use crate::store::config as store;
use aphel_kernel::Ctx;
use aphel_kernel::domain::Secret;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::ai::{AiCapability, AiTier};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::audit::{DiffOptions, diff_changes};
use aphel_sdk::platform::application::secrets::{SecretKey, SecretVault};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType, ensure_version};
use aphel_sdk::platform::domain::access::{AccessScope, Permission};

pub(crate) const PROFILE_NOT_FOUND: &str = "ai_profile_not_found";
pub(crate) const PROFILE_NAME_TAKEN: &str = "ai_profile_name_taken";
pub(crate) const SECRET_OWNER: &str = "ai_profile";
pub(crate) const SECRET_NAME: &str = "api_key";
pub(crate) const PROFILE_RECORD_TYPE: RecordType = RecordType::from_static("ai.profile");
pub(crate) const ROUTING_RECORD_TYPE: RecordType = RecordType::from_static("ai.routing");
const MAX_PROFILES: usize = 20;
const MAX_MODELS: usize = 30;
const MAX_ROUTE_MODELS: usize = 5;

#[derive(Debug, Clone, PartialEq, Serialize)]
pub(crate) struct AiModel {
    pub(crate) id: Uuid,
    pub(crate) model: String,
    pub(crate) label: Option<String>,
    pub(crate) capabilities: Vec<AiCapability>,
    pub(crate) input_price: Option<Decimal>,
    pub(crate) output_price: Option<Decimal>,
    pub(crate) audio_minute_price: Option<Decimal>,
}

impl AiModel {
    pub(crate) fn supports(&self, capability: AiCapability) -> bool {
        self.capabilities.contains(&capability)
    }
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct AiProfile {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) protocol: Protocol,
    pub(crate) base_url: String,
    pub(crate) is_active: bool,
    pub(crate) models: Vec<AiModel>,
    pub(crate) key_configured: bool,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

#[derive(Serialize)]
struct ProfileSnapshot<'a> {
    name: &'a str,
    protocol: &'static str,
    base_url: &'a str,
    is_active: bool,
    models: &'a [AiModel],
}

impl AiProfile {
    fn snapshot(&self) -> ProfileSnapshot<'_> {
        ProfileSnapshot {
            name: &self.name,
            protocol: self.protocol.as_str(),
            base_url: &self.base_url,
            is_active: self.is_active,
            models: &self.models,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Route {
    pub(crate) target: String,
    pub(crate) model_ids: Vec<Uuid>,
    pub(crate) enabled: bool,
}

pub(crate) fn tier_target(tier: AiTier) -> String {
    format!("tier:{}", tier.as_str())
}

pub(crate) fn task_labels(
    task: &aphel_sdk::ai::AiTask,
) -> std::collections::BTreeMap<String, String> {
    [
        ("pt-BR".to_owned(), task.label_pt.to_owned()),
        ("en".to_owned(), task.label_en.to_owned()),
    ]
    .into()
}

pub(crate) fn task_target(task: &str) -> String {
    format!("task:{task}")
}

pub(crate) fn embedding_route_changed(
    tasks: &[std::sync::Arc<aphel_sdk::ai::AiTask>],
    before: &[Route],
    after: &[Route],
) -> bool {
    let first = |routes: &[Route], target: &str| {
        routes
            .iter()
            .find(|route| route.target == target)
            .and_then(|route| route.model_ids.first().copied())
    };
    std::iter::once(tier_target(AiTier::Embedding))
        .chain(
            tasks
                .iter()
                .filter(|task| task.tier == AiTier::Embedding)
                .map(|task| task_target(task.key)),
        )
        .any(|target| {
            let next = first(after, &target);
            next.is_some() && first(before, &target) != next
        })
}

#[derive(Debug, Clone, Default)]
pub(crate) struct ModelInput {
    pub(crate) model: String,
    pub(crate) label: Option<String>,
    pub(crate) capabilities: Vec<String>,
    pub(crate) input_price: Option<Decimal>,
    pub(crate) output_price: Option<Decimal>,
    pub(crate) audio_minute_price: Option<Decimal>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct SaveProfileCommand {
    pub(crate) name: Option<String>,
    pub(crate) protocol: Option<String>,
    pub(crate) base_url: Option<String>,
    pub(crate) api_key: Option<String>,
    pub(crate) is_active: Option<bool>,
    pub(crate) models: Option<Vec<ModelInput>>,
    pub(crate) ip: Option<String>,
    pub(crate) expected_updated_at: Option<DateTime<Utc>>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct RouteInput {
    pub(crate) target: String,
    pub(crate) model_ids: Vec<String>,
    pub(crate) enabled: bool,
}

pub(crate) fn secret_key(profile: Uuid) -> SecretKey {
    SecretKey::new(SECRET_OWNER, profile.to_string(), SECRET_NAME)
}

fn not_found() -> AppError {
    AppError::not_found_code(PROFILE_NOT_FOUND, "the AI provider was not found")
}

fn require_manage(ctx: &Ctx<'_>) -> Result<(), AppError> {
    ctx.scope.require(&Permission::SETTINGS_MANAGE).map(|_| ())
}

pub(crate) fn default_base_url(protocol: Protocol) -> &'static str {
    match protocol {
        Protocol::Anthropic => "https://api.anthropic.com",
        Protocol::OpenAiCompatible => "https://api.openai.com/v1",
        Protocol::Plugin(_) => "",
    }
}

pub(crate) async fn list(ctx: &Ctx<'_>) -> Result<Vec<AiProfile>, AppError> {
    let mut profiles = store::profiles(ctx.pool()).await?;
    let ids: Vec<String> = profiles
        .iter()
        .map(|profile| profile.id.to_string())
        .collect();
    let configured: BTreeSet<String> = ctx
        .secrets()?
        .configured(&AccessScope::system(), SECRET_OWNER, &ids)
        .await?
        .into_iter()
        .map(|key| key.owner_id)
        .collect();
    for profile in &mut profiles {
        profile.key_configured = configured.contains(&profile.id.to_string());
    }
    Ok(profiles)
}

pub(crate) async fn find(ctx: &Ctx<'_>, id: &str) -> Result<AiProfile, AppError> {
    let id = Uuid::parse_str(id.trim()).map_err(|_| not_found())?;
    list(ctx)
        .await?
        .into_iter()
        .find(|profile| profile.id == id)
        .ok_or_else(not_found)
}

pub(crate) async fn api_key(ctx: &Ctx<'_>, profile: Uuid) -> Result<Option<String>, AppError> {
    Ok(ctx
        .secrets()?
        .reveal(&AccessScope::system(), &secret_key(profile))
        .await?
        .map(|secret| secret.expose().to_owned())
        .filter(|key| !key.trim().is_empty()))
}

fn price(
    value: Option<Decimal>,
    field: String,
    violations: &mut Vec<FieldViolation>,
) -> Option<Decimal> {
    match value {
        Some(price) if price.is_sign_negative() || price > Decimal::from(10_000) => {
            violations.push(FieldViolation::new(field, "must be between 0 and 10000"));
            None
        }
        other => other,
    }
}

fn models(
    current: &[AiModel],
    inputs: &[ModelInput],
    violations: &mut Vec<FieldViolation>,
) -> Vec<AiModel> {
    if inputs.len() > MAX_MODELS {
        violations.push(FieldViolation::new(
            "models",
            format!("at most {MAX_MODELS} models"),
        ));
        return Vec::new();
    }
    let mut seen = BTreeSet::new();
    let mut out = Vec::new();
    for (index, input) in inputs.iter().enumerate() {
        let path = format!("models.{index}");
        let model = input.model.trim().to_owned();
        if model.is_empty() || model.chars().count() > 120 {
            violations.push(FieldViolation::new(
                format!("{path}.model"),
                "must have between 1 and 120 characters",
            ));
            continue;
        }
        if !seen.insert(model.clone()) {
            violations.push(FieldViolation::new(
                format!("{path}.model"),
                "this model is already listed",
            ));
            continue;
        }
        let mut capabilities = Vec::new();
        for (capability_index, value) in input.capabilities.iter().enumerate() {
            match AiCapability::parse(value) {
                Some(capability) if !capabilities.contains(&capability) => {
                    capabilities.push(capability)
                }
                Some(_) => {}
                None => violations.push(FieldViolation::new(
                    format!("{path}.capabilities.{capability_index}"),
                    "must be chat, tools, structured, embeddings, transcription or files",
                )),
            }
        }
        if capabilities.is_empty() {
            violations.push(FieldViolation::new(
                format!("{path}.capabilities"),
                "choose at least one capability",
            ));
        }
        out.push(AiModel {
            id: current
                .iter()
                .find(|existing| existing.model == model)
                .map_or_else(Uuid::now_v7, |existing| existing.id),
            label: input
                .label
                .as_deref()
                .map(str::trim)
                .filter(|label| !label.is_empty())
                .map(|label| label.chars().take(120).collect()),
            model,
            capabilities,
            input_price: price(input.input_price, format!("{path}.input_price"), violations),
            output_price: price(
                input.output_price,
                format!("{path}.output_price"),
                violations,
            ),
            audio_minute_price: price(
                input.audio_minute_price,
                format!("{path}.audio_minute_price"),
                violations,
            ),
        });
    }
    out
}

pub(crate) fn validated(
    mut profile: AiProfile,
    command: &SaveProfileCommand,
) -> Result<AiProfile, Vec<FieldViolation>> {
    let mut violations = Vec::new();
    if let Some(name) = &command.name {
        let name = name.split_whitespace().collect::<Vec<_>>().join(" ");
        if name.is_empty() || name.chars().count() > 80 {
            violations.push(FieldViolation::new(
                "name",
                "must have between 1 and 80 characters",
            ));
        } else {
            profile.name = name;
        }
    }
    if let Some(protocol) = &command.protocol {
        match Protocol::parse(protocol) {
            Some(protocol) => profile.protocol = protocol,
            None => violations.push(FieldViolation::new(
                "protocol",
                "must be anthropic, openai_compatible or plugin:<provider plugin>",
            )),
        }
    }
    if let Some(base_url) = &command.base_url {
        profile.base_url = base_url.trim().trim_end_matches('/').to_owned();
    }
    if profile.base_url.is_empty() {
        profile.base_url = default_base_url(profile.protocol).to_owned();
    }
    let plugin_without_url =
        matches!(profile.protocol, Protocol::Plugin(_)) && profile.base_url.is_empty();
    if !plugin_without_url
        && (!(profile.base_url.starts_with("https://") || profile.base_url.starts_with("http://"))
            || profile.base_url.chars().count() > 500)
    {
        violations.push(FieldViolation::new(
            "base_url",
            "must be an http or https address",
        ));
    }
    if let Some(is_active) = command.is_active {
        profile.is_active = is_active;
    }
    if let Some(inputs) = &command.models {
        profile.models = models(&profile.models, inputs, &mut violations);
    }
    if !violations.is_empty() {
        return Err(violations);
    }
    Ok(profile)
}

async fn apply(
    ctx: &Ctx<'_>,
    profile: AiProfile,
    command: &SaveProfileCommand,
) -> Result<AiProfile, AppError> {
    let profile = validated(profile, command)
        .map_err(|violations| AppError::invalid_fields("invalid AI provider", violations))?;
    if store::name_taken(ctx.pool(), &profile.name, Some(profile.id)).await? {
        return Err(AppError::conflict_code(
            PROFILE_NAME_TAKEN,
            "another AI provider already has this name",
        ));
    }
    Ok(profile)
}

async fn store_key(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    profile: Uuid,
    key: Option<&String>,
) -> Result<bool, AppError> {
    let Some(key) = key else {
        return Ok(false);
    };
    let vault = ctx.secrets()?;
    if key.trim().is_empty() {
        vault.remove(tx, ctx.scope, &secret_key(profile)).await?;
    } else {
        vault
            .store(
                tx,
                ctx.scope,
                &secret_key(profile),
                &Secret::new(key.trim()),
            )
            .await?;
    }
    Ok(true)
}

pub(crate) async fn create(
    ctx: &Ctx<'_>,
    command: SaveProfileCommand,
) -> Result<AiProfile, AppError> {
    require_manage(ctx)?;
    if store::profiles(ctx.pool()).await?.len() >= MAX_PROFILES {
        return Err(AppError::validation_code(
            "too_many_ai_profiles",
            format!("an organization can have at most {MAX_PROFILES} AI providers"),
        ));
    }
    if command.name.is_none() || command.protocol.is_none() {
        return Err(AppError::invalid_fields(
            "invalid AI provider",
            vec![FieldViolation::new(
                "name",
                "name and protocol are required",
            )],
        ));
    }
    let now = ctx.now();
    let blank = AiProfile {
        id: Uuid::now_v7(),
        name: String::new(),
        protocol: Protocol::OpenAiCompatible,
        base_url: String::new(),
        is_active: true,
        models: Vec::new(),
        key_configured: false,
        created_at: now,
        updated_at: now,
    };
    let profile = apply(ctx, blank, &command).await?;
    let mut tx = ctx.begin().await?;
    store::save_profile(&mut tx, &profile).await?;
    let key_changed = store_key(ctx, &mut tx, profile.id, command.api_key.as_ref()).await?;
    let mut changes = diff_changes(
        &serde_json::Value::Null,
        &profile.snapshot(),
        &DiffOptions::default(),
    )?;
    if key_changed {
        changes.push(key_change());
    }
    publish(
        ctx,
        &mut tx,
        &profile,
        "ai_profile.created",
        changes,
        command.ip,
    )
    .await?;
    tx.commit().await?;
    find(ctx, &profile.id.to_string()).await
}

fn key_change() -> aphel_sdk::platform::application::shared::FieldChange {
    aphel_sdk::platform::application::shared::FieldChange::new(
        "api_key",
        json!("[redacted]"),
        json!("[redacted]"),
    )
}

pub(crate) async fn update(
    ctx: &Ctx<'_>,
    id: &str,
    command: SaveProfileCommand,
) -> Result<AiProfile, AppError> {
    require_manage(ctx)?;
    let current = find(ctx, id).await?;
    ensure_version(command.expected_updated_at, current.updated_at)?;
    let mut profile = apply(ctx, current.clone(), &command).await?;
    profile.updated_at = ctx.now();
    let mut changes = diff_changes(
        &current.snapshot(),
        &profile.snapshot(),
        &DiffOptions::default(),
    )?;
    let mut tx = ctx.begin().await?;
    if store_key(ctx, &mut tx, profile.id, command.api_key.as_ref()).await? {
        changes.push(key_change());
    }
    if changes.is_empty() {
        return Ok(current);
    }
    store::save_profile(&mut tx, &profile).await?;
    publish(
        ctx,
        &mut tx,
        &profile,
        "ai_profile.updated",
        changes,
        command.ip,
    )
    .await?;
    tx.commit().await?;
    find(ctx, &profile.id.to_string()).await
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: &str, ip: Option<String>) -> Result<(), AppError> {
    require_manage(ctx)?;
    let profile = find(ctx, id).await?;
    let changes = diff_changes(
        &profile.snapshot(),
        &serde_json::Value::Null,
        &DiffOptions::default(),
    )?;
    let mut tx = ctx.begin().await?;
    ctx.secrets()?
        .remove_owner(&mut tx, ctx.scope, SECRET_OWNER, &profile.id.to_string())
        .await?;
    store::delete_profile(&mut tx, profile.id).await?;
    publish(ctx, &mut tx, &profile, "ai_profile.deleted", changes, ip).await?;
    tx.commit().await?;
    Ok(())
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    profile: &AiProfile,
    event_type: &'static str,
    changes: Vec<aphel_sdk::platform::application::shared::FieldChange>,
    ip: Option<String>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(PROFILE_RECORD_TYPE, profile.id),
            event_type,
            payload: json!({ "name": profile.name, "protocol": profile.protocol.as_str() }),
            changes,
            ip,
        },
    )
    .await
}

pub(crate) async fn routes(ctx: &Ctx<'_>) -> Result<HashMap<String, Route>, AppError> {
    Ok(store::routes(ctx.pool())
        .await?
        .into_iter()
        .map(|route| (route.target.clone(), route))
        .collect())
}

pub(crate) async fn replace_routes(
    ctx: &Ctx<'_>,
    inputs: Vec<RouteInput>,
    ip: Option<String>,
) -> Result<Vec<Route>, AppError> {
    require_manage(ctx)?;
    let profiles = list(ctx).await?;
    let tasks = aphel_sdk::ai::tasks(ctx);
    let routes = build_routes(&profiles, &tasks, &inputs)
        .map_err(|violations| AppError::invalid_fields("invalid AI routing", violations))?;
    let current: Vec<Route> = store::routes(ctx.pool()).await?;
    let snapshot = |routes: &[Route]| {
        routes
            .iter()
            .map(|route| {
                (
                    route.target.clone(),
                    json!({
                        "models": route.model_ids.iter().map(Uuid::to_string).collect::<Vec<_>>(),
                        "enabled": route.enabled,
                    }),
                )
            })
            .collect::<serde_json::Map<String, serde_json::Value>>()
    };
    let changes = diff_changes(
        &snapshot(&current),
        &snapshot(&routes),
        &DiffOptions::default(),
    )?;
    let reindex = embedding_route_changed(&tasks, &current, &routes);
    let mut tx = ctx.begin().await?;
    store::replace_routes(&mut tx, &routes).await?;
    if reindex && !aphel_sdk::ai::vector_sources(ctx).is_empty() {
        ctx.jobs()
            .enqueue(&mut tx, crate::vectors::reindex_job())
            .await?;
    }
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        &mut tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(ROUTING_RECORD_TYPE, Uuid::nil()),
            event_type: "ai_routing.updated",
            payload: json!({ "routes": routes.len() }),
            changes,
            ip,
        },
    )
    .await?;
    tx.commit().await?;
    Ok(routes)
}

pub(crate) fn build_routes(
    profiles: &[AiProfile],
    tasks: &[std::sync::Arc<aphel_sdk::ai::AiTask>],
    inputs: &[RouteInput],
) -> Result<Vec<Route>, Vec<FieldViolation>> {
    let known: HashMap<Uuid, &AiModel> = profiles
        .iter()
        .flat_map(|profile| profile.models.iter().map(|model| (model.id, model)))
        .collect();
    let tasks: HashMap<String, AiTier> = tasks
        .iter()
        .map(|task| (task.key.to_owned(), task.tier))
        .collect();
    let mut violations = Vec::new();
    let mut seen = BTreeSet::new();
    let mut routes = Vec::new();
    for (index, input) in inputs.iter().enumerate() {
        let path = format!("routes.{index}");
        let target = input.target.trim().to_owned();
        let tier = target
            .strip_prefix("tier:")
            .and_then(AiTier::parse)
            .or_else(|| {
                target
                    .strip_prefix("task:")
                    .and_then(|task| tasks.get(task).copied())
            });
        if tier.is_none() {
            violations.push(FieldViolation::new(
                format!("{path}.target"),
                "must be tier:<tier> or task:<known task>",
            ));
            continue;
        }
        if !seen.insert(target.clone()) {
            violations.push(FieldViolation::new(
                format!("{path}.target"),
                "listed twice",
            ));
            continue;
        }
        if input.model_ids.len() > MAX_ROUTE_MODELS {
            violations.push(FieldViolation::new(
                format!("{path}.model_ids"),
                format!("at most {MAX_ROUTE_MODELS} models"),
            ));
            continue;
        }
        let mut ids = Vec::new();
        for (model_index, raw) in input.model_ids.iter().enumerate() {
            let model = Uuid::parse_str(raw.trim())
                .ok()
                .and_then(|id| known.get(&id).copied());
            match model {
                Some(model) => {
                    if let Some(tier) = tier
                        && !model.supports(tier.capability())
                    {
                        violations.push(FieldViolation::new(
                            format!("{path}.model_ids.{model_index}"),
                            format!("{} cannot serve {}", model.model, tier.as_str()),
                        ));
                    }
                    if !ids.contains(&model.id) {
                        ids.push(model.id);
                    }
                }
                None => violations.push(FieldViolation::new(
                    format!("{path}.model_ids.{model_index}"),
                    "unknown model",
                )),
            }
        }
        routes.push(Route {
            target,
            model_ids: ids,
            enabled: input.enabled,
        });
    }
    if !violations.is_empty() {
        return Err(violations);
    }
    Ok(routes)
}

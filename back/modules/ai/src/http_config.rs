use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use rust_decimal::Decimal;
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::TAG;
use crate::gateway;
use crate::profiles::{
    self, AiModel, AiProfile, ModelInput, RouteInput, SaveProfileCommand, task_target, tier_target,
};
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::state::AppState;
use aphel_sdk::ai::AiTier;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, ClientInfo, IfMatch, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::Permission;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_profiles, create_profile))
        .routes(routes!(list_presets))
        .routes(routes!(update_profile, delete_profile))
        .routes(routes!(test_profile))
        .routes(routes!(get_routing, replace_routing))
}

#[derive(Debug, Serialize, Deserialize, ToSchema)]
pub(crate) struct AiModelBody {
    #[serde(default, skip_deserializing)]
    pub(crate) id: Option<String>,
    #[schema(example = "deepseek-v4-flash")]
    pub(crate) model: String,
    pub(crate) label: Option<String>,
    #[schema(example = json!(["chat", "tools", "structured"]))]
    pub(crate) capabilities: Vec<String>,
    #[schema(value_type = Option<String>, example = "0.27")]
    pub(crate) input_price: Option<Decimal>,
    #[schema(value_type = Option<String>, example = "1.10")]
    pub(crate) output_price: Option<Decimal>,
    #[schema(value_type = Option<String>, example = "0.003")]
    pub(crate) audio_minute_price: Option<Decimal>,
}

impl From<&AiModel> for AiModelBody {
    fn from(model: &AiModel) -> Self {
        Self {
            id: Some(model.id.to_string()),
            model: model.model.clone(),
            label: model.label.clone(),
            capabilities: model
                .capabilities
                .iter()
                .map(|capability| capability.as_str().to_owned())
                .collect(),
            input_price: model.input_price,
            output_price: model.output_price,
            audio_minute_price: model.audio_minute_price,
        }
    }
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct AiProfileResponse {
    pub(crate) id: String,
    #[schema(example = "DeepSeek")]
    pub(crate) name: String,
    #[schema(example = "openai_compatible")]
    pub(crate) protocol: String,
    #[schema(example = "https://api.deepseek.com")]
    pub(crate) base_url: String,
    pub(crate) is_active: bool,
    pub(crate) api_key_configured: bool,
    pub(crate) models: Vec<AiModelBody>,
    pub(crate) created_at: String,
    pub(crate) updated_at: String,
}

impl From<AiProfile> for AiProfileResponse {
    fn from(profile: AiProfile) -> Self {
        Self {
            id: profile.id.to_string(),
            name: profile.name,
            protocol: profile.protocol.as_str().to_owned(),
            base_url: profile.base_url,
            is_active: profile.is_active,
            api_key_configured: profile.key_configured,
            models: profile.models.iter().map(Into::into).collect(),
            created_at: profile
                .created_at
                .to_rfc3339_opts(chrono::SecondsFormat::Micros, true),
            updated_at: profile
                .updated_at
                .to_rfc3339_opts(chrono::SecondsFormat::Micros, true),
        }
    }
}

#[derive(Debug, Default, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct SaveAiProfileRequest {
    pub(crate) name: Option<String>,
    #[schema(example = "openai_compatible")]
    pub(crate) protocol: Option<String>,
    pub(crate) base_url: Option<String>,
    #[schema(example = "sk-...")]
    pub(crate) api_key: Option<String>,
    pub(crate) is_active: Option<bool>,
    pub(crate) models: Option<Vec<AiModelBody>>,
}

impl SaveAiProfileRequest {
    fn into_command(
        self,
        ip: Option<String>,
        expected_updated_at: Option<chrono::DateTime<chrono::Utc>>,
    ) -> SaveProfileCommand {
        SaveProfileCommand {
            name: self.name,
            protocol: self.protocol,
            base_url: self.base_url,
            api_key: self.api_key,
            is_active: self.is_active,
            models: self.models.map(|models| {
                models
                    .into_iter()
                    .map(|model| ModelInput {
                        model: model.model,
                        label: model.label,
                        capabilities: model.capabilities,
                        input_price: model.input_price,
                        output_price: model.output_price,
                        audio_minute_price: model.audio_minute_price,
                    })
                    .collect()
            }),
            ip,
            expected_updated_at,
        }
    }
}

#[derive(Debug, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct TestAiProfileRequest {
    pub(crate) model_id: Option<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct AiProfileTestResult {
    pub(crate) ok: bool,
    pub(crate) code: String,
    pub(crate) message: String,
}

#[derive(Debug, Serialize, Deserialize, ToSchema)]
pub(crate) struct AiRouteBody {
    #[schema(example = "tier:fast")]
    pub(crate) target: String,
    pub(crate) model_ids: Vec<String>,
    #[serde(default = "enabled_default")]
    pub(crate) enabled: bool,
}

fn enabled_default() -> bool {
    true
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct AiTaskInfo {
    #[schema(example = "ai.summary")]
    pub(crate) key: String,
    #[schema(example = "strong")]
    pub(crate) tier: String,
    #[schema(example = json!({"pt-BR": "Resumo do registro", "en": "Record summary"}))]
    pub(crate) labels: std::collections::BTreeMap<String, String>,
    pub(crate) enabled: bool,
    pub(crate) model_ids: Vec<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct AiRouting {
    pub(crate) tiers: Vec<AiRouteBody>,
    pub(crate) tasks: Vec<AiTaskInfo>,
}

#[derive(Debug, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct ReplaceAiRoutingRequest {
    pub(crate) routes: Vec<AiRouteBody>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct AiProviderPreset {
    #[schema(example = "anthropic")]
    pub(crate) key: String,
    #[schema(example = "Anthropic (Claude)")]
    pub(crate) name: String,
    #[schema(value_type = Object, example = json!({ "pt-BR": "Anthropic (Claude)", "en": "Anthropic (Claude)" }))]
    pub(crate) label: std::collections::BTreeMap<String, String>,
    #[schema(example = "anthropic")]
    pub(crate) protocol: String,
    #[schema(example = "https://api.anthropic.com")]
    pub(crate) base_url: String,
    #[schema(example = "https://console.anthropic.com/settings/keys")]
    pub(crate) key_url: Option<String>,
    pub(crate) requires_key: bool,
    pub(crate) models: Vec<AiModelBody>,
    #[schema(example = "ai_anthropic")]
    pub(crate) plugin: Option<String>,
}

fn preset_of(
    contribution: &aphel_kernel::modules::RuntimeContribution,
) -> Option<AiProviderPreset> {
    let data = &contribution.data;
    let text = |key: &str| {
        data.get(key)
            .and_then(serde_json::Value::as_str)
            .map(str::trim)
            .filter(|value| !value.is_empty())
            .map(str::to_owned)
    };
    let protocol = match text("protocol").as_deref() {
        Some("anthropic") => crate::provider::Protocol::Anthropic,
        Some("openai_compatible") => crate::provider::Protocol::OpenAiCompatible,
        Some("plugin") | None => crate::provider::Protocol::plugin(contribution.name)?,
        Some(_) => return None,
    };
    let label: std::collections::BTreeMap<String, String> = data
        .get("label")
        .cloned()
        .and_then(|label| serde_json::from_value(label).ok())
        .unwrap_or_default();
    let models: Vec<AiModelBody> = data
        .get("models")
        .cloned()
        .and_then(|models| serde_json::from_value(models).ok())
        .unwrap_or_default();
    Some(AiProviderPreset {
        key: contribution.name.to_owned(),
        name: contribution
            .title
            .clone()
            .or_else(|| label.get("pt-BR").cloned())
            .unwrap_or_else(|| contribution.name.to_owned()),
        label,
        protocol: protocol.as_str().to_owned(),
        base_url: text("base_url")
            .unwrap_or_else(|| profiles::default_base_url(protocol).to_owned()),
        key_url: text("key_url").filter(|url| url.starts_with("https://")),
        requires_key: data
            .get("requires_key")
            .and_then(serde_json::Value::as_bool)
            .unwrap_or(true),
        models,
        plugin: contribution.source.clone(),
    })
}

#[utoipa::path(get, path = "/ai/provider-presets", tag = TAG, operation_id = "ai_provider_presets", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Ready-made AI providers contributed by plugins to `ai.provider`: name, protocol (`anthropic`, `openai_compatible` or `plugin:<key>` for a provider the plugin calls itself), address, where to get a key and suggested models with capabilities and prices. Creating a provider from a preset is a normal `POST /ai/profiles` with these values. Needs `settings.manage`", body = Data<Vec<AiProviderPreset>>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_presets(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<AiProviderPreset>>>, ApiError> {
    require_manage(&tenant.scope)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let mut presets: Vec<AiProviderPreset> = crate::provider::provider_contributions(&ctx)
        .iter()
        .filter_map(|contribution| preset_of(contribution))
        .collect();
    presets.sort_by(|left, right| left.name.cmp(&right.name));
    Ok(Json(Data::new(presets)))
}

fn require_manage(
    scope: &aphel_sdk::platform::domain::access::AccessScope,
) -> Result<(), AppError> {
    scope.require(&Permission::SETTINGS_MANAGE).map(|_| ())
}

#[utoipa::path(get, path = "/ai/profiles", tag = TAG, operation_id = "ai_profiles_list", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "AI providers with their models and prices (USD per million tokens, per audio minute). Keys are never returned, only `api_key_configured`. Needs `settings.manage`", body = Data<Vec<AiProfileResponse>>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_profiles(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<AiProfileResponse>>>, ApiError> {
    require_manage(&tenant.scope)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let profiles = profiles::list(&ctx).await?;
    Ok(Json(Data::new(
        profiles.into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(post, path = "/ai/profiles", tag = TAG, operation_id = "ai_profiles_create", security(("session_cookie" = [])),
    request_body = SaveAiProfileRequest,
    responses(
        (status = 201, description = "Provider created (`ai_profile.created`). `protocol` is `anthropic` (Claude), `openai_compatible` (OpenAI, DeepSeek, Ollama...) or `plugin:<key>` for a provider a plugin calls itself (see `GET /ai/provider-presets`). The key is stored encrypted. Each model lists its capabilities: chat, tools, structured (native JSON Schema output), files (reads PDF and images sent in the messages), embeddings, transcription", body = Data<AiProfileResponse>),
        (status = 409, description = "Another provider has this name (`ai_profile_name_taken`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields (`validation_error`) or too many providers (`too_many_ai_profiles`)", body = ErrorEnvelope),
    ))]
async fn create_profile(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    JsonBody(request): JsonBody<SaveAiProfileRequest>,
) -> Result<(StatusCode, Json<Data<AiProfileResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let profile = profiles::create(&ctx, request.into_command(client.0.ip, None)).await?;
    Ok((StatusCode::CREATED, Json(Data::new(profile.into()))))
}

#[utoipa::path(patch, path = "/ai/profiles/{profile_id}", tag = TAG, operation_id = "ai_profiles_update", security(("session_cookie" = [])),
    params(("profile_id" = String, Path, description = "Provider id"), ("If-Match" = Option<String>, Header, description = "`updated_at` as read")),
    request_body = SaveAiProfileRequest,
    responses(
        (status = 200, description = "Provider updated (`ai_profile.updated`); omitted properties stay; `models` replaces the list (models keep their id by name); an empty `api_key` removes the key", body = Data<AiProfileResponse>),
        (status = 404, description = "Provider not found (`ai_profile_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Name taken (`ai_profile_name_taken`) or changed since (`version_conflict`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields (`validation_error`)", body = ErrorEnvelope),
    ))]
async fn update_profile(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    IfMatch(expected): IfMatch,
    Path(profile_id): Path<String>,
    JsonBody(request): JsonBody<SaveAiProfileRequest>,
) -> Result<Json<Data<AiProfileResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let profile = profiles::update(
        &ctx,
        &profile_id,
        request.into_command(client.0.ip, expected),
    )
    .await?;
    Ok(Json(Data::new(profile.into())))
}

#[utoipa::path(delete, path = "/ai/profiles/{profile_id}", tag = TAG, operation_id = "ai_profiles_delete", security(("session_cookie" = [])),
    params(("profile_id" = String, Path, description = "Provider id")),
    responses(
        (status = 204, description = "Provider, its key and models removed (`ai_profile.deleted`); routes that used its models skip them"),
        (status = 404, description = "Provider not found (`ai_profile_not_found`)", body = ErrorEnvelope),
    ))]
async fn delete_profile(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    Path(profile_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    profiles::delete(&ctx, &profile_id, client.0.ip).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(post, path = "/ai/profiles/{profile_id}/test", tag = TAG, operation_id = "ai_profiles_test", security(("session_cookie" = [])),
    params(("profile_id" = String, Path, description = "Provider id")),
    request_body = TestAiProfileRequest,
    responses(
        (status = 200, description = "Result of a tiny request to one model of the provider (the first one when `model_id` is omitted); never counted in the usage limits", body = Data<AiProfileTestResult>),
        (status = 404, description = "Provider not found (`ai_profile_not_found`)", body = ErrorEnvelope),
    ))]
async fn test_profile(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(profile_id): Path<String>,
    JsonBody(request): JsonBody<TestAiProfileRequest>,
) -> Result<Json<Data<AiProfileTestResult>>, ApiError> {
    require_manage(&tenant.scope)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let profile = profiles::find(&ctx, &profile_id).await?;
    let model = match request.model_id.as_deref() {
        Some(id) => profile
            .models
            .iter()
            .find(|model| model.id.to_string() == id),
        None => profile.models.first(),
    };
    let Some(model) = model else {
        return Ok(Json(Data::new(AiProfileTestResult {
            ok: false,
            code: "no_model".to_owned(),
            message: "add a model to this provider first".to_owned(),
        })));
    };
    let result = gateway::test_model(&ctx, &profile, model).await;
    Ok(Json(Data::new(match result {
        Ok(message) => AiProfileTestResult {
            ok: true,
            code: "ok".to_owned(),
            message,
        },
        Err(error) => AiProfileTestResult {
            ok: false,
            code: crate::service::error_code(&error).to_owned(),
            message: error.client_message().to_owned(),
        },
    })))
}

async fn routing(ctx: &Ctx<'_>) -> Result<AiRouting, AppError> {
    let routes = profiles::routes(ctx).await?;
    let ids = |target: &str| {
        routes
            .get(target)
            .map(|route| route.model_ids.iter().map(ToString::to_string).collect())
            .unwrap_or_default()
    };
    let mut tasks: Vec<AiTaskInfo> = aphel_sdk::ai::tasks(ctx)
        .iter()
        .map(|task| AiTaskInfo {
            key: task.key.to_owned(),
            tier: task.tier.as_str().to_owned(),
            labels: profiles::task_labels(task),
            enabled: routes
                .get(&task_target(task.key))
                .is_none_or(|route| route.enabled),
            model_ids: ids(&task_target(task.key)),
        })
        .collect();
    tasks.sort_by(|left, right| left.key.cmp(&right.key));
    Ok(AiRouting {
        tiers: AiTier::ALL
            .iter()
            .map(|tier| AiRouteBody {
                target: tier_target(*tier),
                model_ids: ids(&tier_target(*tier)),
                enabled: true,
            })
            .collect(),
        tasks,
    })
}

#[utoipa::path(get, path = "/ai/routing", tag = TAG, operation_id = "ai_routing_get", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Ordered models of each tier (fast, strong, long_context, embedding, transcription) and every known task with its default tier, whether it is on and its own models (empty = follow the tier). The first model that answers wins; the next ones are fallbacks", body = Data<AiRouting>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn get_routing(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<AiRouting>>, ApiError> {
    require_manage(&tenant.scope)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(routing(&ctx).await?)))
}

#[utoipa::path(put, path = "/ai/routing", tag = TAG, operation_id = "ai_routing_replace", security(("session_cookie" = [])),
    request_body = ReplaceAiRoutingRequest,
    responses(
        (status = 200, description = "Routing replaced (`ai_routing.updated`). Targets are `tier:<tier>` or `task:<task key>`; a task with `enabled: false` is refused with `ai_task_disabled`", body = Data<AiRouting>),
        (status = 422, description = "Unknown target or model, or a model without the capability of its tier (`validation_error`)", body = ErrorEnvelope),
    ))]
async fn replace_routing(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    JsonBody(request): JsonBody<ReplaceAiRoutingRequest>,
) -> Result<Json<Data<AiRouting>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    profiles::replace_routes(
        &ctx,
        request
            .routes
            .into_iter()
            .map(|route| RouteInput {
                target: route.target,
                model_ids: route.model_ids,
                enabled: route.enabled,
            })
            .collect(),
        client.0.ip,
    )
    .await?;
    Ok(Json(Data::new(routing(&ctx).await?)))
}

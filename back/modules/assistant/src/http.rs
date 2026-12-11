use std::sync::LazyLock;
use std::time::Duration as StdDuration;

use axum::Json;
use axum::extract::{Path, State};
use axum::http::{HeaderMap, StatusCode};
use chrono::{Duration, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::chat::UPDATE_JOB;
use crate::link::{hash_code, new_code};
use crate::store::StoredBot;
use crate::{MANAGE, USE, bot, store, telegram};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, timestamp};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::rate_limit::SharedRateLimiter;
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::Job;
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const TAG: &str = "assistant";
const CODE_MINUTES: i64 = 15;
const BOT_MISSING: &str = "assistant_bot_missing";
const LINK_NOT_FOUND: &str = "assistant_link_not_found";
const WEBHOOK_REJECTED: &str = "assistant_webhook_rejected";
const SECRET_HEADER: &str = "x-telegram-bot-api-secret-token";

static LIMITER: LazyLock<SharedRateLimiter> =
    LazyLock::new(|| SharedRateLimiter::new("assistant.webhook", 600, StdDuration::from_secs(60)));

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(my_assistant))
        .routes(routes!(create_code))
        .routes(routes!(delete_link))
        .routes(routes!(get_settings))
        .routes(routes!(connect_telegram, disconnect_telegram))
}

pub(crate) fn public_router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new().routes(routes!(telegram_webhook))
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct LinkResponse {
    id: String,
    chat_name: Option<String>,
    created_at: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct MyAssistantResponse {
    bot_username: Option<String>,
    link: Option<LinkResponse>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct CodeResponse {
    code: String,
    command: String,
    expires_at: String,
    start_link: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct BotResponse {
    username: String,
    name: String,
    connected_at: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct SettingsResponse {
    telegram: Option<BotResponse>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct ConnectTelegramRequest {
    token: String,
}

fn bot_missing() -> AppError {
    AppError::not_found_code(
        BOT_MISSING,
        "no Telegram bot is connected to the assistant yet",
    )
}

fn bot_response(bot: StoredBot) -> BotResponse {
    BotResponse {
        username: bot.username,
        name: bot.name,
        connected_at: timestamp(bot.connected_at),
    }
}

#[utoipa::path(
    get,
    path = "/assistant/me",
    tag = TAG,
    operation_id = "assistant_me",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "The assistant's Telegram bot, when one is connected, and the user's link to it", body = Data<MyAssistantResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.use` (`permission_denied`)", body = ErrorEnvelope),
    )
)]
async fn my_assistant(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<MyAssistantResponse>>, ApiError> {
    tenant.scope.require(&USE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let bot = store::bot(ctx.pool()).await?;
    let link = store::link_of_user(ctx.pool(), tenant.scope.user_id().as_str()).await?;
    Ok(Json(Data::new(MyAssistantResponse {
        bot_username: bot.map(|bot| bot.username),
        link: link.map(|link| LinkResponse {
            id: link.id.to_string(),
            chat_name: link.chat_name,
            created_at: timestamp(link.created_at),
        }),
    })))
}

#[utoipa::path(
    post,
    path = "/assistant/me/codes",
    tag = TAG,
    operation_id = "assistant_create_code",
    security(("session_cookie" = [])),
    responses(
        (status = 201, description = "One-time code, valid for 15 minutes, that links the Telegram account that sends it to the user. A new code replaces the previous one. `start_link` opens the bot with the code already filled", body = Data<CodeResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.use` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "No Telegram bot is connected (`assistant_bot_missing`)", body = ErrorEnvelope),
    )
)]
async fn create_code(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<(StatusCode, Json<Data<CodeResponse>>), ApiError> {
    tenant.scope.require(&USE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let bot = store::bot(ctx.pool()).await?.ok_or_else(bot_missing)?;
    let code = new_code();
    let expires_at = Utc::now() + Duration::minutes(CODE_MINUTES);
    store::save_code(
        ctx.pool(),
        &hash_code(&code),
        tenant.scope.user_id().as_str(),
        expires_at,
    )
    .await?;
    Ok((
        StatusCode::CREATED,
        Json(Data::new(CodeResponse {
            command: format!("/start {code}"),
            start_link: telegram::start_link(&bot.username, &code),
            code,
            expires_at: timestamp(expires_at),
        })),
    ))
}

#[utoipa::path(
    delete,
    path = "/assistant/me/links/{link_id}",
    tag = TAG,
    operation_id = "assistant_delete_link",
    security(("session_cookie" = [])),
    params(("link_id" = String, Path, description = "Link id")),
    responses(
        (status = 204, description = "The Telegram account no longer reaches the assistant as this user"),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 404, description = "Link not found (`assistant_link_not_found`)", body = ErrorEnvelope),
    )
)]
async fn delete_link(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(link_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let not_found = || AppError::not_found_code(LINK_NOT_FOUND, "link not found");
    let id = Uuid::parse_str(link_id.trim()).map_err(|_| not_found())?;
    if !store::delete_link(ctx.pool(), id, tenant.scope.user_id().as_str()).await? {
        return Err(not_found().into());
    }
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(
    get,
    path = "/assistant/settings",
    tag = TAG,
    operation_id = "assistant_settings_get",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "The Telegram bot the assistant answers on, when one is connected", body = Data<SettingsResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.manage` (`permission_denied`)", body = ErrorEnvelope),
    )
)]
async fn get_settings(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<SettingsResponse>>, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(SettingsResponse {
        telegram: store::bot(ctx.pool()).await?.map(bot_response),
    })))
}

#[utoipa::path(
    put,
    path = "/assistant/settings/telegram",
    tag = TAG,
    operation_id = "assistant_telegram_connect",
    security(("session_cookie" = [])),
    request_body = ConnectTelegramRequest,
    responses(
        (status = 200, description = "The bot was checked with Telegram and its webhook now points to this Aphel. The token is kept in the vault and replaces the previous bot; existing links keep working because Telegram chat ids belong to the person, not to the bot", body = Data<SettingsResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Telegram refused the token or the webhook (`assistant_telegram_token_invalid`, `assistant_telegram_refused`)", body = ErrorEnvelope),
        (status = 503, description = "Telegram did not answer (`assistant_telegram_unreachable`)", body = ErrorEnvelope),
    )
)]
async fn connect_telegram(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<ConnectTelegramRequest>,
) -> Result<Json<Data<SettingsResponse>>, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let bot = bot::connect(&ctx, &request.token).await?;
    Ok(Json(Data::new(SettingsResponse {
        telegram: Some(bot_response(bot)),
    })))
}

#[utoipa::path(
    delete,
    path = "/assistant/settings/telegram",
    tag = TAG,
    operation_id = "assistant_telegram_disconnect",
    security(("session_cookie" = [])),
    responses(
        (status = 204, description = "The bot's webhook was removed and its token deleted from the vault. Links stay, ready for the next bot"),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.manage` (`permission_denied`)", body = ErrorEnvelope),
    )
)]
async fn disconnect_telegram(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<StatusCode, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    bot::disconnect(&ctx).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(
    post,
    path = "/public/assistant/telegram",
    tag = TAG,
    operation_id = "assistant_telegram_webhook",
    summary = "Receive the assistant bot's updates",
    description = "Called by Telegram for the bot connected to the assistant. The `X-Telegram-Bot-Api-Secret-Token` header must match the secret registered with the webhook; the update is queued and answered by the worker.",
    request_body(content = String, description = "The Telegram update, as sent", content_type = "application/json"),
    responses(
        (status = 200, description = "Update queued"),
        (status = 401, description = "Missing or wrong secret header (`assistant_webhook_rejected`)", body = ErrorEnvelope),
        (status = 429, description = "Too many calls", body = ErrorEnvelope),
    )
)]
async fn telegram_webhook(
    State(state): State<AppState>,
    headers: HeaderMap,
    Json(update): Json<Value>,
) -> Result<StatusCode, ApiError> {
    LIMITER
        .check("telegram", "too many webhook calls, wait a minute")
        .await?;
    let scope = AccessScope::system();
    let ctx = Ctx::from_state(&state, &scope).await?;
    let header = headers
        .get(SECRET_HEADER)
        .and_then(|value| value.to_str().ok());
    if !bot::accepts(&ctx, header).await? {
        return Err(AppError::unauthorized_code(WEBHOOK_REJECTED, "unknown webhook").into());
    }
    let mut job = Job::new(UPDATE_JOB, update.clone()).with_max_attempts(1);
    if let Some(id) = update.get("update_id").and_then(Value::as_i64) {
        job = job.with_unique_key(format!("{UPDATE_JOB}:{id}"));
    }
    ctx.jobs().enqueue_now(job).await?;
    Ok(StatusCode::OK)
}

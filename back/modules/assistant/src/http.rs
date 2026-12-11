use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use chrono::{Duration, Utc};
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::link::{hash_code, new_code};
use crate::{MANAGE, USE, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{ChannelInfo, conversation_handling};
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, timestamp};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) const TAG: &str = "assistant";
const CODE_MINUTES: i64 = 15;
const CHANNEL_NOT_FOUND: &str = "assistant_channel_not_found";
const LINK_NOT_FOUND: &str = "assistant_link_not_found";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(my_assistant))
        .routes(routes!(create_code))
        .routes(routes!(delete_link))
        .routes(routes!(get_settings, update_settings))
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct LinkResponse {
    id: String,
    peer_name: Option<String>,
    created_at: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct MyChannelResponse {
    id: String,
    name: String,
    kind: String,
    link: Option<LinkResponse>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct MyAssistantResponse {
    channels: Vec<MyChannelResponse>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct CreateCodeRequest {
    channel_id: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct CodeResponse {
    code: String,
    command: String,
    expires_at: String,
    start_link: Option<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct SettingsChannelResponse {
    id: String,
    name: String,
    kind: String,
    is_active: bool,
    enabled: bool,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct SettingsResponse {
    channels: Vec<SettingsChannelResponse>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct UpdateSettingsRequest {
    channel_ids: Vec<String>,
}

async fn channels(ctx: &Ctx<'_>) -> Result<Vec<ChannelInfo>, AppError> {
    match conversation_handling(ctx.services()) {
        Some(handling) => handling.channels(ctx).await,
        None => Ok(Vec::new()),
    }
}

async fn enabled_channels(ctx: &Ctx<'_>) -> Result<Vec<ChannelInfo>, AppError> {
    let enabled = store::enabled_channels(ctx.pool()).await?;
    Ok(channels(ctx)
        .await?
        .into_iter()
        .filter(|channel| channel.is_active && enabled.contains(&channel.id))
        .collect())
}

fn channel_not_found() -> AppError {
    AppError::not_found_code(
        CHANNEL_NOT_FOUND,
        "the assistant does not answer on this channel",
    )
}

#[utoipa::path(
    get,
    path = "/assistant/me",
    tag = TAG,
    operation_id = "assistant_me",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Channels where the assistant answers and the user's link on each one", body = Data<MyAssistantResponse>),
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
    let links = store::links_of_user(ctx.pool(), tenant.scope.user_id().as_str()).await?;
    let channels = enabled_channels(&ctx)
        .await?
        .into_iter()
        .map(|channel| MyChannelResponse {
            link: links
                .iter()
                .find(|link| link.channel_id == channel.id)
                .map(|link| LinkResponse {
                    id: link.id.to_string(),
                    peer_name: link.peer_name.clone(),
                    created_at: timestamp(link.created_at),
                }),
            id: channel.id.to_string(),
            name: channel.name,
            kind: channel.kind,
        })
        .collect();
    Ok(Json(Data::new(MyAssistantResponse { channels })))
}

#[utoipa::path(
    post,
    path = "/assistant/me/codes",
    tag = TAG,
    operation_id = "assistant_create_code",
    security(("session_cookie" = [])),
    request_body = CreateCodeRequest,
    responses(
        (status = 201, description = "One-time code, valid for 15 minutes, that links the account that sends it on the channel to the user. A new code replaces the previous one. `start_link` opens the chat with the code already filled when the channel supports it", body = Data<CodeResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.use` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "The assistant does not answer on this channel (`assistant_channel_not_found`)", body = ErrorEnvelope),
    )
)]
async fn create_code(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<CreateCodeRequest>,
) -> Result<(StatusCode, Json<Data<CodeResponse>>), ApiError> {
    tenant.scope.require(&USE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let channel_id = Uuid::parse_str(request.channel_id.trim()).map_err(|_| channel_not_found())?;
    if !enabled_channels(&ctx)
        .await?
        .iter()
        .any(|channel| channel.id == channel_id)
    {
        return Err(channel_not_found().into());
    }
    let code = new_code();
    let expires_at = Utc::now() + Duration::minutes(CODE_MINUTES);
    store::save_code(
        ctx.pool(),
        &hash_code(&code),
        tenant.scope.user_id().as_str(),
        channel_id,
        expires_at,
    )
    .await?;
    let start_link = match conversation_handling(ctx.services()) {
        Some(handling) => handling.start_link(&ctx, channel_id, &code).await?,
        None => None,
    };
    Ok((
        StatusCode::CREATED,
        Json(Data::new(CodeResponse {
            command: format!("/start {code}"),
            code,
            expires_at: timestamp(expires_at),
            start_link,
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
        (status = 204, description = "The account on the channel no longer reaches the assistant as this user"),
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

async fn settings(ctx: &Ctx<'_>) -> Result<SettingsResponse, AppError> {
    let enabled = store::enabled_channels(ctx.pool()).await?;
    Ok(SettingsResponse {
        channels: channels(ctx)
            .await?
            .into_iter()
            .filter(|channel| channel.kind != "email")
            .map(|channel| SettingsChannelResponse {
                enabled: enabled.contains(&channel.id),
                id: channel.id.to_string(),
                name: channel.name,
                kind: channel.kind,
                is_active: channel.is_active,
            })
            .collect(),
    })
}

#[utoipa::path(
    get,
    path = "/assistant/settings",
    tag = TAG,
    operation_id = "assistant_settings_get",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Messaging channels and whether the assistant answers linked members on each one", body = Data<SettingsResponse>),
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
    Ok(Json(Data::new(settings(&ctx).await?)))
}

#[utoipa::path(
    put,
    path = "/assistant/settings",
    tag = TAG,
    operation_id = "assistant_settings_update",
    security(("session_cookie" = [])),
    request_body = UpdateSettingsRequest,
    responses(
        (status = 200, description = "Channels where the assistant answers, replaced. Messages from linked accounts on other channels go to the shared inbox again", body = Data<SettingsResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `assistant.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown channel (`assistant_channel_not_found`)", body = ErrorEnvelope),
    )
)]
async fn update_settings(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<UpdateSettingsRequest>,
) -> Result<Json<Data<SettingsResponse>>, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let known = settings(&ctx).await?;
    let mut ids = Vec::new();
    for id in &request.channel_ids {
        let id = Uuid::parse_str(id.trim()).map_err(|_| channel_not_found())?;
        if !known
            .channels
            .iter()
            .any(|channel| channel.id == id.to_string())
        {
            return Err(channel_not_found().into());
        }
        if !ids.contains(&id) {
            ids.push(id);
        }
    }
    store::replace_channels(ctx.pool(), &ids).await?;
    Ok(Json(Data::new(settings(&ctx).await?)))
}

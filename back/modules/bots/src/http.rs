use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::flows;
use crate::model::{FlowInput, FlowResponse, Session, SessionResponse, StepResponse};
use crate::store;
use crate::{MANAGE, READ};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) const TAG: &str = "bots";
const RECENT: u32 = 50;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_flows, create_flow))
        .routes(routes!(update_flow, delete_flow))
        .routes(routes!(recent_sessions))
        .routes(routes!(conversation_sessions))
}

async fn session_response(ctx: &Ctx<'_>, session: Session) -> Result<SessionResponse, AppError> {
    let steps = store::steps(ctx.pool(), session.id).await?;
    Ok(SessionResponse {
        id: session.id.to_string(),
        flow_id: session.flow_id.to_string(),
        flow_name: session.flow_name,
        conversation_id: session.conversation_id.to_string(),
        profile_key: session.profile_key,
        status: session.status,
        outcome_note: session.outcome_note,
        started_at: session.started_at,
        ended_at: session.ended_at,
        steps: steps
            .into_iter()
            .map(|step| StepResponse {
                position: step.position,
                kind: step.kind,
                input: step.input,
                output: step.output,
                created_at: step.created_at,
            })
            .collect(),
    })
}

#[utoipa::path(get, path = "/bots/flows", tag = TAG, operation_id = "bots_flows_list",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Every bot, in the order they are tried for a channel", body = Data<Vec<FlowResponse>>),
        (status = 403, description = "Missing `bots.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_flows(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<FlowResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    Ok(Json(Data::new(
        store::flows(ctx.pool())
            .await?
            .into_iter()
            .map(Into::into)
            .collect(),
    )))
}

#[utoipa::path(post, path = "/bots/flows", tag = TAG, operation_id = "bots_flows_create",
    security(("session_cookie" = [])),
    request_body = FlowInput,
    responses(
        (status = 201, description = "Bot created (`bots.flow_created`)", body = Data<FlowResponse>),
        (status = 403, description = "Missing `bots.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Missing texts, unknown menus or agents, repeated keys or unreadable conditions (`bots_invalid_flow`)", body = ErrorEnvelope),
    ))]
async fn create_flow(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<FlowInput>,
) -> Result<(StatusCode, Json<Data<FlowResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    let flow = flows::create(&ctx, input).await?;
    Ok((StatusCode::CREATED, Json(Data::new(flow.into()))))
}

#[utoipa::path(put, path = "/bots/flows/{id}", tag = TAG, operation_id = "bots_flows_update",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    request_body = FlowInput,
    responses(
        (status = 200, description = "Bot replaced (`bots.flow_updated`); conversations already with the bot keep going with the new version", body = Data<FlowResponse>),
        (status = 403, description = "Missing `bots.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Bot not found (`bots_flow_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Someone changed it in the meantime (`bots_flow_changed`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid bot (`bots_invalid_flow`)", body = ErrorEnvelope),
    ))]
async fn update_flow(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<FlowInput>,
) -> Result<Json<Data<FlowResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    Ok(Json(Data::new(
        flows::update(&ctx, &id, input).await?.into(),
    )))
}

#[utoipa::path(delete, path = "/bots/flows/{id}", tag = TAG, operation_id = "bots_flows_delete",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    responses(
        (status = 204, description = "Bot removed (`bots.flow_deleted`); conversations it was handling pass to people on their next message"),
        (status = 403, description = "Missing `bots.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Bot not found (`bots_flow_not_found`)", body = ErrorEnvelope),
    ))]
async fn delete_flow(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    flows::delete(&ctx, &id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(get, path = "/bots/sessions", tag = TAG, operation_id = "bots_sessions_recent",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "The latest bot conversations with every step, newest first", body = Data<Vec<SessionResponse>>),
        (status = 403, description = "Missing `bots.read` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn recent_sessions(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<SessionResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&READ)?;
    let mut out = Vec::new();
    for session in store::recent_sessions(ctx.pool(), RECENT).await? {
        out.push(session_response(&ctx, session).await?);
    }
    Ok(Json(Data::new(out)))
}

#[utoipa::path(get, path = "/bots/conversations/{id}/sessions", tag = TAG, operation_id = "bots_conversation_sessions",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    responses(
        (status = 200, description = "What the bot did in one conversation, newest first", body = Data<Vec<SessionResponse>>),
        (status = 403, description = "Missing `bots.read` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn conversation_sessions(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<Vec<SessionResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&READ)?;
    let Ok(id) = Uuid::parse_str(&id) else {
        return Ok(Json(Data::new(Vec::new())));
    };
    let mut out = Vec::new();
    for session in store::conversation_sessions(ctx.pool(), id).await? {
        out.push(session_response(&ctx, session).await?);
    }
    Ok(Json(Data::new(out)))
}

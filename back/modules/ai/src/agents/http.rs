use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde::Deserialize;
use utoipa::IntoParams;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::agents::model::{
    AgentInput, AgentResponse, CopilotState, RunRequest, RunResponse, ToolInfo,
};
use crate::agents::runner;
use crate::agents::service;
use crate::agents::store;
use crate::agents::tools;
use crate::agents::{MANAGE, USE};
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) const TAG: &str = "ai_agents";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_tools))
        .routes(routes!(list_agents, create_agent))
        .routes(routes!(update_agent, delete_agent))
        .routes(routes!(copilot))
        .routes(routes!(start_run))
        .routes(routes!(get_run))
}

#[utoipa::path(get, path = "/ai-agents/tools", tag = TAG, operation_id = "ai_agents_tools",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Operations marked for AI that agents may use, with their effect; only read tools run in assisted mode", body = Data<Vec<ToolInfo>>),
        (status = 403, description = "Missing `ai_agents.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_tools(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<ToolInfo>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    let locale = ctx.organization_locale().await?;
    Ok(Json(Data::new(tools::catalog(&ctx, &locale))))
}

#[utoipa::path(get, path = "/ai-agents/agents", tag = TAG, operation_id = "ai_agents_list",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Every AI agent", body = Data<Vec<AgentResponse>>),
        (status = 403, description = "Missing `ai_agents.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_agents(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<AgentResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    let locale = ctx.organization_locale().await?;
    let mut out = Vec::new();
    for agent in store::agents(ctx.pool()).await? {
        out.push(service::response(&ctx, agent, &locale).await);
    }
    Ok(Json(Data::new(out)))
}

#[utoipa::path(post, path = "/ai-agents/agents", tag = TAG, operation_id = "ai_agents_create",
    security(("session_cookie" = [])),
    request_body = AgentInput,
    responses(
        (status = 201, description = "Agent created (`ai_agents.agent_created`)", body = Data<AgentResponse>),
        (status = 403, description = "Missing `ai_agents.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Name missing or taken, unknown record type, tier or tool, or unreadable conditions (`ai_agents_invalid_agent`)", body = ErrorEnvelope),
    ))]
async fn create_agent(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<AgentInput>,
) -> Result<(StatusCode, Json<Data<AgentResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    let agent = service::create(&ctx, input).await?;
    let locale = ctx.organization_locale().await?;
    Ok((
        StatusCode::CREATED,
        Json(Data::new(service::response(&ctx, agent, &locale).await)),
    ))
}

#[utoipa::path(put, path = "/ai-agents/agents/{id}", tag = TAG, operation_id = "ai_agents_update",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    request_body = AgentInput,
    responses(
        (status = 200, description = "Agent replaced (`ai_agents.agent_updated`)", body = Data<AgentResponse>),
        (status = 403, description = "Missing `ai_agents.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Agent not found (`ai_agents_agent_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Someone changed it in the meantime (`ai_agents_agent_changed`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid agent (`ai_agents_invalid_agent`)", body = ErrorEnvelope),
    ))]
async fn update_agent(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<AgentInput>,
) -> Result<Json<Data<AgentResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    let agent = service::update(&ctx, &id, input).await?;
    let locale = ctx.organization_locale().await?;
    Ok(Json(Data::new(
        service::response(&ctx, agent, &locale).await,
    )))
}

#[utoipa::path(delete, path = "/ai-agents/agents/{id}", tag = TAG, operation_id = "ai_agents_delete",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    responses(
        (status = 204, description = "Agent removed (`ai_agents.agent_deleted`); its past runs stay"),
        (status = 403, description = "Missing `ai_agents.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Agent not found (`ai_agents_agent_not_found`)", body = ErrorEnvelope),
    ))]
async fn delete_agent(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    service::delete(&ctx, &id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct RecordQuery {
    record_type: String,
    record_id: String,
}

#[utoipa::path(get, path = "/ai-agents/copilot", tag = TAG, operation_id = "ai_agents_copilot",
    security(("session_cookie" = [])),
    params(RecordQuery),
    responses(
        (status = 200, description = "Whether the copilot can help with the record (`reason`: manual_mode, no_agent, ai_not_configured), the agents that apply and the last analysis", body = Data<CopilotState>),
        (status = 403, description = "Missing `ai_agents.use` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found or not readable (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn copilot(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<RecordQuery>,
) -> Result<Json<Data<CopilotState>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&USE)?;
    Ok(Json(Data::new(
        runner::state(&ctx, &query.record_type, &query.record_id).await?,
    )))
}

#[utoipa::path(post, path = "/ai-agents/runs", tag = TAG, operation_id = "ai_agents_run",
    security(("session_cookie" = [])),
    request_body = RunRequest,
    responses(
        (status = 200, description = "The copilot analysed the record (`ai_agents.run_finished`): summary, suggested reply, missing information and next steps, with every step it took. A failed analysis comes back with `status: failed` and the reason", body = Data<RunResponse>),
        (status = 403, description = "Missing `ai_agents.use` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Record or agent not found (`record_not_found`, `ai_agents_agent_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "The record is handled without AI or no agent applies (`ai_agents_copilot_unavailable`)", body = ErrorEnvelope),
        (status = 503, description = "AI is not set up (`ai_not_configured`)", body = ErrorEnvelope),
    ))]
async fn start_run(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<RunRequest>,
) -> Result<Json<Data<RunResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&USE)?;
    Ok(Json(Data::new(
        runner::run(
            &ctx,
            &request.record_type,
            &request.record_id,
            request.agent_id.as_deref(),
        )
        .await?,
    )))
}

#[utoipa::path(get, path = "/ai-agents/runs/{id}", tag = TAG, operation_id = "ai_agents_run_get",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    responses(
        (status = 200, description = "One copilot analysis with its steps", body = Data<RunResponse>),
        (status = 404, description = "Not found or the record is not readable (`ai_agents_run_not_found`)", body = ErrorEnvelope),
    ))]
async fn get_run(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<RunResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&USE)?;
    Ok(Json(Data::new(runner::find(&ctx, &id).await?)))
}

use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde::Deserialize;
use utoipa::IntoParams;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::knowledge::TEACH;
use crate::knowledge::attention::{self, KnowledgeAttention};
use crate::knowledge::model::{
    KnowledgeItemResponse, KnowledgeRuleInput, KnowledgeRuleResponse, KnowledgeScopeResponse,
    KnowledgeUseResponse, RuleChangeResponse,
};
use crate::knowledge::propose::{
    self, ProcedureInput, ProcedureResponse, ProposeInput, ProposeResponse, RulePair,
};
use crate::knowledge::scopes::Labels;
use crate::knowledge::trial::{self, KnowledgeTrial, KnowledgeTrialInput};
use crate::knowledge::{service, uses};
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) const TAG: &str = "ai_knowledge";
const DEFAULT_CHANGES: u32 = 50;
const MAX_CHANGES: u32 = 200;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(scopes))
        .routes(routes!(list, create))
        .routes(routes!(update, remove))
        .routes(routes!(changes))
        .routes(routes!(undo))
        .routes(routes!(record_uses))
        .routes(routes!(items))
        .routes(routes!(propose_item))
        .routes(routes!(publish_procedure))
        .routes(routes!(attention_list))
        .routes(routes!(disagreements))
        .routes(routes!(try_message))
}

#[utoipa::path(get, path = "/ai-knowledge/scopes", tag = TAG, operation_id = "ai_knowledge_scopes",
    security(("session_cookie" = [])),
    description = "Where a rule can apply (permission `ai_knowledge.teach`): all AI, one agent, one service or one AI task, with the choices of each kind.",
    responses(
        (status = 200, description = "Kinds of scope and their choices", body = Data<Vec<KnowledgeScopeResponse>>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn scopes(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<KnowledgeScopeResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&TEACH)?;
    Ok(Json(Data::new(Labels::load(&ctx).await?.response())))
}

#[utoipa::path(get, path = "/ai-knowledge/rules", tag = TAG, operation_id = "ai_knowledge_rules_list",
    security(("session_cookie" = [])),
    description = "Every rule people taught the AI, the newest first (permission `ai_knowledge.teach`).",
    responses(
        (status = 200, description = "Rules", body = Data<Vec<KnowledgeRuleResponse>>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<KnowledgeRuleResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(service::list(&ctx).await?)))
}

#[utoipa::path(post, path = "/ai-knowledge/rules", tag = TAG, operation_id = "ai_knowledge_rules_create",
    security(("session_cookie" = [])),
    request_body = KnowledgeRuleInput,
    description = "Teaches the AI a rule, in effect from the next decision (permission `ai_knowledge.teach`). `scope_kind` `all` applies to every AI task and needs `confirmed: true`. `record_type` and `record_id` tell which record it was taught from. Administrators are notified (`ai_knowledge.rule_changed`).",
    responses(
        (status = 201, description = "Rule taught", body = Data<KnowledgeRuleResponse>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 409, description = "The rule applies to all AI and was not confirmed (`ai_knowledge_confirm_scope`)", body = ErrorEnvelope),
        (status = 422, description = "Text too short or too long, or unknown scope (`ai_knowledge_invalid_rule`)", body = ErrorEnvelope),
    ))]
async fn create(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<KnowledgeRuleInput>,
) -> Result<(StatusCode, Json<Data<KnowledgeRuleResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok((
        StatusCode::CREATED,
        Json(Data::new(service::create(&ctx, input).await?)),
    ))
}

#[utoipa::path(put, path = "/ai-knowledge/rules/{id}", tag = TAG, operation_id = "ai_knowledge_rules_update",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Rule id")),
    request_body = KnowledgeRuleInput,
    responses(
        (status = 200, description = "Rule changed (`ai_knowledge.rule_changed`)", body = Data<KnowledgeRuleResponse>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown rule (`ai_knowledge_rule_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "The rule applies to all AI and was not confirmed (`ai_knowledge_confirm_scope`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid rule (`ai_knowledge_invalid_rule`)", body = ErrorEnvelope),
    ))]
async fn update(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<KnowledgeRuleInput>,
) -> Result<Json<Data<KnowledgeRuleResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(service::update(&ctx, &id, input).await?)))
}

#[utoipa::path(delete, path = "/ai-knowledge/rules/{id}", tag = TAG, operation_id = "ai_knowledge_rules_remove",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Rule id")),
    responses(
        (status = 204, description = "Rule removed (`ai_knowledge.rule_changed`); it can be undone"),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown rule (`ai_knowledge_rule_not_found`)", body = ErrorEnvelope),
    ))]
async fn remove(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::remove(&ctx, &id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct ChangesQuery {
    rule_id: Option<String>,
    limit: Option<u32>,
}

#[utoipa::path(get, path = "/ai-knowledge/changes", tag = TAG, operation_id = "ai_knowledge_changes",
    security(("session_cookie" = [])),
    params(ChangesQuery),
    description = "What changed in the rules, the newest first, of every rule or of `rule_id` (permission `ai_knowledge.teach`). `can_undo` marks the latest change of each rule.",
    responses(
        (status = 200, description = "Changes", body = Data<Vec<RuleChangeResponse>>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn changes(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<ChangesQuery>,
) -> Result<Json<Data<Vec<RuleChangeResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let limit = query.limit.unwrap_or(DEFAULT_CHANGES).clamp(1, MAX_CHANGES);
    Ok(Json(Data::new(
        service::changes(&ctx, query.rule_id.as_deref(), limit).await?,
    )))
}

#[utoipa::path(post, path = "/ai-knowledge/changes/{id}/undo", tag = TAG, operation_id = "ai_knowledge_undo",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Change id")),
    responses(
        (status = 204, description = "The rule is back to what it was before that change (`ai_knowledge.rule_changed`)"),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown change (`ai_knowledge_change_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "The rule changed after it (`ai_knowledge_changed_since`)", body = ErrorEnvelope),
    ))]
async fn undo(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::undo(&ctx, &id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(get, path = "/ai-knowledge/records/{record_type}/{record_id}/uses", tag = TAG, operation_id = "ai_knowledge_record_uses",
    security(("session_cookie" = [])),
    params(("record_type" = String, Path), ("record_id" = String, Path)),
    description = "The rules, procedures, services and examples the AI used on a record the person can read (permission `ai_knowledge.teach`).",
    responses(
        (status = 200, description = "What the AI used", body = Data<Vec<KnowledgeUseResponse>>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found or not readable (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn record_uses(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((record_type, record_id)): Path<(String, String)>,
) -> Result<Json<Data<Vec<KnowledgeUseResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&TEACH)?;
    Ok(Json(Data::new(
        uses::of_record(&ctx, &record_type, &record_id).await?,
    )))
}

const MAX_ITEMS: usize = 300;

#[utoipa::path(get, path = "/ai-knowledge/items", tag = TAG, operation_id = "ai_knowledge_items",
    security(("session_cookie" = [])),
    description = "Everything else the AI knows, kept where it belongs and opened by `path` (permission `ai_knowledge.teach`): the instructions of fields and agents, the services, the published procedures and the approved examples the person can see.",
    responses(
        (status = 200, description = "Items of every source", body = Data<Vec<KnowledgeItemResponse>>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn items(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<KnowledgeItemResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&TEACH)?;
    let mut out = Vec::new();
    for source in aphel_sdk::ai_knowledge::sources(&ctx) {
        out.extend(
            source
                .items(&ctx, MAX_ITEMS)
                .await?
                .into_iter()
                .map(KnowledgeItemResponse::from),
        );
    }
    Ok(Json(Data::new(out)))
}

#[utoipa::path(post, path = "/ai-knowledge/propose", tag = TAG, operation_id = "ai_knowledge_propose",
    security(("session_cookie" = [])),
    request_body = ProposeInput,
    description = "Turns what a person wrote into something the AI can use (permission `ai_knowledge.teach`): a rule and where it applies, a procedure, or a sign that a new service is needed, with the rules that already say the same or the opposite. Nothing is saved. The record and `about` only help the AI understand what the person means.",
    responses(
        (status = 200, description = "The proposal", body = Data<ProposeResponse>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Empty or too long (`ai_knowledge_invalid_rule`)", body = ErrorEnvelope),
        (status = 503, description = "AI is not set up (`ai_not_configured`)", body = ErrorEnvelope),
    ))]
async fn propose_item(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<ProposeInput>,
) -> Result<Json<Data<ProposeResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(propose::propose(&ctx, input).await?)))
}

#[utoipa::path(post, path = "/ai-knowledge/procedures", tag = TAG, operation_id = "ai_knowledge_procedure_publish",
    security(("session_cookie" = [])),
    request_body = ProcedureInput,
    description = "Writes and publishes a procedure in the knowledge base (permission `ai_knowledge.teach`), on behalf of the person even without permission to publish articles.",
    responses(
        (status = 201, description = "Procedure published", body = Data<ProcedureResponse>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Title or body missing, or no knowledge base (`ai_knowledge_invalid_rule`)", body = ErrorEnvelope),
    ))]
async fn publish_procedure(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<ProcedureInput>,
) -> Result<(StatusCode, Json<Data<ProcedureResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok((
        StatusCode::CREATED,
        Json(Data::new(propose::publish_procedure(&ctx, input).await?)),
    ))
}

#[utoipa::path(get, path = "/ai-knowledge/attention", tag = TAG, operation_id = "ai_knowledge_attention",
    security(("session_cookie" = [])),
    description = "What deserves a look (permission `ai_knowledge.teach`): repeated rules, rules not used in 30 days, rules whose agent or service no longer exists, too many general rules, and what agents handed to the team in the last 30 days, on records the person can read.",
    responses(
        (status = 200, description = "What deserves a look", body = Data<KnowledgeAttention>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn attention_list(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<KnowledgeAttention>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(attention::attention(&ctx).await?)))
}

#[utoipa::path(post, path = "/ai-knowledge/disagreements", tag = TAG, operation_id = "ai_knowledge_disagreements",
    security(("session_cookie" = [])),
    description = "Asks the AI for the pairs of rules that cannot be followed together (permission `ai_knowledge.teach`).",
    responses(
        (status = 200, description = "Pairs of rules", body = Data<Vec<RulePair>>),
        (status = 403, description = "Missing `ai_knowledge.teach` (`permission_denied`)", body = ErrorEnvelope),
        (status = 503, description = "AI is not set up (`ai_not_configured`)", body = ErrorEnvelope),
    ))]
async fn disagreements(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<RulePair>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(propose::disagreements(&ctx).await?)))
}

#[utoipa::path(post, path = "/ai-knowledge/trial", tag = TAG, operation_id = "ai_knowledge_trial",
    security(("session_cookie" = [])),
    request_body = KnowledgeTrialInput,
    description = "Shows what the AI would use and decide for a message, as if it filled a new record of `record_type` (permission `ai_knowledge.teach` and reading that kind of record). Nothing is created, changed or sent.",
    responses(
        (status = 200, description = "What the AI would use and decide", body = Data<KnowledgeTrial>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Empty or too long (`ai_knowledge_invalid_rule`)", body = ErrorEnvelope),
        (status = 503, description = "AI is not set up (`ai_fields_not_configured`)", body = ErrorEnvelope),
    ))]
async fn try_message(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<KnowledgeTrialInput>,
) -> Result<Json<Data<KnowledgeTrial>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(trial::run(&ctx, input).await?)))
}

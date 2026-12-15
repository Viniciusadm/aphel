use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde::Deserialize;
use utoipa::IntoParams;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::fields::decisions;
use crate::fields::examples;
use crate::fields::fill::{self, FillCommand};
use crate::fields::jobs::ai_scope;
use crate::fields::model::{
    DecisionResponse, ExampleInput, ExampleResponse, ExampleReview, FillRequest, RecordTypeChoice,
    RuleInput, RuleResponse, TRIGGER_MANUAL,
};
use crate::fields::rules;
use crate::fields::store;
use crate::fields::{MANAGE, REVIEW};
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, Page};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::extractors::{Pagination, PaginationQuery};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::records::{RecordAccess, accessible_record};

pub(crate) const TAG: &str = "ai_fields";
const DEFAULT_SUGGESTIONS: u64 = 50;
const MAX_SUGGESTIONS: u64 = 200;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_rules, save_rule, reset_rule))
        .routes(routes!(rule_choices))
        .routes(routes!(list_suggestions))
        .routes(routes!(record_decisions))
        .routes(routes!(accept_decision))
        .routes(routes!(dismiss_decision))
        .routes(routes!(fill_record))
        .routes(routes!(list_examples))
        .routes(routes!(edit_example))
        .routes(routes!(approve_example))
        .routes(routes!(reject_example))
}

#[utoipa::path(get, path = "/ai-fields/rules", tag = TAG, operation_id = "ai_fields_rules_list",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Fields the AI fills, by record type: the ones modules suggest and the ones the organization set up", body = Data<Vec<RuleResponse>>),
        (status = 403, description = "Missing `ai_fields.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_rules(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<RuleResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    Ok(Json(Data::new(rules::responses(&ctx).await?)))
}

#[utoipa::path(put, path = "/ai-fields/rules", tag = TAG, operation_id = "ai_fields_rules_save",
    security(("session_cookie" = [])),
    request_body = RuleInput,
    responses(
        (status = 200, description = "Rule saved (`ai_fields.rule_saved`); returns every rule", body = Data<Vec<RuleResponse>>),
        (status = 403, description = "Missing `ai_fields.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Unknown record type or field, a way of filling the field does not support, threshold above 100 or instructions too long (`ai_fields_invalid_rule`)", body = ErrorEnvelope),
    ))]
async fn save_rule(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<RuleInput>,
) -> Result<Json<Data<Vec<RuleResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    rules::save(&ctx, input).await?;
    Ok(Json(Data::new(rules::responses(&ctx).await?)))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct RuleKey {
    record_type: String,
    field_key: String,
}

#[utoipa::path(delete, path = "/ai-fields/rules", tag = TAG, operation_id = "ai_fields_rules_reset",
    security(("session_cookie" = [])),
    params(RuleKey),
    responses(
        (status = 204, description = "Custom rule removed (`ai_fields.rule_reset`); a field a module suggests goes back to its default"),
        (status = 403, description = "Missing `ai_fields.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "The field has no custom rule (`ai_fields_rule_not_found`)", body = ErrorEnvelope),
    ))]
async fn reset_rule(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(key): Query<RuleKey>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    rules::reset(&ctx, &key.record_type, &key.field_key).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(get, path = "/ai-fields/rules/choices", tag = TAG, operation_id = "ai_fields_rules_choices",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Record types and the fields the AI can fill on each, with the ways each field can be filled", body = Data<Vec<RecordTypeChoice>>),
        (status = 403, description = "Missing `ai_fields.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn rule_choices(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<RecordTypeChoice>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&MANAGE)?;
    Ok(Json(Data::new(rules::choices(&ctx).await?)))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct SuggestionQuery {
    record_type: Option<String>,
    #[param(minimum = 1, maximum = 200)]
    limit: Option<u64>,
}

#[utoipa::path(get, path = "/ai-fields/suggestions", tag = TAG, operation_id = "ai_fields_suggestions",
    security(("session_cookie" = [])),
    params(SuggestionQuery),
    responses(
        (status = 200, description = "Review queue: values the AI was not sure about, newest first, on records the person can read, each with `input_text`, the text the AI read. Record types that review these values in a screen of their own (trait `ai_fields.own_review`, such as received messages in the triage) are left out", body = Data<Vec<DecisionResponse>>),
    ))]
async fn list_suggestions(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<SuggestionQuery>,
) -> Result<Json<Data<Vec<DecisionResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let limit = query
        .limit
        .unwrap_or(DEFAULT_SUGGESTIONS)
        .clamp(1, MAX_SUGGESTIONS);
    Ok(Json(Data::new(
        decisions::suggestions(&ctx, query.record_type.as_deref(), limit).await?,
    )))
}

#[utoipa::path(get, path = "/ai-fields/records/{record_type}/{record_id}/decisions", tag = TAG,
    operation_id = "ai_fields_record_decisions",
    security(("session_cookie" = [])),
    params(("record_type" = String, Path), ("record_id" = String, Path)),
    responses(
        (status = 200, description = "The latest AI decision for each field of the record", body = Data<Vec<DecisionResponse>>),
        (status = 404, description = "Record not found or not readable (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn record_decisions(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((record_type, record_id)): Path<(String, String)>,
) -> Result<Json<Data<Vec<DecisionResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(
        decisions::of_record(&ctx, &record_type, &record_id).await?,
    )))
}

#[utoipa::path(post, path = "/ai-fields/decisions/{id}/accept", tag = TAG, operation_id = "ai_fields_decision_accept",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    responses(
        (status = 200, description = "The suggested value was written to the record by the person", body = Data<DecisionResponse>),
        (status = 404, description = "Suggestion not found or record not editable (`ai_fields_decision_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "The suggestion was already handled (`ai_fields_decision_closed`)", body = ErrorEnvelope),
        (status = 422, description = "The AI found no value to accept (`ai_fields_decision_empty`) or the record refused it", body = ErrorEnvelope),
    ))]
async fn accept_decision(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<DecisionResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(decisions::accept(&ctx, &id).await?)))
}

#[utoipa::path(post, path = "/ai-fields/decisions/{id}/dismiss", tag = TAG, operation_id = "ai_fields_decision_dismiss",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    responses(
        (status = 200, description = "Suggestion dismissed without changing the record (`ai_fields.suggestion_dismissed`)", body = Data<DecisionResponse>),
        (status = 404, description = "Suggestion not found or record not editable (`ai_fields_decision_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "The suggestion was already handled (`ai_fields_decision_closed`)", body = ErrorEnvelope),
    ))]
async fn dismiss_decision(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<DecisionResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(decisions::dismiss(&ctx, &id).await?)))
}

#[utoipa::path(post, path = "/ai-fields/fill", tag = TAG, operation_id = "ai_fields_fill",
    security(("session_cookie" = [])),
    request_body = FillRequest,
    responses(
        (status = 200, description = "Empty fields filled now; values the AI was not sure about wait in the review queue", body = Data<Vec<DecisionResponse>>),
        (status = 404, description = "Record not found or not editable (`record_not_found`)", body = ErrorEnvelope),
        (status = 503, description = "AI is not set up for filling fields (`ai_fields_not_configured`) or the provider failed", body = ErrorEnvelope),
    ))]
async fn fill_record(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<FillRequest>,
) -> Result<Json<Data<Vec<DecisionResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let record = accessible_record(
        &ctx,
        &request.record_type,
        &request.record_id,
        RecordAccess::Update,
    )
    .await?;
    let scope = ai_scope();
    let ai = ctx.with_scope(&scope);
    fill::fill(
        &ai,
        FillCommand {
            record_type: request.record_type.clone(),
            record_id: record.record_id,
            trigger: TRIGGER_MANUAL,
            overwrite: false,
            text: request.text,
            file_ids: crate::fields::file_ids(&request.file_ids)?,
            requested_by: Some(ctx.scope.user_id().as_str().to_owned()),
        },
    )
    .await?;
    Ok(Json(Data::new(
        decisions::of_record(&ctx, &request.record_type, &request.record_id).await?,
    )))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct ExampleQuery {
    #[param(example = "pending")]
    status: Option<String>,
}

#[utoipa::path(get, path = "/ai-fields/examples", tag = TAG, operation_id = "ai_fields_examples_list",
    security(("session_cookie" = [])),
    params(ExampleQuery, PaginationQuery),
    responses(
        (status = 200, description = "Corrections people made to AI values, kept as examples once a reviewer approves them", body = Page<ExampleResponse>),
        (status = 403, description = "Missing `ai_fields.review` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Unknown status (`ai_fields_invalid_example`)", body = ErrorEnvelope),
    ))]
async fn list_examples(
    State(state): State<AppState>,
    tenant: AuthContext,
    pagination: Pagination,
    Query(query): Query<ExampleQuery>,
) -> Result<Json<Page<ExampleResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&REVIEW)?;
    let status = examples::valid_status(query.status.as_deref().unwrap_or("pending"))?;
    let (items, total) = store::examples(
        ctx.pool(),
        status,
        pagination.offset(),
        u64::from(pagination.per_page),
    )
    .await?;
    let locale = rules::locale(&ctx).await;
    let mut out = Vec::with_capacity(items.len());
    for example in items {
        out.push(examples::response(&ctx, example, &locale).await);
    }
    Ok(Json(Page::new(out, total, pagination)))
}

#[utoipa::path(patch, path = "/ai-fields/examples/{id}", tag = TAG, operation_id = "ai_fields_example_edit",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    request_body = ExampleInput,
    responses(
        (status = 200, description = "Correct value or reviewer note changed (`ai_fields.example_updated`); a new version", body = Data<ExampleResponse>),
        (status = 403, description = "Missing `ai_fields.review` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Example not found (`ai_fields_example_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Someone changed it in the meantime (`ai_fields_example_changed`)", body = ErrorEnvelope),
        (status = 422, description = "Value is not an option of the field or note too long (`ai_fields_invalid_example`)", body = ErrorEnvelope),
    ))]
async fn edit_example(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<ExampleInput>,
) -> Result<Json<Data<ExampleResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&REVIEW)?;
    let example = examples::edit(&ctx, &id, input).await?;
    let locale = rules::locale(&ctx).await;
    Ok(Json(Data::new(
        examples::response(&ctx, example, &locale).await,
    )))
}

async fn review(
    state: AppState,
    tenant: AuthContext,
    id: String,
    input: ExampleReview,
    approve: bool,
) -> Result<Json<Data<ExampleResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&REVIEW)?;
    let example = examples::review(&ctx, &id, input.version, approve).await?;
    let locale = rules::locale(&ctx).await;
    Ok(Json(Data::new(
        examples::response(&ctx, example, &locale).await,
    )))
}

#[utoipa::path(post, path = "/ai-fields/examples/{id}/approve", tag = TAG, operation_id = "ai_fields_example_approve",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    request_body = ExampleReview,
    responses(
        (status = 200, description = "Example approved (`ai_fields.example_approved`); the AI sees it in the next fills of this field", body = Data<ExampleResponse>),
        (status = 403, description = "Missing `ai_fields.review` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Example not found (`ai_fields_example_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Someone changed it in the meantime (`ai_fields_example_changed`)", body = ErrorEnvelope),
        (status = 422, description = "The example has no correct value yet (`ai_fields_invalid_example`)", body = ErrorEnvelope),
    ))]
async fn approve_example(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<ExampleReview>,
) -> Result<Json<Data<ExampleResponse>>, ApiError> {
    review(state, tenant, id, input, true).await
}

#[utoipa::path(post, path = "/ai-fields/examples/{id}/reject", tag = TAG, operation_id = "ai_fields_example_reject",
    security(("session_cookie" = [])),
    params(("id" = String, Path)),
    request_body = ExampleReview,
    responses(
        (status = 200, description = "Example rejected (`ai_fields.example_rejected`); the AI no longer sees it", body = Data<ExampleResponse>),
        (status = 403, description = "Missing `ai_fields.review` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Example not found (`ai_fields_example_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Someone changed it in the meantime (`ai_fields_example_changed`)", body = ErrorEnvelope),
    ))]
async fn reject_example(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<ExampleReview>,
) -> Result<Json<Data<ExampleResponse>>, ApiError> {
    review(state, tenant, id, input, false).await
}

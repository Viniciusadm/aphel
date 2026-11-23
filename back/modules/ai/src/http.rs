use std::collections::HashMap;

use axum::Json;
use axum::extract::{Query, State};
use chrono::Utc;
use utoipa_axum::router::OpenApiRouter;

use crate::config::{AiSettings, TASK_COMPOSE, TASK_NEXT_ACTIONS, TASK_QUERY, TASK_SUMMARY};
use crate::features;
use crate::model::{
    AiCallList, AiCallListMeta, AiComposeRequest, AiComposition, AiNextActions, AiQueryRequest,
    AiQueryResult, AiRecordRequest, AiStatus, AiSummary, AiTaskStatus,
};
use crate::query::{self, MAX_QUESTION_CHARS, QUERY_INVALID};
use crate::service::{AiSession, organization};
use crate::store::{self, CallFilter};
use crate::{TAG, USE, VIEW_USAGE};
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) const INVALID_CALLS_QUERY: &str = "ai_invalid_calls_query";
const DEFAULT_PER_PAGE: u32 = 25;
const MAX_PER_PAGE: u32 = 100;
const RECORD_TYPE_MAX_CHARS: usize = 64;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(utoipa_axum::routes!(status))
        .routes(utoipa_axum::routes!(summary))
        .routes(utoipa_axum::routes!(next_actions))
        .routes(utoipa_axum::routes!(compose))
        .routes(utoipa_axum::routes!(natural_query))
        .routes(utoipa_axum::routes!(calls))
}

#[utoipa::path(
    get,
    path = "/ai/status",
    tag = TAG,
    operation_id = "ai_status",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Whether AI is set up, which tasks are on and routed to a model, the daily limit and today's usage", body = Data<AiStatus>),
        (status = 403, description = "Missing `ai.use` and `ai.view_usage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Module disabled (`module_disabled`)", body = ErrorEnvelope),
    )
)]
async fn status(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<AiStatus>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let scope = ctx.scope;
    if scope.scope_for(&VIEW_USAGE).is_none() {
        scope.require(&USE)?;
    }
    let settings = AiSettings::load(&ctx).await?;
    let routes = crate::profiles::routes(&ctx).await?;
    let mut tasks = Vec::new();
    for task in aphel_sdk::ai::tasks(&ctx) {
        tasks.push(AiTaskStatus {
            key: task.key.to_owned(),
            labels: crate::profiles::task_labels(&task),
            enabled: routes
                .get(&crate::profiles::task_target(task.key))
                .is_none_or(|route| route.enabled),
            routed: aphel_sdk::ai::AiGateway::is_routed(&crate::gateway::Gateway, &ctx, task.key)
                .await?,
        });
    }
    let configured = tasks.iter().any(|task| task.routed);
    let providers = crate::profiles::list(&ctx)
        .await?
        .into_iter()
        .filter(|profile| profile.is_active)
        .map(|profile| crate::model::AiStatusProvider {
            name: profile.name,
            base_url: profile.base_url,
        })
        .collect();
    let organization = organization(&ctx).await?;
    let today = Utc::now()
        .with_timezone(&organization.timezone)
        .date_naive();
    let used_today = store::used_on(ctx.pool(), today).await?;
    Ok(Json(Data {
        data: AiStatus {
            configured,
            providers,
            daily_limit: settings.daily_limit,
            used_today,
            remaining_today: settings.daily_limit.saturating_sub(used_today),
            user_hourly_limit: settings.user_hourly_limit,
            send_personal_data: settings.send_personal_data,
            tasks,
        },
    }))
}

#[utoipa::path(
    post,
    path = "/ai/summary",
    tag = TAG,
    operation_id = "ai_summary",
    security(("session_cookie" = [])),
    request_body = AiRecordRequest,
    responses(
        (status = 200, description = "Summary of a contact, company or deal written by the configured provider from data the user can read (sensitive fields never leave), with the records used as sources", body = Data<AiSummary>),
        (status = 403, description = "Missing `ai.use` or read access (`permission_denied`), or task turned off (`ai_task_disabled`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found or not visible (`ai_record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Unsupported record type (`ai_unsupported_record_type`) or the model declined (`ai_refused`)", body = ErrorEnvelope),
        (status = 429, description = "Organization daily limit (`ai_limit_reached`), user hourly limit (`ai_user_limit_reached`) or provider rate limit (`ai_provider_rate_limited`)", body = ErrorEnvelope),
        (status = 503, description = "Provider not configured (`ai_not_configured`) or failed (`ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout`, `ai_empty_response`)", body = ErrorEnvelope),
    )
)]
async fn summary(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<AiRecordRequest>,
) -> Result<Json<Data<AiSummary>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let scope = ctx.scope;
    scope.require(&USE)?;
    crate::context::ensure_context_type(&ctx, &request.record_type)?;
    let session = AiSession::open(&ctx, TASK_SUMMARY).await?;
    let data = features::summary(&ctx, &session, &request.record_type, &request.record_id).await?;
    Ok(Json(Data { data }))
}

#[utoipa::path(
    post,
    path = "/ai/next-actions",
    tag = TAG,
    operation_id = "ai_next_actions",
    security(("session_cookie" = [])),
    request_body = AiRecordRequest,
    responses(
        (status = 200, description = "Up to 5 suggested next actions (`title`, `due_in_days`, `reason`). Nothing is created: the client turns a suggestion into a task only when the user asks, through `POST /api/v1/tasks`", body = Data<AiNextActions>),
        (status = 403, description = "Missing `ai.use` or read access (`permission_denied`), or task turned off (`ai_task_disabled`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found or not visible (`ai_record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Unsupported record type (`ai_unsupported_record_type`) or the model declined (`ai_refused`)", body = ErrorEnvelope),
        (status = 429, description = "`ai_limit_reached`, `ai_user_limit_reached` or `ai_provider_rate_limited`", body = ErrorEnvelope),
        (status = 503, description = "`ai_not_configured`, `ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout`, `ai_empty_response` or `ai_invalid_response` (the answer was not the expected JSON)", body = ErrorEnvelope),
    )
)]
async fn next_actions(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<AiRecordRequest>,
) -> Result<Json<Data<AiNextActions>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let scope = ctx.scope;
    scope.require(&USE)?;
    crate::context::ensure_context_type(&ctx, &request.record_type)?;
    let session = AiSession::open(&ctx, TASK_NEXT_ACTIONS).await?;
    let data =
        features::next_actions(&ctx, &session, &request.record_type, &request.record_id).await?;
    Ok(Json(Data { data }))
}

#[utoipa::path(
    post,
    path = "/ai/compose",
    tag = TAG,
    operation_id = "ai_compose",
    security(("session_cookie" = [])),
    request_body = AiComposeRequest,
    responses(
        (status = 200, description = "Suggested text for a note, e-mail or message following the instruction (rewrite, summarize, change tone, reply…). With `record_type` + `record_id` the record (without sensitive fields) goes as context. Nothing is saved", body = Data<AiComposition>),
        (status = 403, description = "Missing `ai.use` (`permission_denied`) or task turned off (`ai_task_disabled`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found or not visible (`ai_record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid body (`ai_invalid_instruction` with `details.fields`, `invalid_json`), unsupported record type (`ai_unsupported_record_type`) or the model declined (`ai_refused`)", body = ErrorEnvelope),
        (status = 429, description = "`ai_limit_reached`, `ai_user_limit_reached` or `ai_provider_rate_limited`", body = ErrorEnvelope),
        (status = 503, description = "`ai_not_configured`, `ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout` or `ai_empty_response`", body = ErrorEnvelope),
    )
)]
async fn compose(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<AiComposeRequest>,
) -> Result<Json<Data<AiComposition>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let scope = ctx.scope;
    scope.require(&USE)?;
    features::validate_compose(&request)?;
    if let Some(record_type) = &request.record_type {
        crate::context::ensure_context_type(&ctx, record_type)?;
    }
    let session = AiSession::open(&ctx, TASK_COMPOSE).await?;
    let data = features::compose(&ctx, &session, request).await?;
    Ok(Json(Data { data }))
}

fn validate_query(request: &AiQueryRequest) -> Result<(), AppError> {
    let record_type = request.record_type.trim();
    let valid_type = !record_type.is_empty()
        && record_type.len() <= RECORD_TYPE_MAX_CHARS
        && record_type.chars().all(|character| {
            character.is_ascii_lowercase()
                || character.is_ascii_digit()
                || character == '_'
                || character == '.'
        });
    let question = request.question.trim();
    let mut violations = Vec::new();
    if !valid_type {
        violations.push(FieldViolation::new(
            "record_type",
            "is not a valid record type",
        ));
    }
    if question.is_empty() {
        violations.push(FieldViolation::new("question", "is required"));
    } else if question.chars().count() > MAX_QUESTION_CHARS {
        violations.push(FieldViolation::new(
            "question",
            format!("must have at most {MAX_QUESTION_CHARS} characters"),
        ));
    }
    if violations.is_empty() {
        Ok(())
    } else {
        Err(AppError::invalid_fields_code(
            QUERY_INVALID,
            "invalid question",
            violations,
        ))
    }
}

#[utoipa::path(
    post,
    path = "/ai/query",
    tag = TAG,
    operation_id = "ai_query",
    security(("session_cookie" = [])),
    request_body = AiQueryRequest,
    responses(
        (status = 200, description = "A filter AST (the same format as `filter` in the record lists) generated from the question, validated against the field registry and executed read-only to count matches, plus a short explanation. The AI never produces SQL and nothing runs besides the validated filter; the client shows the filter and applies it only when the user confirms. The provider receives the question and the filterable non-sensitive field definitions (key, label, type, options), never record data", body = Data<AiQueryResult>),
        (status = 403, description = "Missing `ai.use` or read access to the record type (`permission_denied`), or task turned off (`ai_task_disabled`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid body (`ai_query_invalid` with `details.fields`), no usable fields (`ai_query_no_fields`), the question cannot be a filter (`ai_query_unanswerable`, with the AI's reason) or the AI produced an invalid filter twice (`ai_query_invalid`)", body = ErrorEnvelope),
        (status = 429, description = "`ai_limit_reached`, `ai_user_limit_reached` or `ai_provider_rate_limited`", body = ErrorEnvelope),
        (status = 503, description = "`ai_not_configured`, `ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout` or `ai_empty_response`", body = ErrorEnvelope),
    )
)]
async fn natural_query(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<AiQueryRequest>,
) -> Result<Json<Data<AiQueryResult>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let scope = ctx.scope;
    scope.require(&USE)?;
    validate_query(&request)?;
    let session = AiSession::open(&ctx, TASK_QUERY).await?;
    let generated = query::generate(
        &ctx,
        &session,
        request.record_type.trim(),
        request.question.trim(),
    )
    .await?;
    Ok(Json(Data {
        data: AiQueryResult {
            filter: generated.filter,
            total: generated.total,
            explanation: generated.explanation,
            provider: generated.provider,
            model: generated.model,
        },
    }))
}

fn page_param(params: &HashMap<String, String>, key: &str, default: u32) -> Result<u32, AppError> {
    match params.get(key) {
        None => Ok(default),
        Some(value) => value
            .parse::<u32>()
            .ok()
            .filter(|value| *value >= 1)
            .ok_or_else(|| {
                AppError::validation_code(
                    INVALID_CALLS_QUERY,
                    format!("{key} must be a positive integer"),
                )
            }),
    }
}

#[utoipa::path(
    get,
    path = "/ai/calls",
    tag = TAG,
    operation_id = "ai_calls",
    security(("session_cookie" = [])),
    params(
        ("task" = Option<String>, Query, description = "Task key, such as ai.summary or ai_fields.classify"),
        ("status" = Option<String>, Query, description = "success or error"),
        ("page" = Option<u32>, Query, description = "Page (from 1)"),
        ("per_page" = Option<u32>, Query, description = "Items per page (1 to 100, default 25)"),
    ),
    responses(
        (status = 200, description = "Log of AI calls, newest first: who, task, provider, model, status, tokens, cost in USD (from the model prices), duration, error code, related record and correlation. One row per attempt: a fallback to the next routed model adds a row with a higher `attempt`. Prompts and answers are kept only when keep_prompts_days is set. `meta` adds today's usage, the daily limit and totals of the last 30 days", body = AiCallList),
        (status = 403, description = "Missing `ai.view_usage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid task, status or pagination (`ai_invalid_calls_query`)", body = ErrorEnvelope),
    )
)]
async fn calls(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(params): Query<HashMap<String, String>>,
) -> Result<Json<AiCallList>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let scope = ctx.scope;
    scope.require(&VIEW_USAGE)?;
    let task = match params
        .get("task")
        .map(|value| value.trim())
        .filter(|value| !value.is_empty())
    {
        None => None,
        Some(value) if value.chars().count() <= 100 => Some(value.to_owned()),
        Some(_) => {
            return Err(AppError::validation_code(INVALID_CALLS_QUERY, "task is too long").into());
        }
    };
    let status = match params.get("status").filter(|value| !value.is_empty()) {
        None => None,
        Some(value) if value == "success" || value == "error" => Some(value.clone()),
        Some(_) => {
            return Err(AppError::validation_code(
                INVALID_CALLS_QUERY,
                "status must be success or error",
            )
            .into());
        }
    };
    let page = page_param(&params, "page", 1)?;
    let per_page = page_param(&params, "per_page", DEFAULT_PER_PAGE)?.min(MAX_PER_PAGE);
    let pool = ctx.pool();
    let (data, total) = store::list_calls(
        pool,
        &CallFilter { task, status },
        u64::from(page - 1) * u64::from(per_page),
        u64::from(per_page),
    )
    .await?;
    let settings = AiSettings::load(&ctx).await?;
    let organization = organization(&ctx).await?;
    let today = Utc::now()
        .with_timezone(&organization.timezone)
        .date_naive();
    let used_today = store::used_on(pool, today).await?;
    let last_30_days = store::totals_since(pool, store::thirty_days_ago()).await?;
    Ok(Json(AiCallList {
        data,
        meta: AiCallListMeta {
            total,
            page,
            per_page,
            used_today,
            daily_limit: settings.daily_limit,
            last_30_days,
        },
    }))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn request(record_type: &str, question: &str) -> AiQueryRequest {
        AiQueryRequest {
            record_type: record_type.to_owned(),
            question: question.to_owned(),
        }
    }

    #[test]
    fn query_accepts_namespaced_record_types() {
        assert!(validate_query(&request("acme.gadget", "criados nos últimos 30 dias")).is_ok());
        assert!(validate_query(&request("acme.widget", "meus itens")).is_ok());
    }

    #[test]
    fn query_rejects_bad_record_types_and_empty_questions() {
        assert!(validate_query(&request("Acme.Widget", "x")).is_err());
        assert!(validate_query(&request("people;drop", "x")).is_err());
        assert!(validate_query(&request("acme.widget", "   ")).is_err());
    }
}

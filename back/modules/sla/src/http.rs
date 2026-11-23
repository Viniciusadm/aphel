use std::collections::BTreeMap;

use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde::{Deserialize, Serialize};
use utoipa::{IntoParams, ToSchema};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::model::{Clock, Policy, Target};
use crate::policies::{self, PolicyInput};
use crate::store;
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{
    Data, ErrorEnvelope, double_option, timestamp as instant,
};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, IfMatch, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::records::{RecordAccess, accessible_record};

pub(crate) const TAG: &str = "sla";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_policies, create_policy))
        .routes(routes!(update_policy, delete_policy))
        .routes(routes!(record_clocks))
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct TargetBody {
    #[schema(example = "resolution")]
    pub(crate) metric: String,
    #[schema(example = 480)]
    pub(crate) minutes: u32,
    #[schema(example = 70)]
    pub(crate) warning_percent: u8,
    #[schema(example = 90)]
    pub(crate) critical_percent: u8,
}

impl From<TargetBody> for Target {
    fn from(body: TargetBody) -> Self {
        Self {
            metric: body.metric,
            minutes: body.minutes,
            warning_percent: body.warning_percent,
            critical_percent: body.critical_percent,
        }
    }
}

impl From<Target> for TargetBody {
    fn from(target: Target) -> Self {
        Self {
            metric: target.metric,
            minutes: target.minutes,
            warning_percent: target.warning_percent,
            critical_percent: target.critical_percent,
        }
    }
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct PolicyResponse {
    pub(crate) id: String,
    pub(crate) name: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(example = json!({"priority": ["urgent", "high"]}))]
    pub(crate) match_rules: BTreeMap<String, Vec<String>>,
    pub(crate) calendar_id: Option<String>,
    pub(crate) paused_stage_ids: Vec<String>,
    pub(crate) targets: Vec<TargetBody>,
    pub(crate) position: i32,
    pub(crate) is_active: bool,
    pub(crate) created_at: String,
    pub(crate) updated_at: String,
}

impl From<Policy> for PolicyResponse {
    fn from(policy: Policy) -> Self {
        Self {
            id: policy.id.to_string(),
            name: policy.name,
            record_type: policy.record_type,
            match_rules: policy.match_rules,
            calendar_id: policy.calendar_id.map(|id| id.to_string()),
            paused_stage_ids: policy
                .paused_stage_ids
                .iter()
                .map(ToString::to_string)
                .collect(),
            targets: policy.targets.into_iter().map(Into::into).collect(),
            position: policy.position,
            is_active: policy.is_active,
            created_at: instant(policy.created_at),
            updated_at: instant(policy.updated_at),
        }
    }
}

#[derive(Debug, Default, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct SavePolicyRequest {
    pub(crate) name: Option<String>,
    pub(crate) record_type: Option<String>,
    pub(crate) match_rules: Option<BTreeMap<String, Vec<String>>>,
    #[serde(default, deserialize_with = "double_option")]
    #[schema(value_type = Option<String>)]
    pub(crate) calendar_id: Option<Option<String>>,
    pub(crate) paused_stage_ids: Option<Vec<String>>,
    pub(crate) targets: Option<Vec<TargetBody>>,
    pub(crate) position: Option<i32>,
    pub(crate) is_active: Option<bool>,
}

impl SavePolicyRequest {
    fn into_input(self, expected: Option<chrono::DateTime<chrono::Utc>>) -> PolicyInput {
        PolicyInput {
            name: self.name,
            record_type: self.record_type,
            match_rules: self.match_rules,
            calendar_id: self.calendar_id,
            paused_stage_ids: self.paused_stage_ids,
            targets: self
                .targets
                .map(|targets| targets.into_iter().map(Into::into).collect()),
            position: self.position,
            is_active: self.is_active,
            expected_updated_at: expected,
        }
    }
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct RecordQuery {
    #[param(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct ClockResponse {
    #[schema(example = "resolution")]
    pub(crate) metric: String,
    pub(crate) policy_id: String,
    pub(crate) target_minutes: u32,
    pub(crate) started_at: String,
    pub(crate) due_at: String,
    pub(crate) paused_at: Option<String>,
    pub(crate) paused_minutes: u32,
    pub(crate) completed_at: Option<String>,
    #[schema(example = "running")]
    pub(crate) state: String,
    #[schema(example = "warning")]
    pub(crate) level: String,
}

impl From<Clock> for ClockResponse {
    fn from(clock: Clock) -> Self {
        Self {
            metric: clock.metric,
            policy_id: clock.policy_id.to_string(),
            target_minutes: clock.target_minutes,
            started_at: instant(clock.started_at),
            due_at: instant(clock.due_at),
            paused_at: clock.paused_at.map(instant),
            paused_minutes: clock.paused_minutes,
            completed_at: clock.completed_at.map(instant),
            state: clock.state.as_str().to_owned(),
            level: clock.level,
        }
    }
}

#[utoipa::path(get, path = "/sla/policies", tag = TAG, operation_id = "sla_policies_list", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "SLA policies by kind of record and position. The first active policy whose rules match a new record starts its clocks. Needs `settings.manage`", body = Data<Vec<PolicyResponse>>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_policies(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<PolicyResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let policies = policies::list(&ctx).await?;
    Ok(Json(Data::new(
        policies.into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(post, path = "/sla/policies", tag = TAG, operation_id = "sla_policies_create", security(("session_cookie" = [])),
    request_body = SavePolicyRequest,
    responses(
        (status = 201, description = "Policy created (`sla_policy.created`). `match_rules` maps a field to accepted values (empty or absent = any); `targets` lists `first_response` and/or `resolution` with minutes of working time and the attention and critical percentages; `paused_stage_ids` are open stages where the clocks stop (waiting for the requester, for example); `calendar_id` picks a business calendar, otherwise the calendar of the record's team or of the company is used", body = Data<PolicyResponse>),
        (status = 409, description = "Name taken (`sla_policy_name_taken`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields (`validation_error`) or 200 policies already (`too_many_sla_policies`)", body = ErrorEnvelope),
    ))]
async fn create_policy(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<SavePolicyRequest>,
) -> Result<(StatusCode, Json<Data<PolicyResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let policy = policies::create(&ctx, request.into_input(None)).await?;
    Ok((StatusCode::CREATED, Json(Data::new(policy.into()))))
}

#[utoipa::path(patch, path = "/sla/policies/{policy_id}", tag = TAG, operation_id = "sla_policies_update", security(("session_cookie" = [])),
    params(("policy_id" = String, Path, description = "Policy id"), ("If-Match" = Option<String>, Header, description = "`updated_at` as read")),
    request_body = SavePolicyRequest,
    responses(
        (status = 200, description = "Policy updated (`sla_policy.updated`). Clocks already running keep the targets they started with", body = Data<PolicyResponse>),
        (status = 404, description = "Policy not found (`sla_policy_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Name taken (`sla_policy_name_taken`) or changed since (`version_conflict`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields (`validation_error`)", body = ErrorEnvelope),
    ))]
async fn update_policy(
    State(state): State<AppState>,
    tenant: AuthContext,
    IfMatch(expected): IfMatch,
    Path(policy_id): Path<String>,
    JsonBody(request): JsonBody<SavePolicyRequest>,
) -> Result<Json<Data<PolicyResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let policy = policies::update(&ctx, &policy_id, request.into_input(expected)).await?;
    Ok(Json(Data::new(policy.into())))
}

#[utoipa::path(delete, path = "/sla/policies/{policy_id}", tag = TAG, operation_id = "sla_policies_delete", security(("session_cookie" = [])),
    params(("policy_id" = String, Path, description = "Policy id")),
    responses(
        (status = 204, description = "Policy and its clocks removed (`sla_policy.deleted`)"),
        (status = 404, description = "Policy not found (`sla_policy_not_found`)", body = ErrorEnvelope),
    ))]
async fn delete_policy(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(policy_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    policies::delete(&ctx, &policy_id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(get, path = "/sla/clocks", tag = TAG, operation_id = "sla_clocks_list", security(("session_cookie" = [])),
    params(RecordQuery),
    responses(
        (status = 200, description = "SLA clocks of a record you can read: target, due time in working hours, pauses, state (`running`, `paused`, `met`, `breached`, `canceled`) and level (`normal`, `warning`, `critical`, `breached`), refreshed every minute", body = Data<Vec<ClockResponse>>),
        (status = 404, description = "Record not found or not readable (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn record_clocks(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<RecordQuery>,
) -> Result<Json<Data<Vec<ClockResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let record = accessible_record(
        &ctx,
        &query.record_type,
        &query.record_id,
        RecordAccess::Read,
    )
    .await?;
    let clocks =
        store::clocks_of(ctx.pool(), record.record_type.as_str(), record.record_id).await?;
    Ok(Json(Data::new(
        clocks.into_iter().map(Into::into).collect(),
    )))
}

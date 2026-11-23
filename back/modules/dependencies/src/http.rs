use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde::{Deserialize, Serialize};
use utoipa::{IntoParams, ToSchema};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::service::{self, Linked, Overview};
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, timestamp as instant};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::records::RecordAccess;

pub(crate) const TAG: &str = "dependencies";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_dependencies, add_dependency))
        .routes(routes!(remove_dependency))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct RecordQuery {
    #[param(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
}

#[derive(Debug, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct AddDependencyRequest {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) depends_on_type: String,
    pub(crate) depends_on_id: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct DependencyStage {
    pub(crate) id: String,
    pub(crate) name: String,
    #[schema(example = "open")]
    pub(crate) kind: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct DependencyItem {
    pub(crate) id: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) title: Option<String>,
    pub(crate) visible: bool,
    pub(crate) stage: Option<DependencyStage>,
    pub(crate) open: bool,
    pub(crate) created_at: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct DependencyOverview {
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) depends_on: Vec<DependencyItem>,
    pub(crate) dependents: Vec<DependencyItem>,
    pub(crate) open: usize,
}

impl From<Linked> for DependencyItem {
    fn from(item: Linked) -> Self {
        Self {
            id: item.dependency.id.to_string(),
            record_type: item.other.record_type.as_str().to_owned(),
            record_id: item.other.record_id.to_string(),
            title: item.title,
            visible: item.visible,
            open: service::is_open(item.stage.as_ref()),
            stage: item.stage.map(|stage| DependencyStage {
                id: stage.id.to_string(),
                name: stage.name,
                kind: stage.kind.as_str().to_owned(),
            }),
            created_at: instant(item.dependency.created_at),
        }
    }
}

impl From<Overview> for DependencyOverview {
    fn from(overview: Overview) -> Self {
        Self {
            record_type: overview.record.record_type.as_str().to_owned(),
            record_id: overview.record.record_id.to_string(),
            depends_on: overview.depends_on.into_iter().map(Into::into).collect(),
            dependents: overview.dependents.into_iter().map(Into::into).collect(),
            open: overview.open,
        }
    }
}

#[utoipa::path(get, path = "/dependencies", tag = TAG, operation_id = "dependencies_list", security(("session_cookie" = [])),
    params(RecordQuery),
    responses(
        (status = 200, description = "Records this one depends on and records that depend on it, each with its current stage. `open` counts the dependencies not yet done or canceled; while it is above 0 the record cannot move to a done stage. Records you cannot read come with `visible: false` and no title", body = Data<DependencyOverview>),
        (status = 404, description = "Record not found or not readable (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn list_dependencies(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<RecordQuery>,
) -> Result<Json<Data<DependencyOverview>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let record = service::accessible(
        &ctx,
        &query.record_type,
        &query.record_id,
        RecordAccess::Read,
    )
    .await?;
    Ok(Json(Data::new(
        service::overview(&ctx, record).await?.into(),
    )))
}

#[utoipa::path(post, path = "/dependencies", tag = TAG, operation_id = "dependencies_add", security(("session_cookie" = [])),
    request_body = AddDependencyRequest,
    responses(
        (status = 201, description = "The record now depends on the other one (`dependency.added`). Both must have stages. Adding the same pair again changes nothing", body = Data<DependencyOverview>),
        (status = 404, description = "One of the records is not found, or you cannot edit the first or read the second (`record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The pair would form a cycle (`dependency_cycle`), a record has no stages (`dependency_not_staged`) or already has 50 dependencies (`too_many_dependencies`)", body = ErrorEnvelope),
    ))]
async fn add_dependency(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<AddDependencyRequest>,
) -> Result<(StatusCode, Json<Data<DependencyOverview>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let record = service::accessible(
        &ctx,
        &request.record_type,
        &request.record_id,
        RecordAccess::Update,
    )
    .await?;
    let overview = service::add(
        &ctx,
        record,
        &request.depends_on_type,
        &request.depends_on_id,
    )
    .await?;
    Ok((StatusCode::CREATED, Json(Data::new(overview.into()))))
}

#[utoipa::path(delete, path = "/dependencies/{dependency_id}", tag = TAG, operation_id = "dependencies_remove", security(("session_cookie" = [])),
    params(("dependency_id" = String, Path, description = "Dependency id")),
    responses(
        (status = 204, description = "Dependency removed (`dependency.removed`)"),
        (status = 404, description = "Dependency not found or you cannot edit its record (`dependency_not_found`)", body = ErrorEnvelope),
    ))]
async fn remove_dependency(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(dependency_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::remove(&ctx, &dependency_id).await?;
    Ok(StatusCode::NO_CONTENT)
}

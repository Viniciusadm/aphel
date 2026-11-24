use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::dto::{
    ConnectorRequest, ConnectorResponse, ConnectorWithToken, FolderResponse, FoldersRequest,
    IntakeResponse, ReceivedFileResponse, SourceResponse,
};
use crate::service::{self, NewConnector};
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;

pub(crate) const TAG: &str = "connectors";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_connectors, create_connector))
        .routes(routes!(list_intakes))
        .routes(routes!(list_sources))
        .routes(routes!(get_connector, rename_connector, delete_connector))
        .routes(routes!(rotate_token))
        .routes(routes!(save_folders))
        .routes(routes!(recent_files))
}

fn with_token(created: NewConnector) -> ConnectorWithToken {
    ConnectorWithToken {
        connector: ConnectorResponse::new(created.connector, Vec::new()),
        token: created.token,
    }
}

#[utoipa::path(get, path = "/connectors", tag = TAG, operation_id = "connectors_list", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Local connectors with their folders, whether the agent is online (seen in the last 2 minutes), the sources it reported as configured and its version. Needs `settings.manage`", body = Data<Vec<ConnectorResponse>>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_connectors(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<ConnectorResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let connectors = service::list(&ctx).await?;
    Ok(Json(Data::new(
        connectors
            .into_iter()
            .map(|(connector, folders)| ConnectorResponse::new(connector, folders))
            .collect(),
    )))
}

#[utoipa::path(post, path = "/connectors", tag = TAG, operation_id = "connectors_create", security(("session_cookie" = [])),
    request_body = ConnectorRequest,
    responses(
        (status = 201, description = "Connector created (`connector.created`). The token is shown only now: paste it into the agent's configuration", body = Data<ConnectorWithToken>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 409, description = "Another connector has this name (`connector_name_taken`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid name (`connector_invalid`)", body = ErrorEnvelope),
    ))]
async fn create_connector(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<ConnectorRequest>,
) -> Result<(StatusCode, Json<Data<ConnectorWithToken>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let created = service::create(&ctx, &request.name).await?;
    Ok((StatusCode::CREATED, Json(Data::new(with_token(created)))))
}

#[utoipa::path(get, path = "/connectors/intakes", tag = TAG, operation_id = "connectors_intakes", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Where a watched folder can send its files: the intakes that enabled modules and plugins contribute to `connectors.intake`, with the file extensions each accepts. Needs `settings.manage`", body = Data<Vec<IntakeResponse>>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_intakes(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<IntakeResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::require_manage(&ctx)?;
    Ok(Json(Data::new(
        service::intakes().into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(get, path = "/connectors/sources", tag = TAG, operation_id = "connectors_sources", security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Local data sources that enabled modules and plugins declare in `connectors.source` (for example a local ERP database), with their query names. The agent connects to them with settings kept on its own computer. Needs `settings.manage`", body = Data<Vec<SourceResponse>>),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_sources(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<SourceResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::require_manage(&ctx)?;
    Ok(Json(Data::new(
        service::sources().into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(get, path = "/connectors/{connector_id}", tag = TAG, operation_id = "connectors_get", security(("session_cookie" = [])),
    params(("connector_id" = String, Path)),
    responses(
        (status = 200, description = "The connector and its folders. Needs `settings.manage`", body = Data<ConnectorResponse>),
        (status = 404, description = "Connector not found (`connector_not_found`)", body = ErrorEnvelope),
    ))]
async fn get_connector(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(connector_id): Path<String>,
) -> Result<Json<Data<ConnectorResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let (connector, folders) = service::get(&ctx, &connector_id).await?;
    Ok(Json(Data::new(ConnectorResponse::new(connector, folders))))
}

#[utoipa::path(patch, path = "/connectors/{connector_id}", tag = TAG, operation_id = "connectors_rename", security(("session_cookie" = [])),
    params(("connector_id" = String, Path)),
    request_body = ConnectorRequest,
    responses(
        (status = 200, description = "Connector renamed (`connector.updated`)", body = Data<ConnectorResponse>),
        (status = 404, description = "Connector not found (`connector_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Another connector has this name (`connector_name_taken`)", body = ErrorEnvelope),
    ))]
async fn rename_connector(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(connector_id): Path<String>,
    JsonBody(request): JsonBody<ConnectorRequest>,
) -> Result<Json<Data<ConnectorResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::rename(&ctx, &connector_id, &request.name).await?;
    let (connector, folders) = service::get(&ctx, &connector_id).await?;
    Ok(Json(Data::new(ConnectorResponse::new(connector, folders))))
}

#[utoipa::path(delete, path = "/connectors/{connector_id}", tag = TAG, operation_id = "connectors_delete", security(("session_cookie" = [])),
    params(("connector_id" = String, Path)),
    responses(
        (status = 204, description = "Connector deleted (`connector.deleted`); its token stops working and its file log and pending requests go away"),
        (status = 404, description = "Connector not found (`connector_not_found`)", body = ErrorEnvelope),
    ))]
async fn delete_connector(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(connector_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::delete(&ctx, &connector_id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(post, path = "/connectors/{connector_id}/token", tag = TAG, operation_id = "connectors_rotate_token", security(("session_cookie" = [])),
    params(("connector_id" = String, Path)),
    responses(
        (status = 200, description = "New token (`connector.token_rotated`), shown only now; the old one stops working at once", body = Data<ConnectorWithToken>),
        (status = 404, description = "Connector not found (`connector_not_found`)", body = ErrorEnvelope),
    ))]
async fn rotate_token(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(connector_id): Path<String>,
) -> Result<Json<Data<ConnectorWithToken>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let rotated = service::rotate_token(&ctx, &connector_id).await?;
    Ok(Json(Data::new(with_token(rotated))))
}

#[utoipa::path(put, path = "/connectors/{connector_id}/folders", tag = TAG, operation_id = "connectors_save_folders", security(("session_cookie" = [])),
    params(("connector_id" = String, Path)),
    request_body = FoldersRequest,
    responses(
        (status = 200, description = "Watched folders replaced (`connector.updated`). Each folder is a path on the agent's computer and the intake that receives its files. The agent picks the change up on its next configuration refresh", body = Data<Vec<FolderResponse>>),
        (status = 404, description = "Connector not found (`connector_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid name, path or intake, a repeated path or more than 50 folders (`connector_invalid`)", body = ErrorEnvelope),
    ))]
async fn save_folders(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(connector_id): Path<String>,
    JsonBody(request): JsonBody<FoldersRequest>,
) -> Result<Json<Data<Vec<FolderResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let folders = service::save_folders(
        &ctx,
        &connector_id,
        request.folders.into_iter().map(Into::into).collect(),
    )
    .await?;
    Ok(Json(Data::new(
        folders.into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(get, path = "/connectors/{connector_id}/files", tag = TAG, operation_id = "connectors_files", security(("session_cookie" = [])),
    params(("connector_id" = String, Path)),
    responses(
        (status = 200, description = "The last 100 files the agent sent, newest first, with what the intake did (`accepted`, `pending`, `rejected` or `error`) and its message. Kept for 180 days", body = Data<Vec<ReceivedFileResponse>>),
        (status = 404, description = "Connector not found (`connector_not_found`)", body = ErrorEnvelope),
    ))]
async fn recent_files(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(connector_id): Path<String>,
) -> Result<Json<Data<Vec<ReceivedFileResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let files = service::recent_files(&ctx, &connector_id).await?;
    Ok(Json(Data::new(files.into_iter().map(Into::into).collect())))
}

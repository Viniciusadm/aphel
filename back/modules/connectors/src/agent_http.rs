use axum::Json;
use axum::extract::multipart::MultipartRejection;
use axum::extract::{DefaultBodyLimit, Multipart, Path, Query, State};
use axum::http::{HeaderMap, StatusCode};
use axum::response::{IntoResponse, Response};
use serde::Deserialize;
use utoipa::IntoParams;
use utoipa_axum::router::{OpenApiRouter, UtoipaMethodRouterExt};
use utoipa_axum::routes;

use crate::dto::{
    AgentConfigResponse, AgentRequestResponse, AgentResultRequest, FilingReportRequest,
    HeartbeatRequest, ReceivedFileResponse,
};
use crate::model::Connector;
use crate::service::{self, IncomingFile};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{
    JsonBody, invalid_multipart, read_multipart_bytes, read_multipart_text,
};
use aphel_sdk::platform::api::state::AppState;

const MAX_TEXT_FIELD_BYTES: u64 = 2_048;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(agent_config))
        .routes(routes!(agent_heartbeat))
        .routes(routes!(agent_file).layer(DefaultBodyLimit::disable()))
        .routes(routes!(agent_filing))
        .routes(routes!(agent_next_request))
        .routes(routes!(agent_result))
}

async fn agent(state: &AppState, headers: &HeaderMap) -> Result<Connector, AppError> {
    let token = aphel_sdk::platform::api::extractors::bearer_token(headers).ok_or_else(|| {
        AppError::unauthorized_code(service::INVALID_TOKEN, "missing connector token")
    })?;
    service::authenticate(&state.db()?, &token).await
}

#[utoipa::path(get, path = "/connectors/agent/config", tag = crate::http::TAG, operation_id = "connectors_agent_config",
    responses(
        (status = 200, description = "For the agent: its folders (path, subfolders, accepted extensions) and the declared sources with their queries. Authenticated with the connector token as `Authorization: Bearer apc_…`", body = Data<AgentConfigResponse>),
        (status = 401, description = "Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`)", body = ErrorEnvelope),
    ))]
async fn agent_config(
    State(state): State<AppState>,
    headers: HeaderMap,
) -> Result<Json<Data<AgentConfigResponse>>, ApiError> {
    let connector = agent(&state, &headers).await?;
    let config = service::agent_config(&state.db()?, connector).await?;
    Ok(Json(Data::new(config.into())))
}

#[utoipa::path(post, path = "/connectors/agent/heartbeat", tag = crate::http::TAG, operation_id = "connectors_agent_heartbeat",
    request_body = HeartbeatRequest,
    responses(
        (status = 204, description = "The agent reports its version, computer name and the declared sources it has configured; only those sources get queries"),
        (status = 401, description = "Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`)", body = ErrorEnvelope),
    ))]
async fn agent_heartbeat(
    State(state): State<AppState>,
    headers: HeaderMap,
    JsonBody(request): JsonBody<HeartbeatRequest>,
) -> Result<StatusCode, ApiError> {
    let connector = agent(&state, &headers).await?;
    service::heartbeat(
        &state.db()?,
        &connector,
        request.version,
        request.host,
        request.sources,
    )
    .await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(post, path = "/connectors/agent/files", tag = crate::http::TAG, operation_id = "connectors_agent_file",
    request_body(content_type = "multipart/form-data", description = "Fields `folder_id`, `relative_path` and `file`"),
    responses(
        (status = 200, description = "What the folder's intake did with the file (`accepted`, `pending`, `rejected` or `error`, with a message). Sending the same content again answers the first result without processing it twice, so the agent can retry safely. When the folder files what it reads, `move_to` carries the destination Aphel resolved; the agent moves the file there (inside `move_to.root`, never overwriting) and reports with `POST /connectors/agent/files/{file_id}/filing`", body = Data<ReceivedFileResponse>),
        (status = 401, description = "Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`)", body = ErrorEnvelope),
        (status = 404, description = "The folder is not watched by this connector (`connector_folder_not_found`)", body = ErrorEnvelope),
        (status = 413, description = "The file is larger than the upload limit (`file_too_large`)", body = ErrorEnvelope),
        (status = 422, description = "Missing form fields (`validation_error`)", body = ErrorEnvelope),
    ))]
async fn agent_file(
    State(state): State<AppState>,
    headers: HeaderMap,
    multipart: Result<Multipart, MultipartRejection>,
) -> Result<Json<Data<ReceivedFileResponse>>, ApiError> {
    let connector = agent(&state, &headers).await?;
    let mut multipart =
        multipart.map_err(|rejection| AppError::Validation(rejection.body_text()))?;
    let (mut folder_id, mut relative_path, mut file) = (None, None, None);
    while let Some(field) = multipart.next_field().await.map_err(invalid_multipart)? {
        match field.name() {
            Some("folder_id") if folder_id.is_none() => {
                folder_id = Some(read_multipart_text(field, MAX_TEXT_FIELD_BYTES).await?);
            }
            Some("relative_path") if relative_path.is_none() => {
                relative_path = Some(read_multipart_text(field, MAX_TEXT_FIELD_BYTES).await?);
            }
            Some("file") if file.is_none() => {
                let name = field.file_name().unwrap_or("file").to_owned();
                file = Some((
                    name,
                    read_multipart_bytes(field, state.max_upload_bytes()).await?,
                ));
            }
            _ => {
                return Err(
                    AppError::Validation("unexpected or repeated form field".to_owned()).into(),
                );
            }
        }
    }
    let (Some(folder_id), Some((name, content))) = (folder_id, file) else {
        return Err(AppError::invalid_fields(
            "invalid connector file",
            vec![FieldViolation::new("file", "send folder_id and file")],
        )
        .into());
    };
    let scope = service::agent_scope(&connector);
    let ctx = Ctx::from_state(&state, &scope).await?;
    let received = service::receive_file(
        &ctx,
        &connector,
        IncomingFile {
            folder_id,
            relative_path: relative_path.unwrap_or_else(|| name.clone()),
            name,
            content,
        },
    )
    .await?;
    Ok(Json(Data::new(received.into())))
}

#[utoipa::path(post, path = "/connectors/agent/files/{file_id}/filing", tag = crate::http::TAG, operation_id = "connectors_agent_filing",
    params(("file_id" = String, Path)),
    request_body = FilingReportRequest,
    responses(
        (status = 204, description = "The agent reports where it moved a received file (`path`, which may carry a suffix when the name was taken) or why it could not (`error`)"),
        (status = 401, description = "Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`)", body = ErrorEnvelope),
        (status = 404, description = "The file was not received from this connector (`connector_file_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Neither `path` nor `error` was sent (`validation_error`)", body = ErrorEnvelope),
    ))]
async fn agent_filing(
    State(state): State<AppState>,
    headers: HeaderMap,
    Path(file_id): Path<String>,
    JsonBody(request): JsonBody<FilingReportRequest>,
) -> Result<StatusCode, ApiError> {
    let connector = agent(&state, &headers).await?;
    let scope = service::agent_scope(&connector);
    let ctx = Ctx::from_state(&state, &scope).await?;
    service::report_filing(&ctx, &connector, &file_id, request.path, request.error).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct WaitParams {
    #[serde(default)]
    #[param(example = 25)]
    wait: Option<u32>,
}

#[utoipa::path(get, path = "/connectors/agent/requests", tag = crate::http::TAG, operation_id = "connectors_agent_next_request",
    params(WaitParams),
    responses(
        (status = 200, description = "The next query to run on one of the sources this agent has configured, already reserved for it. `wait` (up to 25 seconds) keeps the request open until one arrives", body = Data<AgentRequestResponse>),
        (status = 204, description = "Nothing to run; ask again"),
        (status = 401, description = "Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`)", body = ErrorEnvelope),
    ))]
async fn agent_next_request(
    State(state): State<AppState>,
    headers: HeaderMap,
    Query(params): Query<WaitParams>,
) -> Result<Response, ApiError> {
    let connector = agent(&state, &headers).await?;
    let scope = service::agent_scope(&connector);
    let ctx = Ctx::from_state(&state, &scope).await?;
    let next = service::next_request(&ctx, &connector, params.wait.unwrap_or(0)).await?;
    Ok(match next {
        Some((request, query)) => Json(Data::new(AgentRequestResponse {
            id: request.id.to_string(),
            source: request.source,
            query: request.query,
            statement: query.statement,
            params: request.params,
        }))
        .into_response(),
        None => StatusCode::NO_CONTENT.into_response(),
    })
}

#[utoipa::path(post, path = "/connectors/agent/requests/{request_id}/result", tag = crate::http::TAG, operation_id = "connectors_agent_result",
    params(("request_id" = String, Path)),
    request_body = AgentResultRequest,
    responses(
        (status = 204, description = "Answer to a reserved query: the rows (up to 10,000 are kept) or the error the source gave"),
        (status = 401, description = "Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`)", body = ErrorEnvelope),
        (status = 404, description = "The query is not reserved for this agent or was already answered or expired (`connector_request_not_found`)", body = ErrorEnvelope),
    ))]
async fn agent_result(
    State(state): State<AppState>,
    headers: HeaderMap,
    Path(request_id): Path<String>,
    JsonBody(request): JsonBody<AgentResultRequest>,
) -> Result<StatusCode, ApiError> {
    let connector = agent(&state, &headers).await?;
    let scope = service::agent_scope(&connector);
    let ctx = Ctx::from_state(&state, &scope).await?;
    service::finish_request(&ctx, &connector, &request_id, request.rows, request.error).await?;
    Ok(StatusCode::NO_CONTENT)
}

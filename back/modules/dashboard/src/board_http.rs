use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::boards;
use crate::dto::{DashboardBoardRequest, DashboardBoardResponse, WidgetDataResponse};
use crate::http::TAG;
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_boards, create_board))
        .routes(routes!(get_board, update_board, delete_board))
        .routes(routes!(board_widget_data))
}

fn board_id(value: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(value)
        .map_err(|_| AppError::not_found_code(boards::BOARD_NOT_FOUND, "dashboard board not found"))
}

#[utoipa::path(
    get,
    path = "/dashboard/boards",
    tag = TAG,
    operation_id = "dashboard_boards_list",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Named boards for screens and rooms. A paired device (TV) sees only the boards given to it, and only the widgets marked safe for public display; people see every board with the widgets their permissions allow", body = Data<Vec<DashboardBoardResponse>>),
        (status = 401, description = "Missing or invalid credentials", body = ErrorEnvelope),
    )
)]
async fn list_boards(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<DashboardBoardResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(
        boards::list(&ctx)
            .await?
            .into_iter()
            .map(Into::into)
            .collect(),
    )))
}

#[utoipa::path(
    post,
    path = "/dashboard/boards",
    tag = TAG,
    operation_id = "dashboard_boards_create",
    security(("session_cookie" = [])),
    request_body = DashboardBoardRequest,
    responses(
        (status = 201, description = "Board created (`dashboard_board.created`): pages of widgets shown in rotation, the period, an optional team filter, rotation and refresh intervals and the paired devices that show it. Needs `dashboard.manage_boards`", body = Data<DashboardBoardResponse>),
        (status = 403, description = "Missing `dashboard.manage_boards` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid board (`validation_error`, `dashboard_board_name_taken`)", body = ErrorEnvelope),
    )
)]
async fn create_board(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<DashboardBoardRequest>,
) -> Result<(StatusCode, Json<Data<DashboardBoardResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let board = boards::save(&ctx, None, request.into_input()).await?;
    Ok((StatusCode::CREATED, Json(Data::new(board.into()))))
}

#[utoipa::path(
    get,
    path = "/dashboard/boards/{board_id}",
    tag = TAG,
    operation_id = "dashboard_boards_get",
    security(("session_cookie" = [])),
    params(("board_id" = String, Path, description = "Board id")),
    responses(
        (status = 200, description = "One board, with the widgets the caller may see", body = Data<DashboardBoardResponse>),
        (status = 404, description = "Unknown board, or not given to this device (`dashboard_board_not_found`)", body = ErrorEnvelope),
    )
)]
async fn get_board(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<DashboardBoardResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(
        boards::get(&ctx, board_id(&id)?).await?.into(),
    )))
}

#[utoipa::path(
    put,
    path = "/dashboard/boards/{board_id}",
    tag = TAG,
    operation_id = "dashboard_boards_update",
    security(("session_cookie" = [])),
    params(("board_id" = String, Path, description = "Board id")),
    request_body = DashboardBoardRequest,
    responses(
        (status = 200, description = "Board replaced (`dashboard_board.updated`). Needs `dashboard.manage_boards`", body = Data<DashboardBoardResponse>),
        (status = 403, description = "Missing `dashboard.manage_boards` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown board (`dashboard_board_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid board (`validation_error`, `dashboard_board_name_taken`)", body = ErrorEnvelope),
    )
)]
async fn update_board(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(request): JsonBody<DashboardBoardRequest>,
) -> Result<Json<Data<DashboardBoardResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let board = boards::save(&ctx, Some(board_id(&id)?), request.into_input()).await?;
    Ok(Json(Data::new(board.into())))
}

#[utoipa::path(
    delete,
    path = "/dashboard/boards/{board_id}",
    tag = TAG,
    operation_id = "dashboard_boards_delete",
    security(("session_cookie" = [])),
    params(("board_id" = String, Path, description = "Board id")),
    responses(
        (status = 204, description = "Board deleted (`dashboard_board.deleted`). Needs `dashboard.manage_boards`"),
        (status = 403, description = "Missing `dashboard.manage_boards` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown board (`dashboard_board_not_found`)", body = ErrorEnvelope),
    )
)]
async fn delete_board(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    boards::delete(&ctx, board_id(&id)?).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(
    get,
    path = "/dashboard/boards/{board_id}/widgets/{widget_id}/data",
    tag = TAG,
    operation_id = "dashboard_boards_widget_data",
    security(("session_cookie" = [])),
    params(
        ("board_id" = String, Path, description = "Board id"),
        ("widget_id" = String, Path, description = "Widget id inside the board"),
    ),
    responses(
        (status = 200, description = "Data of one widget of the board, with the board period and team filter, under the caller's permissions. A device only reaches widgets safe for public display", body = Data<WidgetDataResponse>),
        (status = 403, description = "The widget is not shown to the caller (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown board (`dashboard_board_not_found`)", body = ErrorEnvelope),
    )
)]
async fn board_widget_data(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((id, widget_id)): Path<(String, String)>,
) -> Result<Json<Data<WidgetDataResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let data = boards::widget_data(&ctx, board_id(&id)?, &widget_id).await?;
    Ok(Json(Data::new(data.into())))
}

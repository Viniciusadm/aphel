use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::dto::{BusinessCalendarResponse, SaveBusinessCalendarRequest};
use crate::service;
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, ClientInfo, IfMatch, JsonBody};
use aphel_sdk::platform::api::state::AppState;

pub(crate) const TAG: &str = "business-calendars";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_calendars, create_calendar))
        .routes(routes!(get_calendar, update_calendar, delete_calendar))
}

#[utoipa::path(
    get,
    path = "/business-calendars",
    tag = TAG,
    operation_id = "business_calendars_list",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Business calendars, the default first. Any member can read them. Without calendars, business time uses Monday to Friday, 09:00 to 18:00 in the organization time zone", body = Data<Vec<BusinessCalendarResponse>>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
    )
)]
async fn list_calendars(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<BusinessCalendarResponse>>>, ApiError> {
    let calendars = service::list(&Ctx::from_state(&state, &tenant.scope).await?).await?;
    Ok(Json(Data::new(
        calendars.into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(
    post,
    path = "/business-calendars",
    tag = TAG,
    operation_id = "business_calendars_create",
    security(("session_cookie" = [])),
    request_body = SaveBusinessCalendarRequest,
    responses(
        (status = 201, description = "Calendar created (`business_calendar.created`). Omitted hours default to Monday to Friday, 09:00 to 18:00, and the time zone to the organization's. The first calendar becomes the default; `is_default` moves the default to this one. A team listed in `team_ids` leaves any other calendar", body = Data<BusinessCalendarResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`, `insufficient_scope`)", body = ErrorEnvelope),
        (status = 409, description = "Another calendar has this name (`business_calendar_name_taken`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid name, time zone, hours, closed days or teams (`validation_error`), or the organization already has the maximum number of calendars (`too_many_business_calendars`)", body = ErrorEnvelope),
    )
)]
async fn create_calendar(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    JsonBody(request): JsonBody<SaveBusinessCalendarRequest>,
) -> Result<(StatusCode, Json<Data<BusinessCalendarResponse>>), ApiError> {
    let calendar = service::create(
        &Ctx::from_state(&state, &tenant.scope).await?,
        request.into_command(client.0.ip, None),
    )
    .await?;
    Ok((StatusCode::CREATED, Json(Data::new(calendar.into()))))
}

#[utoipa::path(
    get,
    path = "/business-calendars/{calendar_id}",
    tag = TAG,
    operation_id = "business_calendars_get",
    security(("session_cookie" = [])),
    params(("calendar_id" = String, Path, description = "Calendar id")),
    responses(
        (status = 200, description = "Calendar with its weekly hours, closed days and teams. Any member can read it", body = Data<BusinessCalendarResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 404, description = "Calendar not found (`business_calendar_not_found`)", body = ErrorEnvelope),
    )
)]
async fn get_calendar(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(calendar_id): Path<String>,
) -> Result<Json<Data<BusinessCalendarResponse>>, ApiError> {
    let calendar =
        service::get(&Ctx::from_state(&state, &tenant.scope).await?, &calendar_id).await?;
    Ok(Json(Data::new(calendar.into())))
}

#[utoipa::path(
    patch,
    path = "/business-calendars/{calendar_id}",
    tag = TAG,
    operation_id = "business_calendars_update",
    security(("session_cookie" = [])),
    params(
        ("calendar_id" = String, Path, description = "Calendar id"),
        ("If-Match" = Option<String>, Header, description = "`updated_at` of the calendar as read (ISO-8601, quotes optional); the update fails with 409 when it changed since"),
    ),
    request_body = SaveBusinessCalendarRequest,
    responses(
        (status = 200, description = "Calendar updated (`business_calendar.updated`); omitted properties stay unchanged and `weekly_hours`, `closures` and `team_ids` replace the whole list", body = Data<BusinessCalendarResponse>),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`, `insufficient_scope`)", body = ErrorEnvelope),
        (status = 404, description = "Calendar not found (`business_calendar_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Another calendar has this name (`business_calendar_name_taken`) or the calendar changed since the `If-Match` version (`version_conflict`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields (`validation_error`) or `is_default: false` on the default calendar (`business_calendar_default_required`)", body = ErrorEnvelope),
    )
)]
async fn update_calendar(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    IfMatch(expected): IfMatch,
    Path(calendar_id): Path<String>,
    JsonBody(request): JsonBody<SaveBusinessCalendarRequest>,
) -> Result<Json<Data<BusinessCalendarResponse>>, ApiError> {
    let calendar = service::update(
        &Ctx::from_state(&state, &tenant.scope).await?,
        &calendar_id,
        request.into_command(client.0.ip, expected),
    )
    .await?;
    Ok(Json(Data::new(calendar.into())))
}

#[utoipa::path(
    delete,
    path = "/business-calendars/{calendar_id}",
    tag = TAG,
    operation_id = "business_calendars_delete",
    security(("session_cookie" = [])),
    params(("calendar_id" = String, Path, description = "Calendar id")),
    responses(
        (status = 204, description = "Calendar deleted (`business_calendar.deleted`); its teams fall back to a parent team's calendar or the default"),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`, `insufficient_scope`)", body = ErrorEnvelope),
        (status = 404, description = "Calendar not found (`business_calendar_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The default calendar cannot be deleted (`business_calendar_default_required`)", body = ErrorEnvelope),
    )
)]
async fn delete_calendar(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    Path(calendar_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    service::delete(
        &Ctx::from_state(&state, &tenant.scope).await?,
        &calendar_id,
        client.0.ip,
    )
    .await?;
    Ok(StatusCode::NO_CONTENT)
}

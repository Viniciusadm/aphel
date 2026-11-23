use axum::Json;
use axum::extract::{Path, State};
use axum::http::{HeaderMap, StatusCode, header};
use axum::response::{IntoResponse, Response};
use chrono::Utc;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::api::dto::api_tokens::{
    ApiTokenResponse, CreateApiTokenRequest, DevicePairingResponse, PairDeviceRequest,
    PairedDeviceResponse,
};
use crate::api::dto::common::{Data, ErrorEnvelope};
use crate::api::error::ApiError;
use crate::api::extractors::{ClientInfo, JsonBody, SessionContext};
use crate::api::routes::v1::api_tokens::api_token_use_cases;
use crate::api::session_cookie;
use crate::api::state::AppState;
use crate::errors::AppError;

pub const TAG: &str = "devices";
const TOO_MANY_PAIRING_ATTEMPTS: &str = "too many pairing attempts; wait a few minutes";

pub fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_devices, create_device))
        .routes(routes!(issue_pairing_code))
        .routes(routes!(revoke_device))
}

pub fn public_router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(pair_device))
        .routes(routes!(forget_device))
}

#[utoipa::path(
    get,
    path = "/devices",
    tag = TAG,
    operation_id = "devices_list",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Paired screens and other unattended devices, active ones first. Needs `settings.manage`", body = Data<Vec<ApiTokenResponse>>),
        (status = 401, description = "Missing or invalid session", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
    )
)]
async fn list_devices(
    State(state): State<AppState>,
    session: SessionContext,
) -> Result<Json<Data<Vec<ApiTokenResponse>>>, ApiError> {
    session.ensure_two_factor_compliant()?;
    let devices = api_token_use_cases(&state)?
        .list_devices(&session.0.scope)
        .await?;
    Ok(Json(Data::new(
        devices.into_iter().map(Into::into).collect(),
    )))
}

#[utoipa::path(
    post,
    path = "/devices",
    tag = TAG,
    operation_id = "devices_create",
    security(("session_cookie" = [])),
    request_body = CreateApiTokenRequest,
    responses(
        (status = 201, description = "Device created (`api_token.created`) with a pairing code valid for 15 minutes. Type the code on the screen (`POST /public/devices/pair`); the device then reads with the chosen scopes, limited to your own permissions, and can never write. Needs `settings.manage`", body = Data<DevicePairingResponse>),
        (status = 401, description = "Missing or invalid session", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid name, scopes or expiry (`validation_error`)", body = ErrorEnvelope),
    )
)]
async fn create_device(
    State(state): State<AppState>,
    session: SessionContext,
    client: ClientInfo,
    JsonBody(request): JsonBody<CreateApiTokenRequest>,
) -> Result<(StatusCode, Json<Data<DevicePairingResponse>>), ApiError> {
    session.ensure_two_factor_compliant()?;
    let pairing = api_token_use_cases(&state)?
        .create_device(&session.0.scope, request.into_command(client.0.ip))
        .await?;
    Ok((StatusCode::CREATED, Json(Data::new(pairing.into()))))
}

#[utoipa::path(
    post,
    path = "/devices/{device_id}/pairing",
    tag = TAG,
    operation_id = "devices_pairing_code",
    security(("session_cookie" = [])),
    params(("device_id" = String, Path, description = "Device id")),
    responses(
        (status = 200, description = "New pairing code valid for 15 minutes (`api_token.pairing_issued`). Pairing again signs out the screen that used the device before", body = Data<DevicePairingResponse>),
        (status = 401, description = "Missing or invalid session", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Device not found or revoked (`api_token_not_found`)", body = ErrorEnvelope),
    )
)]
async fn issue_pairing_code(
    State(state): State<AppState>,
    session: SessionContext,
    client: ClientInfo,
    Path(device_id): Path<String>,
) -> Result<Json<Data<DevicePairingResponse>>, ApiError> {
    session.ensure_two_factor_compliant()?;
    let pairing = api_token_use_cases(&state)?
        .issue_pairing_code(&session.0.scope, &device_id, client.0.ip)
        .await?;
    Ok(Json(Data::new(pairing.into())))
}

#[utoipa::path(
    post,
    path = "/devices/{device_id}/revoke",
    tag = TAG,
    operation_id = "devices_revoke",
    security(("session_cookie" = [])),
    params(("device_id" = String, Path, description = "Device id")),
    responses(
        (status = 200, description = "Device revoked (`api_token.revoked`); its screen is signed out at the next request", body = Data<ApiTokenResponse>),
        (status = 401, description = "Missing or invalid session", body = ErrorEnvelope),
        (status = 404, description = "Device not found (`api_token_not_found`)", body = ErrorEnvelope),
    )
)]
async fn revoke_device(
    State(state): State<AppState>,
    session: SessionContext,
    client: ClientInfo,
    Path(device_id): Path<String>,
) -> Result<Json<Data<ApiTokenResponse>>, ApiError> {
    session.ensure_two_factor_compliant()?;
    let device = api_token_use_cases(&state)?
        .revoke(&session.0.scope, &device_id, client.0.ip)
        .await?;
    Ok(Json(Data::new(device.into())))
}

fn require_app_header(headers: &HeaderMap) -> Result<(), AppError> {
    let sent = headers
        .get("x-requested-with")
        .and_then(|value| value.to_str().ok())
        .is_some_and(|value| value.eq_ignore_ascii_case("aphel"));
    if sent {
        Ok(())
    } else {
        Err(AppError::forbidden_code(
            "csrf_header_missing",
            "requests that change data must send the X-Requested-With: aphel header",
        ))
    }
}

#[utoipa::path(
    post,
    path = "/public/devices/pair",
    tag = TAG,
    operation_id = "devices_pair",
    description = "Public. Pairs this browser with a device using the code shown to the administrator. Sets the `aphel_device` cookie (HttpOnly); from then on the browser reads with the device's scopes without a user session. Needs `X-Requested-With: aphel`.",
    request_body = PairDeviceRequest,
    responses(
        (status = 200, description = "Paired (`api_token.paired`)", body = Data<PairedDeviceResponse>),
        (status = 401, description = "Invalid or expired code (`invalid_pairing_code`)", body = ErrorEnvelope),
        (status = 403, description = "Missing `X-Requested-With: aphel` (`csrf_header_missing`)", body = ErrorEnvelope),
        (status = 429, description = "More than 10 attempts in 15 minutes from this IP (`rate_limited`)", body = ErrorEnvelope),
    )
)]
async fn pair_device(
    State(state): State<AppState>,
    headers: HeaderMap,
    client: ClientInfo,
    JsonBody(request): JsonBody<PairDeviceRequest>,
) -> Result<Response, ApiError> {
    require_app_header(&headers)?;
    state
        .rate_limits
        .device_pairing
        .check(client.ip_or_unknown(), TOO_MANY_PAIRING_ATTEMPTS)
        .await?;
    let paired = api_token_use_cases(&state)?
        .pair_device(&request.code, client.0.ip)
        .await?;
    let cookie = session_cookie::issue_device(
        &paired.secret,
        paired.token.expires_at,
        Utc::now(),
        state.secure_cookies(),
    )?;
    let body = Json(Data::new(PairedDeviceResponse {
        id: paired.token.id.to_string(),
        name: paired.token.name,
    }));
    Ok(([(header::SET_COOKIE, cookie)], body).into_response())
}

#[utoipa::path(
    post,
    path = "/public/devices/forget",
    tag = TAG,
    operation_id = "devices_forget",
    description = "Public. Removes the device cookie from this browser. The device itself stays active until an administrator revokes it.",
    responses((status = 204, description = "Cookie cleared")),
)]
async fn forget_device(State(state): State<AppState>) -> Result<Response, ApiError> {
    let cookie = session_cookie::clear_device(state.secure_cookies())?;
    Ok(([(header::SET_COOKIE, cookie)], StatusCode::NO_CONTENT).into_response())
}

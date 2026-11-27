use axum::Json;
use axum::extract::State;
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::infrastructure::{notification_phone, save_notification_phone};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;

const TAG: &str = "notifications";

pub fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new().routes(routes!(get_phone, save_phone))
}

#[derive(Debug, Serialize, ToSchema)]
pub struct NotificationPhoneResponse {
    #[schema(example = "+5561999990000")]
    pub phone: Option<String>,
    pub available: bool,
}

#[derive(Debug, Deserialize, ToSchema)]
pub struct SaveNotificationPhoneRequest {
    #[schema(example = "+55 61 99999-0000")]
    pub phone: Option<String>,
}

async fn respond(
    state: &AppState,
    tenant: &AuthContext,
) -> Result<NotificationPhoneResponse, AppError> {
    let ctx = Ctx::from_state(state, &tenant.scope).await?;
    let available = match aphel_sdk::notifications::messenger(&ctx) {
        Some(messenger) => messenger.ready(&ctx).await.unwrap_or(false),
        None => false,
    };
    Ok(NotificationPhoneResponse {
        phone: notification_phone(&state.db()?, tenant.scope.user_id().as_str()).await?,
        available,
    })
}

#[utoipa::path(get, path = "/notifications/phone", tag = TAG, operation_id = "notifications_phone_get",
    security(("session_cookie" = [])),
    description = "The phone where the signed-in user gets the notifications chosen for the `message` channel, and whether a messaging channel is set up to send them (`available`).",
    responses(
        (status = 200, description = "Notification phone", body = Data<NotificationPhoneResponse>),
        (status = 401, description = "Missing or invalid session (`unauthorized`)", body = ErrorEnvelope),
    ))]
async fn get_phone(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<NotificationPhoneResponse>>, ApiError> {
    Ok(Json(Data::new(respond(&state, &tenant).await?)))
}

#[utoipa::path(put, path = "/notifications/phone", tag = TAG, operation_id = "notifications_phone_save",
    security(("session_cookie" = [])),
    description = "Saves (or, empty, removes) the phone of the signed-in user for message notifications, in international format.",
    request_body = SaveNotificationPhoneRequest,
    responses(
        (status = 200, description = "Notification phone", body = Data<NotificationPhoneResponse>),
        (status = 401, description = "Missing or invalid session (`unauthorized`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid phone (`validation_error` on `phone`)", body = ErrorEnvelope),
    ))]
async fn save_phone(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<SaveNotificationPhoneRequest>,
) -> Result<Json<Data<NotificationPhoneResponse>>, ApiError> {
    let phone = match request
        .phone
        .as_deref()
        .map(str::trim)
        .filter(|phone| !phone.is_empty())
    {
        Some(raw) => Some(
            aphel_sdk::messaging::text::normalize_phone(raw).ok_or_else(|| {
                AppError::invalid_fields(
                    "invalid phone",
                    vec![FieldViolation::new(
                        "phone",
                        "use the international format, such as +55 61 99999-0000",
                    )],
                )
            })?,
        ),
        None => None,
    };
    save_notification_phone(
        &state.db()?,
        tenant.scope.user_id().as_str(),
        phone.as_deref(),
    )
    .await?;
    Ok(Json(Data::new(respond(&state, &tenant).await?)))
}

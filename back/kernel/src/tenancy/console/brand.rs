use axum::Json;
use axum::body::Body;
use axum::extract::multipart::MultipartRejection;
use axum::extract::{DefaultBodyLimit, Multipart, State};
use axum::http::{StatusCode, header};
use axum::response::Response;
use serde::{Deserialize, Serialize};
use serde_json::json;
use utoipa::ToSchema;
use utoipa_axum::router::{OpenApiRouter, UtoipaMethodRouterExt};
use utoipa_axum::routes;

use crate::api::dto::common::{Data, ErrorEnvelope};
use crate::api::error::ApiError;
use crate::api::extractors::{ClientInfo, JsonBody};
use crate::api::web::ConsoleShellBrand;
use crate::application::organization_profile::normalize_primary_color;
use crate::domain::organization_profile::{DEFAULT_PRODUCT_NAME, DEFAULT_THEME_COLOR};
use crate::errors::{AppError, FieldViolation};
use crate::tenancy::console::session::actor;
use crate::tenancy::console::{API_PREFIX, OperatorSession, Shared};
use crate::tenancy::record_operator_action;
use crate::tenancy::store::console_settings::{self, ConsoleSettings};

const TAG: &str = "console";
const MAX_LOGO_BYTES: usize = 1024 * 1024;
const LOGO_MIME_TYPES: [&str; 4] = ["image/png", "image/jpeg", "image/webp", "image/gif"];
const MAX_PRODUCT_NAME_LENGTH: usize = 40;

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct ConsoleBrandResponse {
    #[schema(example = "Aphel")]
    pub product_name: String,
    #[schema(example = "#4f46e5")]
    pub primary_color: Option<String>,
    pub logo_url: Option<String>,
    pub custom_name: Option<String>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct UpdateConsoleBrandRequest {
    pub product_name: Option<String>,
    pub primary_color: Option<String>,
}

impl From<&ConsoleSettings> for ConsoleBrandResponse {
    fn from(settings: &ConsoleSettings) -> Self {
        Self {
            product_name: settings
                .product_name
                .clone()
                .unwrap_or_else(|| DEFAULT_PRODUCT_NAME.to_owned()),
            primary_color: settings.primary_color.clone(),
            logo_url: settings
                .logo_mime
                .as_ref()
                .map(|_| format!("{API_PREFIX}/brand/logo?v={}", settings.version)),
            custom_name: settings.product_name.clone(),
        }
    }
}

pub(super) fn router() -> OpenApiRouter<Shared> {
    OpenApiRouter::new()
        .routes(routes!(show, update))
        .routes(routes!(logo, remove_logo))
        .routes(routes!(upload_logo).layer(DefaultBodyLimit::max(MAX_LOGO_BYTES + 64 * 1024)))
}

pub(super) async fn shell_brand(shared: &Shared) -> Option<ConsoleShellBrand> {
    let settings = console_settings::find(shared.control.pool()).await.ok()?;
    let response = ConsoleBrandResponse::from(&settings);
    Some(ConsoleShellBrand {
        name: format!("Console {}", response.product_name),
        theme_color: response
            .primary_color
            .clone()
            .unwrap_or_else(|| DEFAULT_THEME_COLOR.to_owned()),
        meta: serde_json::to_string(&response).unwrap_or_default(),
        icon: response.logo_url.clone(),
    })
}

async fn current(shared: &Shared) -> Result<ConsoleBrandResponse, AppError> {
    let settings = console_settings::find(shared.control.pool()).await?;
    Ok(ConsoleBrandResponse::from(&settings))
}

#[utoipa::path(
    get, path = "/brand", tag = TAG,
    operation_id = "console_brand",
    description = "Public. Product name, color and logo the console shows in place of the Aphel brand.",
    responses((status = 200, description = "Console brand", body = Data<ConsoleBrandResponse>))
)]
async fn show(State(shared): State<Shared>) -> Result<Json<Data<ConsoleBrandResponse>>, ApiError> {
    Ok(Json(Data::new(current(&shared).await?)))
}

#[utoipa::path(
    put, path = "/brand", tag = TAG,
    operation_id = "console_brand_update",
    description = "Changes the console product name and color; empty values go back to the defaults.",
    request_body = UpdateConsoleBrandRequest,
    responses(
        (status = 200, description = "Console brand", body = Data<ConsoleBrandResponse>),
        (status = 401, description = "Authentication required", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields", body = ErrorEnvelope),
    )
)]
async fn update(
    State(shared): State<Shared>,
    session: OperatorSession,
    client: ClientInfo,
    JsonBody(request): JsonBody<UpdateConsoleBrandRequest>,
) -> Result<Json<Data<ConsoleBrandResponse>>, ApiError> {
    let mut violations = Vec::new();
    let product_name = request
        .product_name
        .map(|name| name.trim().to_owned())
        .filter(|name| !name.is_empty());
    if product_name
        .as_ref()
        .is_some_and(|name| name.chars().count() > MAX_PRODUCT_NAME_LENGTH)
    {
        violations.push(FieldViolation::new(
            "product_name",
            format!("must have at most {MAX_PRODUCT_NAME_LENGTH} characters"),
        ));
    }
    let primary_color = normalize_primary_color(request.primary_color, &mut violations);
    if !violations.is_empty() {
        return Err(AppError::invalid_fields("invalid console brand", violations).into());
    }
    console_settings::save_texts(
        shared.control.pool(),
        product_name.as_deref(),
        primary_color.as_deref(),
    )
    .await
    .map_err(AppError::from)?;
    record_operator_action(
        shared.control.pool(),
        &actor(&session, &client),
        "console.brand_updated",
        None,
        json!({ "product_name": product_name, "primary_color": primary_color }),
    )
    .await;
    Ok(Json(Data::new(current(&shared).await?)))
}

#[utoipa::path(
    get, path = "/brand/logo", tag = TAG,
    operation_id = "console_brand_logo",
    description = "Public. The console logo.",
    responses(
        (status = 200, description = "Logo image", content_type = "image/*"),
        (status = 404, description = "No logo (`brand_image_not_found`)", body = ErrorEnvelope),
    )
)]
async fn logo(State(shared): State<Shared>) -> Result<Response, ApiError> {
    let (bytes, mime) = console_settings::logo(shared.control.pool())
        .await
        .map_err(AppError::from)?
        .ok_or_else(|| {
            AppError::not_found_code("brand_image_not_found", "the console has no logo")
        })?;
    Response::builder()
        .status(StatusCode::OK)
        .header(header::CONTENT_TYPE, mime)
        .header(header::X_CONTENT_TYPE_OPTIONS, "nosniff")
        .header(header::CACHE_CONTROL, "public, max-age=300")
        .header(
            header::CONTENT_SECURITY_POLICY,
            "default-src 'none'; sandbox",
        )
        .body(Body::from(bytes))
        .map_err(|error| AppError::Internal(format!("cannot build logo response: {error}")).into())
}

#[utoipa::path(
    put, path = "/brand/logo", tag = TAG,
    operation_id = "console_brand_logo_upload",
    description = "Replaces the console logo with the `logo` field of a multipart form: PNG, JPEG, WebP or GIF of at most 1 MB.",
    responses(
        (status = 200, description = "Console brand", body = Data<ConsoleBrandResponse>),
        (status = 401, description = "Authentication required", body = ErrorEnvelope),
        (status = 422, description = "Invalid image", body = ErrorEnvelope),
    )
)]
async fn upload_logo(
    State(shared): State<Shared>,
    session: OperatorSession,
    client: ClientInfo,
    multipart: Result<Multipart, MultipartRejection>,
) -> Result<Json<Data<ConsoleBrandResponse>>, ApiError> {
    let mut multipart = multipart
        .map_err(|_| AppError::Validation("send the logo as multipart/form-data".to_owned()))?;
    let mut logo = None;
    while let Some(field) = multipart
        .next_field()
        .await
        .map_err(|_| AppError::Validation("the form could not be read".to_owned()))?
    {
        if field.name() == Some("logo") {
            let bytes = field
                .bytes()
                .await
                .map_err(|_| AppError::Validation("the logo could not be read".to_owned()))?;
            logo = Some(bytes.to_vec());
        }
    }
    let invalid = |message: &str| {
        AppError::invalid_fields(
            "invalid logo",
            vec![FieldViolation::new("logo", message.to_owned())],
        )
    };
    let logo = logo.ok_or_else(|| invalid("is required"))?;
    if logo.len() > MAX_LOGO_BYTES {
        return Err(invalid("must have at most 1 MB").into());
    }
    let mime = infer::get(&logo)
        .map(|kind| kind.mime_type())
        .filter(|mime| LOGO_MIME_TYPES.contains(mime))
        .ok_or_else(|| invalid("must be a PNG, JPEG, WebP or GIF image"))?;
    console_settings::save_logo(shared.control.pool(), Some((&logo, mime)))
        .await
        .map_err(AppError::from)?;
    record_operator_action(
        shared.control.pool(),
        &actor(&session, &client),
        "console.brand_logo_updated",
        None,
        json!({ "size": logo.len(), "mime_type": mime }),
    )
    .await;
    Ok(Json(Data::new(current(&shared).await?)))
}

#[utoipa::path(
    delete, path = "/brand/logo", tag = TAG,
    operation_id = "console_brand_logo_remove",
    description = "Removes the console logo.",
    responses(
        (status = 200, description = "Console brand", body = Data<ConsoleBrandResponse>),
        (status = 401, description = "Authentication required", body = ErrorEnvelope),
    )
)]
async fn remove_logo(
    State(shared): State<Shared>,
    session: OperatorSession,
    client: ClientInfo,
) -> Result<Json<Data<ConsoleBrandResponse>>, ApiError> {
    console_settings::save_logo(shared.control.pool(), None)
        .await
        .map_err(AppError::from)?;
    record_operator_action(
        shared.control.pool(),
        &actor(&session, &client),
        "console.brand_logo_removed",
        None,
        json!({}),
    )
    .await;
    Ok(Json(Data::new(current(&shared).await?)))
}

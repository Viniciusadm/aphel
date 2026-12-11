use axum::Json;
use axum::body::Body;
use axum::extract::{Path, State};
use axum::http::{HeaderValue, StatusCode, header};
use axum::response::Response;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::api::dto::common::{Data, ErrorEnvelope};
use crate::api::dto::organization::{
    BrandResponse, OrganizationResponse, UpdateOrganizationRequest,
};
use crate::api::error::ApiError;
use crate::api::extractors::{AuthContext, ClientInfo, JsonBody};
use crate::api::state::AppState;
use crate::application::organization_profile::OrganizationUseCases;
use crate::domain::organization_profile::BrandImage;
use crate::errors::AppError;
use crate::infrastructure::repositories::mysql_organization_profile::MySqlOrganizationPorts;

pub const TAG: &str = "organization";

const LOGO_CONTENT_SECURITY_POLICY: &str = "default-src 'none'; sandbox";

pub fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new().routes(routes!(current_organization, update_organization))
}

pub fn public_router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(public_brand))
        .routes(routes!(brand_image))
        .routes(routes!(brand_icon))
}

#[utoipa::path(
    get,
    path = "/public/brand",
    tag = TAG,
    operation_id = "organization_brand_public",
    description = "Public. Product name, login texts, colors and image addresses the organization uses in place of the Aphel brand.",
    responses(
        (status = 200, description = "Brand of this installation", body = Data<BrandResponse>),
    )
)]
async fn public_brand(State(state): State<AppState>) -> Json<Data<BrandResponse>> {
    let config = state.configuration();
    Json(Data::new(BrandResponse::from(&config.branding)))
}

#[utoipa::path(
    get,
    path = "/organization",
    tag = TAG,
    operation_id = "organization_get",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Active organization", body = Data<OrganizationResponse>),
        (status = 401, description = "Missing or invalid session", body = ErrorEnvelope),
        (status = 403, description = "No active organization", body = ErrorEnvelope),
    )
)]
async fn current_organization(
    State(state): State<AppState>,
    _auth: AuthContext,
) -> Result<Json<Data<OrganizationResponse>>, ApiError> {
    let organization = use_cases(&state)?.current().await?;
    Ok(Json(Data::new(organization.into())))
}

#[utoipa::path(
    patch,
    path = "/organization",
    tag = TAG,
    operation_id = "organization_update",
    description = "Updates name, brand, primary color, locale, time zone and currency. Each image field (`logo_file_id`, `logo_dark_file_id`, `icon_file_id`, `login_image_file_id`) is a PNG, JPEG, WebP or GIF of at most 2 MB uploaded through `POST /files` (the icon must be square, at least 192 pixels); `null` removes it and omitting it keeps the current one. Omitting `branding` keeps the current texts. Publishes `organization.updated` and writes the audit entry.",
    security(("session_cookie" = [])),
    request_body = UpdateOrganizationRequest,
    responses(
        (status = 200, description = "Updated organization", body = Data<OrganizationResponse>),
        (status = 401, description = "Missing or invalid session", body = ErrorEnvelope),
        (status = 403, description = "Missing `settings.manage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields", body = ErrorEnvelope),
    )
)]
async fn update_organization(
    State(state): State<AppState>,
    tenant: AuthContext,
    ClientInfo(client): ClientInfo,
    JsonBody(request): JsonBody<UpdateOrganizationRequest>,
) -> Result<Json<Data<OrganizationResponse>>, ApiError> {
    let organization = use_cases(&state)?
        .update(&tenant.scope, request.into_command(client.ip))
        .await?;
    state.organization_config.invalidate();
    state.organization_config.refresh().await;
    Ok(Json(Data::new(organization.into())))
}

#[utoipa::path(
    get,
    path = "/public/brand/{image}",
    tag = TAG,
    operation_id = "organization_brand_image",
    description = "Public. Streams one brand image: `logo`, `logo-dark`, `icon` or `login-image`.",
    params(("image" = String, Path, description = "`logo`, `logo-dark`, `icon` or `login-image`")),
    responses(
        (status = 200, description = "Image", content_type = "image/*"),
        (status = 404, description = "No such image (`brand_image_not_found`)", body = ErrorEnvelope),
    )
)]
async fn brand_image(
    State(state): State<AppState>,
    Path(image): Path<String>,
) -> Result<Response, ApiError> {
    let image = BrandImage::parse(&image)
        .ok_or_else(|| AppError::not_found_code("brand_image_not_found", "no such brand image"))?;
    let download = use_cases(&state)?.brand_image(image).await?;
    let content_type = HeaderValue::from_str(&download.file.mime_type)
        .unwrap_or_else(|_| HeaderValue::from_static("application/octet-stream"));
    image_response(
        content_type,
        Some(download.file.size),
        Body::from_stream(download.content),
    )
}

#[utoipa::path(
    get,
    path = "/public/brand/icon/{size}",
    tag = TAG,
    operation_id = "organization_brand_icon",
    description = "Public. The brand icon as a square PNG of 32, 180, 192, 256 or 512 pixels, for favicons and the installed app.",
    params(("size" = u32, Path, description = "32, 180, 192, 256 or 512")),
    responses(
        (status = 200, description = "PNG icon", content_type = "image/png"),
        (status = 404, description = "No icon or unsupported size (`brand_image_not_found`)", body = ErrorEnvelope),
    )
)]
async fn brand_icon(
    State(state): State<AppState>,
    Path(size): Path<u32>,
) -> Result<Response, ApiError> {
    let bytes = use_cases(&state)?.brand_icon(size).await?;
    let length = bytes.len() as u64;
    image_response(
        HeaderValue::from_static("image/png"),
        Some(length),
        Body::from(bytes),
    )
}

fn image_response(
    content_type: HeaderValue,
    length: Option<u64>,
    body: Body,
) -> Result<Response, ApiError> {
    let mut builder = Response::builder()
        .status(StatusCode::OK)
        .header(header::CONTENT_TYPE, content_type)
        .header(header::X_CONTENT_TYPE_OPTIONS, "nosniff")
        .header(header::CACHE_CONTROL, "public, max-age=300")
        .header(
            header::CONTENT_SECURITY_POLICY,
            LOGO_CONTENT_SECURITY_POLICY,
        );
    if let Some(length) = length {
        builder = builder.header(header::CONTENT_LENGTH, length);
    }
    Ok(builder
        .body(body)
        .map_err(|error| AppError::Internal(format!("cannot build image response: {error}")))?)
}

fn use_cases(state: &AppState) -> Result<OrganizationUseCases<MySqlOrganizationPorts>, AppError> {
    Ok(OrganizationUseCases::new(MySqlOrganizationPorts::new(
        state.db()?,
        state.storage.clone(),
        state.events.clone(),
        state.audit.clone(),
    )))
}

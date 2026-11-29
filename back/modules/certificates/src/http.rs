use axum::Json;
use axum::extract::{Query, State};
use axum::http::StatusCode;
use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::{IntoParams, ToSchema};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::service;
use crate::store::{self, CertificateRow};
use crate::{MANAGE, TAG, VIEW};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, ClientInfo, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;

const MAX_FILE_BYTES: usize = 64 * 1024;
const INVALID_REQUEST: &str = "certificate_invalid_request";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(
            get_certificate,
            upload_certificate,
            remove_certificate
        ))
        .routes(routes!(list_certificates))
        .routes(routes!(list_without_certificate))
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct CertificateResponse {
    pub(crate) id: String,
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) record_name: Option<String>,
    #[schema(example = "e-cnpj")]
    pub(crate) kind: String,
    pub(crate) holder_name: String,
    pub(crate) holder_document: Option<String>,
    pub(crate) responsible_name: Option<String>,
    pub(crate) responsible_document: Option<String>,
    pub(crate) responsible_birth: Option<String>,
    pub(crate) issuer: String,
    pub(crate) serial: String,
    pub(crate) fingerprint: String,
    pub(crate) not_before: String,
    pub(crate) not_after: String,
    #[schema(example = "ok")]
    pub(crate) status: String,
    pub(crate) updated_at: String,
}

pub(crate) fn present(row: &CertificateRow, record_name: Option<String>) -> CertificateResponse {
    CertificateResponse {
        id: row.id.to_string(),
        record_type: row.record_type.clone(),
        record_id: row.record_id.to_string(),
        record_name,
        kind: row.kind.clone(),
        holder_name: row.holder_name.clone(),
        holder_document: row.holder_document.clone(),
        responsible_name: row.responsible_name.clone(),
        responsible_document: row.responsible_document.clone(),
        responsible_birth: row.responsible_birth.map(|date| date.to_string()),
        issuer: row.issuer.clone(),
        serial: row.serial.clone(),
        fingerprint: row.fingerprint.clone(),
        not_before: row.not_before.to_rfc3339(),
        not_after: row.not_after.to_rfc3339(),
        status: service::status(row).to_owned(),
        updated_at: row.updated_at.to_rfc3339(),
    }
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct RecordQuery {
    #[param(example = "organizations.organization")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct UploadCertificateRequest {
    #[schema(example = "organizations.organization")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) file_base64: String,
    pub(crate) password: String,
}

fn record_id(raw: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(raw.trim()).map_err(|_| {
        AppError::invalid_fields_code(
            INVALID_REQUEST,
            "invalid record",
            vec![FieldViolation::new("record_id", "must be a valid id")],
        )
    })
}

#[utoipa::path(get, path = "/certificates", tag = TAG, operation_id = "certificates_get",
    security(("session_cookie" = [])),
    description = "The A1 certificate of a record (metadata only: the private key never leaves the vault), or null. Needs `certificates.view` or `certificates.manage` and read access to the record.",
    params(RecordQuery),
    responses(
        (status = 200, description = "Certificate or null", body = Data<Option<CertificateResponse>>),
        (status = 404, description = "Record not found (`certificate_record_not_found`)", body = ErrorEnvelope),
    ))]
async fn get_certificate(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<RecordQuery>,
) -> Result<Json<Data<Option<CertificateResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let row =
        service::of_record(&ctx, query.record_type.trim(), record_id(&query.record_id)?).await?;
    Ok(Json(Data::new(row.as_ref().map(|row| present(row, None)))))
}

#[utoipa::path(post, path = "/certificates", tag = TAG, operation_id = "certificates_upload",
    security(("session_cookie" = [])),
    description = "Stores the A1 certificate (PKCS#12, `.pfx`/`.p12`, base64, up to 64 KB) of a record. Only the password given opens it, and the holder document inside, read with the `certificates.identity` profiles of the installed plugins, must be the document of the record (its identifier field of that scheme). The private key goes to the encrypted vault; the password is not kept. Replaces the record's certificate. Publishes `certificate.added` or `certificate.replaced`. Needs `certificates.manage`.",
    request_body = UploadCertificateRequest,
    responses(
        (status = 201, description = "Certificate stored", body = Data<CertificateResponse>),
        (status = 404, description = "Record not found (`certificate_record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Not a PKCS#12 file (`certificate_invalid_file`), wrong password (`certificate_wrong_password`), certificate of another document (`certificate_holder_mismatch`), record without that document (`certificate_record_without_document`), no plugin able to read the holder (`certificate_identity_unavailable`) or expired (`certificate_expired`)", body = ErrorEnvelope),
    ))]
async fn upload_certificate(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    JsonBody(request): JsonBody<UploadCertificateRequest>,
) -> Result<(StatusCode, Json<Data<CertificateResponse>>), ApiError> {
    let file = STANDARD
        .decode(request.file_base64.trim())
        .ok()
        .filter(|bytes| !bytes.is_empty() && bytes.len() <= MAX_FILE_BYTES)
        .ok_or_else(|| {
            AppError::validation_code(
                crate::pkcs12::INVALID_FILE,
                "envie o arquivo .pfx ou .p12 do certificado (até 64 KB)",
            )
        })?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let row = service::upload(
        &ctx,
        request.record_type.trim(),
        record_id(&request.record_id)?,
        &file,
        &request.password,
        client.0.ip,
    )
    .await?;
    Ok((StatusCode::CREATED, Json(Data::new(present(&row, None)))))
}

#[utoipa::path(delete, path = "/certificates", tag = TAG, operation_id = "certificates_remove",
    security(("session_cookie" = [])),
    description = "Removes the certificate of a record and its private key (`certificate.removed`). Needs `certificates.manage`.",
    params(RecordQuery),
    responses(
        (status = 204, description = "Removed"),
        (status = 404, description = "No certificate (`certificate_not_found`) or record not found (`certificate_record_not_found`)", body = ErrorEnvelope),
    ))]
async fn remove_certificate(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    Query(query): Query<RecordQuery>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::remove(
        &ctx,
        query.record_type.trim(),
        record_id(&query.record_id)?,
        client.0.ip,
    )
    .await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(get, path = "/certificates/all", tag = TAG, operation_id = "certificates_list",
    security(("session_cookie" = [])),
    description = "Every stored certificate, the ones that expire first on top, with `status` ok, expiring (30 days or less) or expired. Needs `certificates.view` or `certificates.manage`.",
    responses(
        (status = 200, description = "Certificates", body = Data<Vec<CertificateResponse>>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_certificates(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<CertificateResponse>>>, ApiError> {
    if tenant.scope.scope_for(&VIEW).is_none() {
        tenant.scope.require(&MANAGE)?;
    }
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let mut items = Vec::new();
    for row in store::list(ctx.pool(), 1000).await? {
        let Ok(record) = service::load_record(&ctx, &row.record_type, row.record_id).await else {
            continue;
        };
        let name = record
            .get("name")
            .and_then(Value::as_str)
            .map(str::to_owned);
        items.push(present(&row, name));
    }
    Ok(Json(Data::new(items)))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct MissingQuery {
    #[param(example = "organizations.organization")]
    pub(crate) record_type: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct RecordWithoutCertificate {
    pub(crate) record_id: String,
    pub(crate) name: String,
    pub(crate) document: Option<String>,
}

#[utoipa::path(get, path = "/certificates/missing", tag = TAG, operation_id = "certificates_missing",
    security(("session_cookie" = [])),
    description = "The records of a kind the caller can read that have no certificate, by name, looking at up to 20,000 records. Needs `certificates.view` or `certificates.manage`.",
    params(MissingQuery),
    responses(
        (status = 200, description = "Records without a certificate", body = Data<Vec<RecordWithoutCertificate>>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_without_certificate(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<MissingQuery>,
) -> Result<Json<Data<Vec<RecordWithoutCertificate>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let items = service::without_certificate(&ctx, query.record_type.trim())
        .await?
        .into_iter()
        .map(|item| RecordWithoutCertificate {
            record_id: item.record_id.to_string(),
            name: item.name,
            document: item.document,
        })
        .collect();
    Ok(Json(Data::new(items)))
}

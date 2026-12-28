use axum::Json;
use axum::extract::rejection::QueryRejection;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use chrono::{DateTime, SecondsFormat, Utc};
use serde::{Deserialize, Serialize};
use utoipa::{IntoParams, ToSchema};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, Page};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody, Pagination, PaginationQuery};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::RecordRef;
use aphel_sdk::platform::domain::access::AccessScope;

use crate::service::{self, INVALID_REQUEST, SendInput, SignerInput};
use crate::store::{self, RequestRow, SignerRow};
use crate::{SEND, TAG, VIEW, can};

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(status))
        .routes(routes!(queue))
        .routes(routes!(list_requests, create_request))
        .routes(routes!(get_request))
        .routes(routes!(cancel_request))
        .routes(routes!(email_signed))
        .routes(routes!(check_send))
}

pub(crate) fn require_viewer(scope: &AccessScope) -> Result<(), AppError> {
    if !can(scope, &VIEW) {
        scope.require(&SEND)?;
    }
    Ok(())
}

fn timestamp(value: DateTime<Utc>) -> String {
    value.to_rfc3339_opts(SecondsFormat::Secs, true)
}

fn parse_uuid(raw: &str, field: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(raw.trim()).map_err(|_| {
        AppError::invalid_fields_code(
            INVALID_REQUEST,
            "invalid identifier",
            vec![FieldViolation::new(field, "must be a valid id")],
        )
    })
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct EsignSigner {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) email: String,
    pub(crate) contact_id: Option<String>,
    #[schema(example = "pending")]
    pub(crate) status: String,
    pub(crate) signed_at: Option<String>,
    pub(crate) refused_at: Option<String>,
}

impl From<SignerRow> for EsignSigner {
    fn from(row: SignerRow) -> Self {
        Self {
            id: row.id.to_string(),
            name: row.name,
            email: row.email,
            contact_id: row.contact_id.map(|id| id.to_string()),
            status: row.status,
            signed_at: row.signed_at.map(timestamp),
            refused_at: row.refused_at.map(timestamp),
        }
    }
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct EsignRequest {
    pub(crate) id: String,
    #[schema(example = "deals.deal")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) related_type: Option<String>,
    pub(crate) related_id: Option<String>,
    pub(crate) file_id: String,
    pub(crate) file_name: String,
    #[schema(example = "clicksign")]
    pub(crate) provider: String,
    pub(crate) ordered: bool,
    #[schema(example = "sent")]
    pub(crate) status: String,
    pub(crate) message: Option<String>,
    pub(crate) signed_file_id: Option<String>,
    pub(crate) created_by: String,
    pub(crate) created_at: String,
    pub(crate) updated_at: String,
    pub(crate) completed_at: Option<String>,
    pub(crate) signers: Vec<EsignSigner>,
}

pub(crate) fn present(row: RequestRow, signers: Vec<SignerRow>) -> EsignRequest {
    EsignRequest {
        id: row.id.to_string(),
        record_type: row.record_type,
        record_id: row.record_id.to_string(),
        related_type: row.related_type,
        related_id: row.related_id.map(|id| id.to_string()),
        file_id: row.file_id.to_string(),
        file_name: row.file_name,
        provider: row.provider,
        ordered: row.ordered,
        status: row.status,
        message: row.message,
        signed_file_id: row.signed_file_id.map(|id| id.to_string()),
        created_by: row.created_by.to_string(),
        created_at: timestamp(row.created_at),
        updated_at: timestamp(row.updated_at),
        completed_at: row.completed_at.map(timestamp),
        signers: signers.into_iter().map(Into::into).collect(),
    }
}

pub(crate) async fn present_many(
    ctx: &Ctx<'_>,
    rows: Vec<RequestRow>,
) -> Result<Vec<EsignRequest>, AppError> {
    let ids: Vec<Uuid> = rows.iter().map(|row| row.id).collect();
    let mut signers = store::signers_of(ctx.pool(), &ids).await?;
    Ok(rows
        .into_iter()
        .map(|row| {
            let (own, rest): (Vec<SignerRow>, Vec<SignerRow>) = signers
                .drain(..)
                .partition(|signer| signer.request_id == row.id);
            signers = rest;
            present(row, own)
        })
        .collect())
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct EsignProvider {
    #[schema(example = "clicksign")]
    pub(crate) key: String,
    #[schema(example = "Clicksign")]
    pub(crate) label: String,
    pub(crate) ordered: bool,
    pub(crate) self_signing: bool,
    pub(crate) max_file_bytes: u64,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct EsignStatus {
    pub(crate) configured: bool,
    pub(crate) providers: Vec<EsignProvider>,
    pub(crate) legal_notice: String,
}

#[derive(Debug, Deserialize, IntoParams)]
#[into_params(parameter_in = Query)]
pub(crate) struct EsignListQuery {
    #[param(example = "deals.deal")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct EsignSignerInput {
    pub(crate) name: String,
    pub(crate) email: String,
    pub(crate) contact_id: Option<String>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct CreateEsignRequest {
    #[schema(example = "deals.deal")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) file_id: String,
    #[serde(default)]
    pub(crate) signers: Vec<EsignSignerInput>,
    pub(crate) message: Option<String>,
    #[schema(example = "clicksign")]
    pub(crate) provider: Option<String>,
    #[serde(default)]
    pub(crate) ordered: bool,
    #[schema(example = "quotes.quote")]
    pub(crate) related_type: Option<String>,
    pub(crate) related_id: Option<String>,
}

fn record_ref(record_type: &str, record_id: &str, field: &str) -> Result<RecordRef, AppError> {
    RecordRef::parse(record_type.trim(), record_id.trim()).map_err(|_| {
        AppError::invalid_fields_code(
            INVALID_REQUEST,
            "invalid record",
            vec![FieldViolation::new(
                field,
                "must be a valid record type and id",
            )],
        )
    })
}

impl CreateEsignRequest {
    pub(crate) fn into_input(self) -> Result<SendInput, AppError> {
        let record = record_ref(&self.record_type, &self.record_id, "record_id")?;
        let file_id = parse_uuid(&self.file_id, "file_id")?;
        let related = match (self.related_type.as_deref(), self.related_id.as_deref()) {
            (Some(kind), Some(id)) if !kind.trim().is_empty() && !id.trim().is_empty() => {
                Some(record_ref(kind, id, "related_id")?)
            }
            _ => None,
        };
        let mut signers = Vec::with_capacity(self.signers.len());
        for (index, signer) in self.signers.into_iter().enumerate() {
            let contact_id = signer
                .contact_id
                .as_deref()
                .map(str::trim)
                .filter(|raw| !raw.is_empty())
                .map(|raw| parse_uuid(raw, &format!("signers.{index}.contact_id")))
                .transpose()?;
            signers.push(SignerInput {
                name: signer.name,
                email: signer.email,
                contact_id,
            });
        }
        Ok(SendInput {
            record,
            related,
            file_id,
            signers,
            message: self.message,
            provider: self.provider,
            self_signing: false,
            ordered: self.ordered,
        })
    }
}

#[utoipa::path(
    get,
    path = "/esign/status",
    tag = TAG,
    operation_id = "esign_status",
    security(("session_cookie" = [])),
    description = "The signature providers installed by plugins (key, name, whether they collect signatures in order and the largest PDF they take) and whether at least one exists. Requires `esign.view` or `esign.send`.",
    responses(
        (status = 200, description = "Module status", body = Data<EsignStatus>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Module disabled (`module_disabled`)", body = ErrorEnvelope),
    )
)]
async fn status(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<EsignStatus>>, ApiError> {
    require_viewer(&tenant.scope)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let providers: Vec<EsignProvider> = crate::provider::providers(&ctx)
        .into_iter()
        .map(|provider| EsignProvider {
            key: provider.key,
            label: provider.label,
            ordered: provider.ordered,
            self_signing: provider.self_signing,
            max_file_bytes: provider.max_file_bytes,
        })
        .collect();
    Ok(Json(Data {
        data: EsignStatus {
            configured: !providers.is_empty(),
            providers,
            legal_notice:
                "Sem validade jurídica própria: a validade da assinatura é a do provedor escolhido."
                    .to_owned(),
        },
    }))
}

#[utoipa::path(
    get,
    path = "/esign/requests",
    tag = TAG,
    operation_id = "esign_requests_list",
    security(("session_cookie" = [])),
    description = "Signature requests of a record, newest first (up to 100). Requires `esign.view` (or `esign.send`) and read access to the record.",
    params(EsignListQuery),
    responses(
        (status = 200, description = "Signature requests", body = Data<Vec<EsignRequest>>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found or not visible (`esign_record_not_found`) or module disabled (`module_disabled`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid record (`esign_invalid_request`)", body = ErrorEnvelope),
    )
)]
async fn list_requests(
    State(state): State<AppState>,
    tenant: AuthContext,
    query: Result<Query<EsignListQuery>, QueryRejection>,
) -> Result<Json<Data<Vec<EsignRequest>>>, ApiError> {
    let Query(query) = query
        .map_err(|rejection| AppError::validation_code(INVALID_REQUEST, rejection.body_text()))?;
    require_viewer(&tenant.scope)?;
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let record = record_ref(&query.record_type, &query.record_id, "record_id")?;
    service::load_target(&ctx, scope, &record).await?;
    let rows =
        store::list_for_record(ctx.pool(), record.record_type.as_str(), record.record_id).await?;
    Ok(Json(Data {
        data: present_many(&ctx, rows).await?,
    }))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct EsignQueueQuery {
    #[param(example = "pending")]
    pub(crate) group: Option<String>,
    pub(crate) search: Option<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct EsignQueueItem {
    pub(crate) record_title: String,
    pub(crate) request: EsignRequest,
}

fn queue_statuses(group: &str) -> Result<&'static [&'static str], AppError> {
    match group {
        "pending" => Ok(&["queued", "sending", "sent", "cancel_pending", "cancelling"]),
        "completed" => Ok(&["completed"]),
        "failed" => Ok(&["failed", "delivery_unknown", "refused", "expired"]),
        _ => Err(AppError::invalid_fields_code(
            INVALID_REQUEST,
            "invalid group",
            vec![FieldViolation::new(
                "group",
                "must be pending, completed or failed",
            )],
        )),
    }
}

#[utoipa::path(
    get,
    path = "/esign/queue",
    tag = TAG,
    operation_id = "esign_queue",
    security(("session_cookie" = [])),
    description = "Signature requests of every record, newest first, by `group`: `pending` (default), `completed` or `failed` (not delivered, refused or expired). `search` matches the file name and the signers' names and e-mails. Requests of records the caller cannot read are left out of the page. Requires `esign.view` (or `esign.send`).",
    params(EsignQueueQuery, PaginationQuery),
    responses(
        (status = 200, description = "Signature requests with the record title", body = Page<EsignQueueItem>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Module disabled (`module_disabled`)", body = ErrorEnvelope),
        (status = 422, description = "Unknown group (`esign_invalid_request`)", body = ErrorEnvelope),
    )
)]
async fn queue(
    State(state): State<AppState>,
    tenant: AuthContext,
    pagination: Pagination,
    Query(query): Query<EsignQueueQuery>,
) -> Result<Json<Page<EsignQueueItem>>, ApiError> {
    require_viewer(&tenant.scope)?;
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let statuses = queue_statuses(query.group.as_deref().unwrap_or("pending"))?;
    let search = query
        .search
        .as_deref()
        .map(str::trim)
        .filter(|search| !search.is_empty());
    let (rows, total) = store::list_by_status(
        ctx.pool(),
        statuses,
        search,
        pagination.offset(),
        pagination.per_page,
    )
    .await?;
    let mut visible = Vec::with_capacity(rows.len());
    let mut titles = Vec::with_capacity(rows.len());
    for row in rows {
        let Ok(record) = service::load_target(&ctx, scope, &service::record_of(&row)?).await else {
            continue;
        };
        titles.push(
            ["name", "title", "number"]
                .iter()
                .find_map(|key| record.get(*key).and_then(serde_json::Value::as_str))
                .unwrap_or_default()
                .to_owned(),
        );
        visible.push(row);
    }
    let items = present_many(&ctx, visible)
        .await?
        .into_iter()
        .zip(titles)
        .map(|(request, record_title)| EsignQueueItem {
            record_title,
            request,
        })
        .collect();
    Ok(Json(Page::new(items, total, pagination)))
}

#[utoipa::path(
    post,
    path = "/esign/requests",
    tag = TAG,
    operation_id = "esign_requests_create",
    security(("session_cookie" = [])),
    description = "Queues a PDF attached to any record for electronic signature and publishes `esign.queued`. The worker reauthorizes the request, sends it to the provider (a plugin contributing to `documents.signature_provider`; `provider` may be left out when only one is installed) and publishes `esign.sent` after confirmation. `ordered` asks the signers to sign one after another, in the order given, when the provider supports it. The initial status is `queued`; `delivery_unknown` means provider confirmation is pending or uncertain and must be checked before submitting another request. `related_type`/`related_id` (optional) tie the request to another readable record (for example the quote a PDF was generated from) and go in the event payload. Requires `esign.send` and read access to the record and the file. No legal validity of its own: the validity is the provider's.",
    request_body = CreateEsignRequest,
    responses(
        (status = 201, description = "Request queued", body = Data<EsignRequest>),
        (status = 403, description = "Missing `esign.send` or no access to the file (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found (`esign_record_not_found`), related record not found (`esign_related_not_found`), file not found or module disabled (`module_disabled`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid request (`esign_invalid_request`), several providers and none chosen (`esign_provider_required`), order not supported by the provider (`esign_order_unsupported`), file not attached to the record (`esign_file_not_attached`), not a PDF (`esign_file_not_pdf`), above the provider limit (`esign_file_too_large`) or refused by the provider (`esign_provider_rejected`)", body = ErrorEnvelope),
        (status = 503, description = "No provider installed or provider not configured (`esign_not_configured`), credentials refused (`esign_provider_unauthorized`) or provider unavailable (`esign_provider_unavailable`)", body = ErrorEnvelope),
    )
)]
async fn create_request(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<CreateEsignRequest>,
) -> Result<(StatusCode, Json<Data<EsignRequest>>), ApiError> {
    let scope = &tenant.scope;
    scope.require(&SEND)?;
    let ctx = Ctx::from_state(&state, scope).await?;
    let (row, signer_rows) = service::send(&ctx, scope, request.into_input()?).await?;
    Ok((
        StatusCode::CREATED,
        Json(Data {
            data: present(row, signer_rows),
        }),
    ))
}

#[utoipa::path(
    get,
    path = "/esign/requests/{request_id}",
    tag = TAG,
    operation_id = "esign_requests_get",
    security(("session_cookie" = [])),
    params(("request_id" = String, Path, description = "Signature request id")),
    responses(
        (status = 200, description = "Signature request", body = Data<EsignRequest>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Request not found (`esign_request_not_found`), record not visible (`esign_record_not_found`) or module disabled (`module_disabled`)", body = ErrorEnvelope),
    )
)]
async fn get_request(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(request_id): Path<String>,
) -> Result<Json<Data<EsignRequest>>, ApiError> {
    require_viewer(&tenant.scope)?;
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let id = Uuid::parse_str(request_id.trim()).map_err(|_| service::request_not_found())?;
    let row = store::find_request(ctx.pool(), id)
        .await?
        .ok_or_else(service::request_not_found)?;
    service::load_target(&ctx, scope, &service::record_of(&row)?).await?;
    let mut items = present_many(&ctx, vec![row]).await?;
    Ok(Json(Data {
        data: items.remove(0),
    }))
}

#[utoipa::path(
    post,
    path = "/esign/requests/{request_id}/cancel",
    tag = TAG,
    operation_id = "esign_requests_cancel",
    security(("session_cookie" = [])),
    description = "Cancels a queued request locally or queues cancellation of a sent request (`cancel_pending`, `esign.cancel_queued`). The worker publishes `esign.cancelled` after the provider confirms it. Requires `esign.send`.",
    params(("request_id" = String, Path, description = "Signature request id")),
    responses(
        (status = 200, description = "Request cancelled locally or cancellation queued", body = Data<EsignRequest>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Request not found (`esign_request_not_found`) or module disabled (`module_disabled`)", body = ErrorEnvelope),
        (status = 409, description = "Request already closed (`esign_request_closed`)", body = ErrorEnvelope),
        (status = 422, description = "Refused by the provider (`esign_provider_rejected`)", body = ErrorEnvelope),
        (status = 503, description = "Provider not configured or unavailable (`esign_not_configured`, `esign_provider_unauthorized`, `esign_provider_unavailable`)", body = ErrorEnvelope),
    )
)]
async fn cancel_request(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(request_id): Path<String>,
) -> Result<Json<Data<EsignRequest>>, ApiError> {
    let scope = &tenant.scope;
    scope.require(&SEND)?;
    let ctx = Ctx::from_state(&state, scope).await?;
    let id = Uuid::parse_str(request_id.trim()).map_err(|_| service::request_not_found())?;
    let row = service::cancel(&ctx, scope, id).await?;
    let mut items = present_many(&ctx, vec![row]).await?;
    Ok(Json(Data {
        data: items.remove(0),
    }))
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct EsignEmailRequest {
    pub(crate) recipients: Vec<String>,
    pub(crate) message: Option<String>,
}

#[utoipa::path(
    post,
    path = "/esign/requests/{request_id}/email",
    tag = TAG,
    operation_id = "esign_requests_email",
    security(("session_cookie" = [])),
    description = "Sends the signed PDF of a request by e-mail, from the company's SMTP, to up to 10 addresses, one message each, and publishes `esign.signed_file_emailed`. Requires `esign.send` and read access to the record and the file.",
    params(("request_id" = String, Path, description = "Signature request id")),
    request_body = EsignEmailRequest,
    responses(
        (status = 200, description = "E-mail sent", body = Data<EsignRequest>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Request not found (`esign_request_not_found`) or record not visible (`esign_record_not_found`)", body = ErrorEnvelope),
        (status = 503, description = "No signed file yet (`esign_signed_document_unavailable`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid addresses or message (`esign_invalid_request`) or e-mail not configured (`mail_not_configured`)", body = ErrorEnvelope),
    )
)]
async fn email_signed(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(request_id): Path<String>,
    JsonBody(request): JsonBody<EsignEmailRequest>,
) -> Result<Json<Data<EsignRequest>>, ApiError> {
    let scope = &tenant.scope;
    scope.require(&SEND)?;
    let ctx = Ctx::from_state(&state, scope).await?;
    let id = Uuid::parse_str(request_id.trim()).map_err(|_| service::request_not_found())?;
    let (row, signers) = service::email_signed(
        &ctx,
        scope,
        state.mailer(),
        id,
        request.recipients,
        request.message,
    )
    .await?;
    Ok(Json(Data {
        data: present(row, signers),
    }))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct EsignCheckQuery {
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) provider: Option<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct EsignCheck {
    pub(crate) signers: Vec<String>,
}

#[utoipa::path(
    get,
    path = "/esign/check",
    tag = TAG,
    operation_id = "esign_check",
    security(("session_cookie" = [])),
    description = "Asks a provider that signs by itself who would sign a document of the record, so what is missing (for example a digital certificate that is absent or expired) is known before sending; for other providers the list is empty. Requires `esign.send` and read access to the record.",
    params(EsignCheckQuery),
    responses(
        (status = 200, description = "Who would sign", body = Data<EsignCheck>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Record not found (`esign_record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The provider cannot sign for this record (`esign_provider_rejected`) or none was chosen (`esign_provider_required`)", body = ErrorEnvelope),
        (status = 503, description = "Provider not configured or unavailable (`esign_not_configured`, `esign_provider_unavailable`)", body = ErrorEnvelope),
    )
)]
async fn check_send(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<EsignCheckQuery>,
) -> Result<Json<Data<EsignCheck>>, ApiError> {
    let scope = &tenant.scope;
    scope.require(&SEND)?;
    let ctx = Ctx::from_state(&state, scope).await?;
    let record = record_ref(&query.record_type, &query.record_id, "record_id")?;
    let signers = service::check(&ctx, scope, &record, query.provider.as_deref()).await?;
    Ok(Json(Data {
        data: EsignCheck { signers },
    }))
}

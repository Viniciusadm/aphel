use std::collections::HashMap;
use std::collections::hash_map::Entry;

use axum::Json;
use axum::extract::multipart::MultipartRejection;
use axum::extract::{DefaultBodyLimit, Multipart, Path, Query, State};
use axum::http::{StatusCode, header};
use axum::response::{IntoResponse, Response};
use utoipa_axum::router::{OpenApiRouter, UtoipaMethodRouterExt};
use utoipa_axum::routes;
use uuid::Uuid;

use crate::dto::{
    DocumentResponse, DownloadResponse, InboxCountResponse, InboxItemResponse, InboxTextResponse,
    MatrixCellResponse, MatrixRowResponse, MetadataRequest, OwnerResponse, OwnerRuleItem,
    OwnerRulesRequest, RecordDocumentsResponse, ReprocessedResponse, ResolveRequest, TestResponse,
    TypeRequest, TypeResponse, UploadResponse,
};
use crate::model::{InboxItem, SOURCE_UPLOAD};
use crate::recognize::Detected;
use crate::service::{self, Incoming, Outcome, Resolution, UPLOAD};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, Page};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{
    AuthContext, ClientInfo, JsonBody, Pagination, PaginationQuery, invalid_multipart,
    read_multipart_bytes, read_multipart_text,
};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::fields::CustomFieldPorts;
use aphel_sdk::platform::application::files::{
    DetectedContent, EMPTY_FILE, FILE_TYPE_NOT_ALLOWED, detect_mime_type, sanitize_file_name,
};
use aphel_sdk::platform::application::shared::RecordRef;
use aphel_sdk::records::{RecordAccess, accessible_record, visible_record_label};

pub(crate) const TAG: &str = "document-library";
const MAX_TEXT_FIELD_BYTES: u64 = 16_384;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_types, create_type))
        .routes(routes!(update_type, delete_type))
        .routes(routes!(test_type).layer(DefaultBodyLimit::disable()))
        .routes(routes!(get_owner_rules, save_owner_rules))
        .routes(routes!(list_inbox))
        .routes(routes!(inbox_count))
        .routes(routes!(resolve_inbox))
        .routes(routes!(discard_inbox))
        .routes(routes!(inbox_file))
        .routes(routes!(inbox_text))
        .routes(routes!(reprocess_inbox))
        .routes(routes!(record_documents))
        .routes(routes!(upload_document).layer(DefaultBodyLimit::disable()))
        .routes(routes!(document_file))
        .routes(routes!(matrix))
        .routes(routes!(downloads))
}

fn parse_id(value: &str, code: &'static str, message: &'static str) -> Result<Uuid, AppError> {
    Uuid::parse_str(value.trim()).map_err(|_| AppError::not_found_code(code, message))
}

async fn owner_title(ctx: &Ctx<'_>, record: &RecordRef) -> Option<String> {
    visible_record_label(
        ctx.pool(),
        ctx.registry(),
        ctx.fields().definitions(),
        ctx.scope,
        record,
    )
    .await
    .ok()
    .flatten()
    .and_then(|label| label.title)
}

async fn inbox_response(ctx: &Ctx<'_>, item: InboxItem) -> InboxItemResponse {
    let title = match (&item.record_type, item.record_id) {
        (Some(record_type), Some(record_id)) => {
            match RecordRef::parse(record_type, &record_id.to_string()) {
                Ok(record) => owner_title(ctx, &record).await,
                Err(_) => None,
            }
        }
        _ => None,
    };
    InboxItemResponse::new(item, title)
}

#[utoipa::path(get, path = "/document-library/types", tag = TAG, operation_id = "document_library_types",
    responses(
        (status = 200, description = "Document types with their recognition rules, extraction patterns, validity and versioning. Needs `document_library.read`", body = Data<Vec<TypeResponse>>),
        (status = 403, description = "Missing `document_library.read` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_types(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<TypeResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let types = service::list_types(&ctx).await?;
    Ok(Json(Data::new(types.into_iter().map(Into::into).collect())))
}

#[utoipa::path(post, path = "/document-library/types", tag = TAG, operation_id = "document_library_create_type",
    request_body = TypeRequest,
    responses(
        (status = 201, description = "Document type created (`document_type.created`). Needs `document_library.manage`", body = Data<TypeResponse>),
        (status = 409, description = "Another type uses this key (`document_type_key_taken`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields, rules or patterns (`document_type_invalid`)", body = ErrorEnvelope),
    ))]
async fn create_type(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<TypeRequest>,
) -> Result<(StatusCode, Json<Data<TypeResponse>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let kind = service::save_type(&ctx, None, request.into()).await?;
    Ok((StatusCode::CREATED, Json(Data::new(kind.into()))))
}

#[utoipa::path(put, path = "/document-library/types/{type_id}", tag = TAG, operation_id = "document_library_update_type",
    params(("type_id" = String, Path)),
    request_body = TypeRequest,
    responses(
        (status = 200, description = "Document type saved (`document_type.updated`). Documents already kept are not reclassified", body = Data<TypeResponse>),
        (status = 404, description = "Type not found (`document_type_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Another type uses this key (`document_type_key_taken`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid fields, rules or patterns (`document_type_invalid`)", body = ErrorEnvelope),
    ))]
async fn update_type(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(type_id): Path<String>,
    JsonBody(request): JsonBody<TypeRequest>,
) -> Result<Json<Data<TypeResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(&type_id, service::TYPE_NOT_FOUND, "document type not found")?;
    let kind = service::save_type(&ctx, Some(id), request.into()).await?;
    Ok(Json(Data::new(kind.into())))
}

#[utoipa::path(delete, path = "/document-library/types/{type_id}", tag = TAG, operation_id = "document_library_delete_type",
    params(("type_id" = String, Path)),
    responses(
        (status = 204, description = "Document type deleted (`document_type.deleted`)"),
        (status = 404, description = "Type not found (`document_type_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Documents of this type exist; deactivate it instead (`document_type_in_use`)", body = ErrorEnvelope),
    ))]
async fn delete_type(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(type_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(&type_id, service::TYPE_NOT_FOUND, "document type not found")?;
    service::delete_type(&ctx, id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(post, path = "/document-library/types/test", tag = TAG, operation_id = "document_library_test_type",
    request_body(content_type = "multipart/form-data", description = "Field `file` (a PDF) and, to try a type before saving it, `type` with the type as JSON"),
    responses(
        (status = 200, description = "What the library would do with the file: the text it read, the type that matched (or whether the given type's rules match), the owner it found, the identifiers in the text, the dates and values it extracted and the file name it would give. Nothing is stored. Needs `document_library.manage`", body = Data<TestResponse>),
        (status = 422, description = "Missing file or invalid type (`validation_error`, `document_type_invalid`)", body = ErrorEnvelope),
    ))]
async fn test_type(
    State(state): State<AppState>,
    tenant: AuthContext,
    multipart: Result<Multipart, MultipartRejection>,
) -> Result<Json<Data<TestResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::require(&ctx, service::MANAGE)?;
    let mut multipart =
        multipart.map_err(|rejection| AppError::Validation(rejection.body_text()))?;
    let (mut file, mut candidate) = (None, None);
    while let Some(field) = multipart.next_field().await.map_err(invalid_multipart)? {
        match field.name() {
            Some("file") if file.is_none() => {
                let name = sanitize_file_name(field.file_name().unwrap_or("file.pdf"));
                file = Some((
                    name,
                    read_multipart_bytes(field, state.max_upload_bytes())
                        .await?
                        .to_vec(),
                ));
            }
            Some("type") if candidate.is_none() => {
                let text = read_multipart_text(field, 262_144).await?;
                let request: TypeRequest = serde_json::from_str(&text)
                    .map_err(|error| AppError::Validation(format!("invalid type: {error}")))?;
                candidate = Some(request.into());
            }
            _ => {
                return Err(
                    AppError::Validation("unexpected or repeated form field".to_owned()).into(),
                );
            }
        }
    }
    let Some((name, content)) = file else {
        return Err(AppError::invalid_fields(
            "missing file",
            vec![FieldViolation::new("file", "choose a PDF")],
        )
        .into());
    };
    let outcome = service::test(&ctx, name, content, candidate).await?;
    let owner = match &outcome.owner {
        Some(owner) => Some(OwnerResponse {
            record_type: owner.record.record_type.as_str().to_owned(),
            record_id: owner.record.record_id.to_string(),
            title: owner_title(&ctx, &owner.record).await,
        }),
        None => None,
    };
    Ok(Json(Data::new(TestResponse {
        text_excerpt: outcome.text_excerpt,
        document_type_id: outcome
            .kind
            .as_ref()
            .filter(|kind| !kind.id.is_nil())
            .map(|kind| kind.id.to_string()),
        document_type_name: outcome.kind.as_ref().map(|kind| kind.name.clone()),
        matched_by: outcome.matched_by.map(str::to_owned),
        rules_match: outcome.rules_match,
        owner,
        identifiers: outcome.identifiers,
        detected: serde_json::to_value(outcome.detected).unwrap_or_default(),
        file_name: outcome.file_name,
    })))
}

#[utoipa::path(get, path = "/document-library/owner-rules", tag = TAG, operation_id = "document_library_owner_rules",
    responses(
        (status = 200, description = "How the owner of a file received from a watched folder is found from its path: a pattern with a `value` group, and the field of a kind of record that holds that value (for example an ERP code). Tried in order, before the identifiers in the text. Needs `document_library.manage`", body = Data<Vec<OwnerRuleItem>>),
    ))]
async fn get_owner_rules(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<OwnerRuleItem>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let rules = service::owner_rules(&ctx).await?;
    Ok(Json(Data::new(rules.into_iter().map(Into::into).collect())))
}

#[utoipa::path(put, path = "/document-library/owner-rules", tag = TAG, operation_id = "document_library_save_owner_rules",
    request_body = OwnerRulesRequest,
    responses(
        (status = 200, description = "Folder owner rules replaced", body = Data<Vec<OwnerRuleItem>>),
        (status = 422, description = "Invalid pattern, kind of record or field (`document_owner_rules_invalid`)", body = ErrorEnvelope),
    ))]
async fn save_owner_rules(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<OwnerRulesRequest>,
) -> Result<Json<Data<Vec<OwnerRuleItem>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let rules = service::save_owner_rules(
        &ctx,
        request
            .rules
            .into_iter()
            .map(|rule| (rule.pattern, rule.record_type, rule.field))
            .collect(),
    )
    .await?;
    Ok(Json(Data::new(rules.into_iter().map(Into::into).collect())))
}

#[utoipa::path(get, path = "/document-library/inbox", tag = TAG, operation_id = "document_library_inbox",
    responses(
        (status = 200, description = "Files waiting for a person: not recognized, owner not found, information missing or older than the one kept. Newest first, up to 500. Needs `document_library.manage`", body = Data<Vec<InboxItemResponse>>),
    ))]
async fn list_inbox(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<InboxItemResponse>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let mut items = Vec::new();
    for item in service::inbox(&ctx).await? {
        items.push(inbox_response(&ctx, item).await);
    }
    Ok(Json(Data::new(items)))
}

#[utoipa::path(get, path = "/document-library/inbox/count", tag = TAG, operation_id = "document_library_inbox_count",
    responses((status = 200, description = "How many files are waiting for a person", body = Data<InboxCountResponse>)))]
async fn inbox_count(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<InboxCountResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(InboxCountResponse {
        open: service::inbox_count(&ctx).await?,
    })))
}

#[utoipa::path(post, path = "/document-library/inbox/{item_id}/resolve", tag = TAG, operation_id = "document_library_resolve",
    params(("item_id" = String, Path)),
    request_body = ResolveRequest,
    responses(
        (status = 200, description = "The file is kept with the chosen type, owner and values (`document.created`); values left out are read from the file again", body = Data<DocumentResponse>),
        (status = 404, description = "Pending file or type not found (`document_inbox_item_not_found`, `document_type_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Already handled (`document_inbox_item_closed`)", body = ErrorEnvelope),
        (status = 422, description = "The type is not kept for this kind of record, or information is missing (`document_owner_not_allowed`, `document_invalid`)", body = ErrorEnvelope),
    ))]
async fn resolve_inbox(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(item_id): Path<String>,
    JsonBody(request): JsonBody<ResolveRequest>,
) -> Result<Json<Data<DocumentResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(
        &item_id,
        service::INBOX_NOT_FOUND,
        "this pending document no longer exists",
    )?;
    let type_id = parse_id(
        &request.document_type_id,
        service::TYPE_NOT_FOUND,
        "document type not found",
    )?;
    let document = service::resolve(
        &ctx,
        id,
        Resolution {
            type_id,
            record_type: request.record_type,
            record_id: request.record_id,
            metadata: request.metadata.into(),
        },
    )
    .await?;
    Ok(Json(Data::new(document.into())))
}

#[utoipa::path(post, path = "/document-library/inbox/{item_id}/discard", tag = TAG, operation_id = "document_library_discard",
    params(("item_id" = String, Path)),
    responses(
        (status = 204, description = "The file is left out of the library"),
        (status = 404, description = "Pending file not found (`document_inbox_item_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Already handled (`document_inbox_item_closed`)", body = ErrorEnvelope),
    ))]
async fn discard_inbox(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(item_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(
        &item_id,
        service::INBOX_NOT_FOUND,
        "this pending document no longer exists",
    )?;
    service::discard(&ctx, id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(get, path = "/document-library/inbox/{item_id}/file", tag = TAG, operation_id = "document_library_inbox_file",
    params(("item_id" = String, Path)),
    responses(
        (status = 200, description = "The pending file's content, shown inline", content_type = "application/octet-stream"),
        (status = 404, description = "Pending file not found (`document_inbox_item_not_found`)", body = ErrorEnvelope),
    ))]
async fn inbox_file(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(item_id): Path<String>,
) -> Result<Response, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(
        &item_id,
        service::INBOX_NOT_FOUND,
        "this pending document no longer exists",
    )?;
    Ok(file_response(service::inbox_download(&ctx, id).await?))
}

#[utoipa::path(get, path = "/document-library/records/{record_type}/{record_id}", tag = TAG, operation_id = "document_library_record",
    params(("record_type" = String, Path), ("record_id" = String, Path)),
    responses(
        (status = 200, description = "The document types kept for this kind of record and the record's documents, current and replaced, newest first. Needs `document_library.read` and read access to the record", body = Data<RecordDocumentsResponse>),
        (status = 404, description = "Record not found or not readable (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn record_documents(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((record_type, record_id)): Path<(String, String)>,
) -> Result<Json<Data<RecordDocumentsResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let (_, types, documents) = service::record_documents(&ctx, &record_type, &record_id).await?;
    Ok(Json(Data::new(RecordDocumentsResponse {
        types: types.into_iter().map(Into::into).collect(),
        documents: documents.into_iter().map(Into::into).collect(),
    })))
}

#[utoipa::path(post, path = "/document-library/documents", tag = TAG, operation_id = "document_library_upload",
    request_body(content_type = "multipart/form-data", description = "Field `file`; optional `record_type` and `record_id` (the owner), `document_type_id` and `metadata` (JSON with `issued_on`, `expires_on`, `period`, `year`, `identifier`). What is left out is recognized from the file"),
    responses(
        (status = 200, description = "`stored` (`document.created`), `already_stored` (same content already kept) or `pending` (waiting in the inbox, with the reason). Needs `document_library.upload` and, with an owner, edit access to it", body = Data<UploadResponse>),
        (status = 413, description = "The file is larger than the upload limit (`file_too_large`)", body = ErrorEnvelope),
        (status = 422, description = "Missing file, unsupported file type, a type not kept for the record or missing information (`validation_error`, `file_type_not_allowed`, `empty_file`, `document_owner_not_allowed`, `document_invalid`)", body = ErrorEnvelope),
    ))]
async fn upload_document(
    State(state): State<AppState>,
    tenant: AuthContext,
    multipart: Result<Multipart, MultipartRejection>,
) -> Result<Json<Data<UploadResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    service::require(&ctx, UPLOAD)?;
    let mut multipart =
        multipart.map_err(|rejection| AppError::Validation(rejection.body_text()))?;
    let (mut file, mut record_type, mut record_id, mut type_id, mut metadata) =
        (None, None, None, None, None);
    while let Some(field) = multipart.next_field().await.map_err(invalid_multipart)? {
        match field.name() {
            Some("file") if file.is_none() => {
                let name = sanitize_file_name(field.file_name().unwrap_or("file"));
                file = Some((
                    name,
                    read_multipart_bytes(field, state.max_upload_bytes())
                        .await?
                        .to_vec(),
                ));
            }
            Some("record_type") if record_type.is_none() => {
                record_type = Some(read_multipart_text(field, MAX_TEXT_FIELD_BYTES).await?)
            }
            Some("record_id") if record_id.is_none() => {
                record_id = Some(read_multipart_text(field, MAX_TEXT_FIELD_BYTES).await?)
            }
            Some("document_type_id") if type_id.is_none() => {
                type_id = Some(read_multipart_text(field, MAX_TEXT_FIELD_BYTES).await?)
            }
            Some("metadata") if metadata.is_none() => {
                let text = read_multipart_text(field, MAX_TEXT_FIELD_BYTES).await?;
                let parsed: MetadataRequest = serde_json::from_str(&text)
                    .map_err(|error| AppError::Validation(format!("invalid metadata: {error}")))?;
                metadata = Some(parsed);
            }
            _ => {
                return Err(
                    AppError::Validation("unexpected or repeated form field".to_owned()).into(),
                );
            }
        }
    }
    let Some((name, content)) = file else {
        return Err(AppError::invalid_fields(
            "missing file",
            vec![FieldViolation::new("file", "choose a file")],
        )
        .into());
    };
    if content.is_empty() {
        return Err(AppError::validation_code(EMPTY_FILE, "the file is empty").into());
    }
    let mime_type = match detect_mime_type(&content, &name) {
        DetectedContent::Allowed(mime) => mime,
        _ => {
            return Err(AppError::validation_code(
                FILE_TYPE_NOT_ALLOWED,
                "this file type is not allowed",
            )
            .into());
        }
    };
    let owner = match (
        record_type.filter(|value| !value.is_empty()),
        record_id.filter(|value| !value.is_empty()),
    ) {
        (Some(record_type), Some(record_id)) => {
            Some(accessible_record(&ctx, &record_type, &record_id, RecordAccess::Update).await?)
        }
        (None, None) => None,
        _ => {
            return Err(AppError::invalid_fields(
                "incomplete owner",
                vec![FieldViolation::new(
                    "record_id",
                    "send record_type and record_id together",
                )],
            )
            .into());
        }
    };
    let type_id = match type_id.filter(|value| !value.is_empty()) {
        Some(value) => Some(parse_id(
            &value,
            service::TYPE_NOT_FOUND,
            "document type not found",
        )?),
        None => None,
    };
    let stored = aphel_sdk::files::put_bytes(
        &ctx.storage()?,
        ctx.scope.user_id(),
        &name,
        &mime_type,
        content.clone(),
        ctx.now(),
    )
    .await?;
    let mut tx = ctx.begin().await?;
    aphel_sdk::files::register(ctx.pool(), &mut tx, &stored).await?;
    tx.commit().await.map_err(AppError::from)?;
    let incoming = Incoming {
        replaces: false,
        file_id: stored.id,
        file_name: name,
        checksum: stored.checksum.clone(),
        size: stored.size,
        source: SOURCE_UPLOAD,
        source_detail: None,
        path: None,
        owner,
        type_id,
        metadata: metadata.map(Detected::from).unwrap_or_default(),
        unregistered: None,
    };
    let response = match service::ingest(&ctx, incoming, content).await? {
        Outcome::Stored(document) => UploadResponse {
            outcome: "stored".to_owned(),
            document: Some(document.into()),
            pending: None,
        },
        Outcome::AlreadyStored(document) => UploadResponse {
            outcome: "already_stored".to_owned(),
            document: Some(document.into()),
            pending: None,
        },
        Outcome::Pending(item) => UploadResponse {
            outcome: "pending".to_owned(),
            document: None,
            pending: Some(inbox_response(&ctx, item).await),
        },
    };
    Ok(Json(Data::new(response)))
}

#[utoipa::path(get, path = "/document-library/documents/{document_id}/file", tag = TAG, operation_id = "document_library_file",
    params(("document_id" = String, Path)),
    responses(
        (status = 200, description = "The document's content, shown inline under its library name. Each download is recorded (`document.downloaded`) with who asked", content_type = "application/octet-stream"),
        (status = 404, description = "Document not found or its record not readable (`document_not_found`, `record_not_found`)", body = ErrorEnvelope),
    ))]
async fn document_file(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    Path(document_id): Path<String>,
) -> Result<Response, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(
        &document_id,
        service::DOCUMENT_NOT_FOUND,
        "document not found",
    )?;
    Ok(file_response(
        service::download(&ctx, id, client.0.ip).await?,
    ))
}

fn file_response(file: service::FileContent) -> Response {
    let name: String = file
        .name
        .chars()
        .map(|character| {
            if character.is_ascii_graphic() || character == ' ' {
                character
            } else {
                '_'
            }
        })
        .filter(|character| *character != '"' && *character != '\\')
        .collect();
    (
        [
            (header::CONTENT_TYPE, file.mime_type),
            (
                header::CONTENT_DISPOSITION,
                format!("inline; filename=\"{name}\""),
            ),
            (header::CACHE_CONTROL, "private, no-store".to_owned()),
            (header::X_CONTENT_TYPE_OPTIONS, "nosniff".to_owned()),
        ],
        file.content,
    )
        .into_response()
}

#[derive(serde::Deserialize, utoipa::IntoParams)]
#[into_params(parameter_in = Query)]
struct MatrixQuery {
    record_type: String,
    search: Option<String>,
    #[param(inline)]
    situation: Option<service::SituationFilter>,
}

#[utoipa::path(get, path = "/document-library/matrix", tag = TAG, operation_id = "document_library_matrix",
    params(MatrixQuery, PaginationQuery),
    responses(
        (status = 200, description = "Records of a kind with the situation of each expected document type: `missing`, `expired`, `due_5`, `due_15`, `expiring` (inside the warning window of the type) or `valid`. Only records the caller can read are listed. `situation` (`missing`, `expired` or `expiring`) keeps the records with at least one expected type in it, looking at up to 20,000 records", body = Page<MatrixRowResponse>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn matrix(
    State(state): State<AppState>,
    tenant: AuthContext,
    pagination: Pagination,
    Query(query): Query<MatrixQuery>,
) -> Result<Json<Page<MatrixRowResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let (rows, total) = service::matrix(
        &ctx,
        &query.record_type,
        query.search.filter(|search| !search.trim().is_empty()),
        query.situation,
        u32::try_from(pagination.offset()).unwrap_or(u32::MAX),
        pagination.per_page,
    )
    .await?;
    let items = rows
        .into_iter()
        .map(|row| MatrixRowResponse {
            record_id: row.record_id.to_string(),
            title: row.title,
            cells: row
                .cells
                .into_iter()
                .map(
                    |(kind, situation, document, expires_on)| MatrixCellResponse {
                        document_type_id: kind.to_string(),
                        situation: situation.to_owned(),
                        document_id: document.map(|id| id.to_string()),
                        expires_on,
                    },
                )
                .collect(),
        })
        .collect();
    Ok(Json(Page::new(items, total, pagination)))
}

#[derive(serde::Deserialize, utoipa::IntoParams)]
#[into_params(parameter_in = Query)]
struct DownloadsQuery {
    record_id: Option<String>,
    user_id: Option<String>,
    customers_only: Option<bool>,
    #[param(value_type = Option<String>, format = Date)]
    from: Option<chrono::NaiveDate>,
    #[param(value_type = Option<String>, format = Date)]
    to: Option<chrono::NaiveDate>,
}

#[utoipa::path(get, path = "/document-library/downloads", tag = TAG, operation_id = "document_library_downloads",
    params(DownloadsQuery, PaginationQuery),
    responses(
        (status = 200, description = "Downloads of documents, newest first: the file, the owner, who downloaded it (a user or a person of the customer area) and from which IP. Filtered by owner record, user, customer area and day (`from`, `to`, in the company's time zone). Needs `document_library.manage`", body = Page<DownloadResponse>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn downloads(
    State(state): State<AppState>,
    tenant: AuthContext,
    pagination: Pagination,
    Query(query): Query<DownloadsQuery>,
) -> Result<Json<Page<DownloadResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let (items, total) = service::downloads(
        &ctx,
        service::DownloadSearch {
            record_id: query.record_id,
            user_id: query.user_id,
            customers_only: query.customers_only.unwrap_or(false),
            from: query.from,
            to: query.to,
        },
        pagination.offset(),
        pagination.per_page,
    )
    .await?;
    let mut titles: HashMap<Uuid, Option<String>> = HashMap::new();
    let mut rows = Vec::with_capacity(items.len());
    for item in items {
        if let Entry::Vacant(entry) = titles.entry(item.record_id) {
            let title = match RecordRef::parse(&item.record_type, &item.record_id.to_string()) {
                Ok(record) => owner_title(&ctx, &record).await,
                Err(_) => None,
            };
            entry.insert(title);
        }
        rows.push(DownloadResponse {
            id: item.id.to_string(),
            document_id: item.document_id.to_string(),
            record_title: titles.get(&item.record_id).cloned().flatten(),
            record_type: item.record_type,
            record_id: item.record_id.to_string(),
            file_name: item.file_name,
            user_id: item.user_id,
            customer_name: item.customer_name,
            ip: item.ip,
            downloaded_at: item.downloaded_at.to_rfc3339(),
        });
    }
    Ok(Json(Page::new(rows, total, pagination)))
}

#[utoipa::path(get, path = "/document-library/inbox/{item_id}/text", tag = TAG, operation_id = "document_library_inbox_text",
    params(("item_id" = String, Path)),
    responses(
        (status = 200, description = "The beginning of the text read from the pending file, as the rules see it; null when there is none (an image, for example). Needs `document_library.manage`", body = Data<InboxTextResponse>),
        (status = 404, description = "Pending file not found (`document_inbox_item_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Already handled (`document_inbox_item_closed`)", body = ErrorEnvelope),
    ))]
async fn inbox_text(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(item_id): Path<String>,
) -> Result<Json<Data<InboxTextResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = parse_id(
        &item_id,
        service::INBOX_NOT_FOUND,
        "this pending document no longer exists",
    )?;
    Ok(Json(Data::new(InboxTextResponse {
        text: service::inbox_text(&ctx, id).await?,
    })))
}

#[utoipa::path(post, path = "/document-library/inbox/reprocess", tag = TAG, operation_id = "document_library_reprocess",
    responses(
        (status = 200, description = "Every pending file is read again with the current types and rules: the ones that can now be placed are kept, the others stay pending with the new suggestion. Needs `document_library.manage`", body = Data<ReprocessedResponse>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn reprocess_inbox(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<ReprocessedResponse>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let done = service::reprocess(&ctx).await?;
    Ok(Json(Data::new(ReprocessedResponse {
        stored: done.stored,
        pending: done.pending,
    })))
}

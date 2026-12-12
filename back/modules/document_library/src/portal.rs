use std::collections::BTreeMap;

use async_trait::async_trait;
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{DocumentType, STATUS_EXPIRED, STATUS_VALID};
use crate::{service, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::customer_portal::{
    ADMIN_ROLE, PortalCall, PortalReply, PortalSection, PortalSectionInfo,
};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{ArchivedFilter, Filter, RecordQuery};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};

pub(crate) const ISLANDS: &[&str] = &["documents"];
const NOT_FOUND: &str = "library_document_not_found";
const INVALID_REQUEST: &str = "library_portal_invalid_request";
const REQUESTS_UNAVAILABLE: &str = "library_portal_requests_unavailable";

pub(crate) struct DocumentsSection;

fn company(call: &PortalCall) -> Result<RecordRef, AppError> {
    Ok(RecordRef::new(
        RecordType::parse(aphel_sdk::organizations::RECORD_TYPE)?,
        call.company_id,
    ))
}

fn visible_to(kind: &DocumentType, role: &str) -> bool {
    role == ADMIN_ROLE
        || kind.portal_roles.is_empty()
        || kind.portal_roles.iter().any(|allowed| allowed == role)
}

async fn list(ctx: &Ctx<'_>, call: &PortalCall) -> Result<Value, AppError> {
    let owner = company(call)?;
    let types: Vec<_> = store::types(ctx.pool())
        .await?
        .into_iter()
        .filter(|kind| {
            kind.is_active && service::allowed(kind, &owner) && visible_to(kind, &call.role)
        })
        .collect();
    let documents =
        store::owner_documents(ctx.pool(), owner.record_type.as_str(), owner.record_id).await?;
    let mut groups: Vec<(String, Vec<Value>)> = Vec::new();
    for kind in &types {
        let items: Vec<Value> = documents
            .iter()
            .filter(|document| {
                document.document_type_id == kind.id
                    && matches!(document.status.as_str(), STATUS_VALID | STATUS_EXPIRED)
            })
            .map(|document| {
                json!({
                    "id": document.id,
                    "name": document.name,
                    "status": document.status,
                    "period": document.period,
                    "issued_on": document.issued_on,
                    "expires_on": document.expires_on,
                })
            })
            .collect();
        let entry = json!({
            "key": kind.key,
            "name": kind.name,
            "documents": items,
            "requestable": true,
        });
        match groups.iter_mut().find(|(name, _)| *name == kind.group_name) {
            Some((_, entries)) => entries.push(entry),
            None => groups.push((kind.group_name.clone(), vec![entry])),
        }
    }
    Ok(json!({
        "groups": groups
            .into_iter()
            .map(|(name, types)| json!({ "name": name, "types": types }))
            .collect::<Vec<_>>(),
        "can_request": tickets_available(ctx),
    }))
}

fn tickets_available(ctx: &Ctx<'_>) -> bool {
    ctx.app().is_enabled(aphel_sdk::tickets::KEY)
}

async fn download(ctx: &Ctx<'_>, call: &PortalCall, id: &str) -> Result<PortalReply, AppError> {
    let not_found = || AppError::not_found_code(NOT_FOUND, "documento não encontrado");
    let id = Uuid::parse_str(id).map_err(|_| not_found())?;
    let document = store::find_document(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let owner = company(call)?;
    if document.record_type != owner.record_type.as_str()
        || document.record_id != owner.record_id
        || !matches!(document.status.as_str(), STATUS_VALID | STATUS_EXPIRED)
    {
        return Err(not_found());
    }
    let visible = store::find_type(ctx.pool(), document.document_type_id)
        .await?
        .is_some_and(|kind| visible_to(&kind, &call.role));
    if !visible {
        return Err(not_found());
    }
    let content = service::file_content(ctx, document.file_id, document.name.clone()).await?;
    let person = ctx
        .load_record(aphel_sdk::people::RECORD_TYPE, call.person_id)
        .await
        .ok()
        .flatten()
        .and_then(|person| person.get("name")?.as_str().map(str::to_owned))
        .unwrap_or_else(|| call.customer_id.clone());
    let mut tx = ctx.begin().await?;
    service::record_download(
        ctx,
        &mut tx,
        &document,
        Some(person.chars().take(255).collect()),
        call.ip.clone(),
    )
    .await?;
    service::announce_from(
        ctx,
        &mut tx,
        service::document_ref(document.id),
        "document.downloaded",
        json!({
            "document_id": document.id.to_string(),
            "record_type": document.record_type,
            "record_id": document.record_id.to_string(),
            "customer_id": call.customer_id,
            "person_id": call.person_id,
            "channel": "customer_portal",
        }),
        Vec::new(),
        call.ip.clone(),
    )
    .await?;
    tx.commit().await?;
    Ok(PortalReply::File {
        content_type: content.mime_type,
        file_name: content.name,
        bytes: content.content,
    })
}

#[derive(Deserialize)]
struct RequestInput {
    type_key: String,
    #[serde(default)]
    note: Option<String>,
}

async fn open_request(
    ctx: &Ctx<'_>,
    call: &PortalCall,
    subject: &str,
) -> Result<Option<Value>, AppError> {
    let filter: Filter = serde_json::from_value(json!({ "op": "and", "conditions": [
        { "field": "organization_id", "operator": "eq", "value": call.company_id.to_string() },
        { "field": "subject", "operator": "eq", "value": subject },
        { "field": "resolved_at", "operator": "is_empty" },
        { "field": "closed_at", "operator": "is_empty" },
    ] }))
    .map_err(|error| AppError::Validation(error.to_string()))?;
    let listing = ctx
        .list_records(
            aphel_sdk::tickets::TICKET,
            RecordQuery {
                filter: Some(filter),
                sort: Vec::new(),
                search: None,
                archived: ArchivedFilter::Exclude,
                window: ListWindow {
                    offset: 0,
                    limit: 1,
                },
            },
        )
        .await?;
    Ok(listing.items.into_iter().next())
}

fn assignee(record: &Value, field: Option<&str>) -> Option<Value> {
    let set = |value: &&Value| value.as_str().is_some_and(|value| !value.is_empty());
    field
        .and_then(|field| {
            record
                .get(field)
                .filter(set)
                .or_else(|| record.get("custom")?.get(field).filter(set))
        })
        .or_else(|| record.get("owner_id").filter(set))
        .cloned()
}

async fn service_id(ctx: &Ctx<'_>, name: Option<&str>) -> Result<Option<Uuid>, AppError> {
    let Some((name, catalog)) = name.zip(aphel_sdk::service_catalog::catalog(ctx)) else {
        return Ok(None);
    };
    let wanted = name.trim().to_lowercase();
    Ok(catalog
        .active(ctx.pool())
        .await?
        .into_iter()
        .find(|service| !service.archived && service.name.trim().to_lowercase() == wanted)
        .map(|service| service.id))
}

async fn request(ctx: &Ctx<'_>, call: &PortalCall) -> Result<Value, AppError> {
    if !tickets_available(ctx) {
        return Err(AppError::unavailable_code(
            REQUESTS_UNAVAILABLE,
            "pedidos de documento não estão disponíveis",
        ));
    }
    let input: RequestInput = serde_json::from_value(call.body.clone()).map_err(|_| {
        AppError::invalid_fields_code(
            INVALID_REQUEST,
            "invalid request",
            vec![FieldViolation::new("type_key", "choose the document")],
        )
    })?;
    let owner = company(call)?;
    let kind = store::types(ctx.pool())
        .await?
        .into_iter()
        .find(|kind| {
            kind.key == input.type_key
                && kind.is_active
                && service::allowed(kind, &owner)
                && visible_to(kind, &call.role)
        })
        .ok_or_else(|| {
            AppError::invalid_fields_code(
                INVALID_REQUEST,
                "invalid request",
                vec![FieldViolation::new("type_key", "choose the document")],
            )
        })?;
    let note: Option<String> = input
        .note
        .map(|note| note.trim().chars().take(2_000).collect::<String>())
        .filter(|note| !note.is_empty());
    let prefix = if ctx.organization_locale().await?.starts_with("pt") {
        "Pedido de documento"
    } else {
        "Document request"
    };
    let subject: String = format!("{prefix}: {}", kind.name)
        .chars()
        .take(200)
        .collect();
    if let Some(open) = open_request(ctx, call, &subject).await? {
        return Ok(json!({ "number": open.get("number"), "subject": subject }));
    }
    let assignee = ctx
        .load_record(owner.record_type.as_str(), owner.record_id)
        .await?
        .and_then(|record| assignee(&record, kind.request_assignee_field.as_deref()));
    let mut values = json!({
        "subject": subject,
        "description": note,
        "channel": "web",
        "organization_id": call.company_id.to_string(),
        "requester_id": call.person_id.to_string(),
    });
    if let Some(assignee) = assignee {
        values["owner_id"] = assignee;
    }
    if let Some(service) = service_id(ctx, kind.request_service.as_deref()).await? {
        values["service_id"] = json!(service.to_string());
    }
    let created = ctx
        .create_record(aphel_sdk::tickets::TICKET, values)
        .await?;
    Ok(json!({ "number": created.get("number"), "subject": subject }))
}

#[async_trait]
impl PortalSection for DocumentsSection {
    fn info(&self) -> PortalSectionInfo {
        PortalSectionInfo {
            key: "documents".to_owned(),
            label: BTreeMap::from([
                ("pt-BR".to_owned(), "Documentos".to_owned()),
                ("en".to_owned(), "Documents".to_owned()),
            ]),
            roles: Vec::new(),
            island: format!("{}:documents", crate::KEY),
            order: 10,
            icon: Some("file".to_owned()),
        }
    }

    async fn handle(&self, ctx: &Ctx<'_>, call: PortalCall) -> Result<PortalReply, AppError> {
        let path = call.path.clone();
        match (call.method.as_str(), path.as_str()) {
            ("GET", "") => list(ctx, &call).await.map(PortalReply::Json),
            ("POST", "request") => request(ctx, &call).await.map(PortalReply::Json),
            ("GET", rest) if rest.starts_with("download/") => {
                download(ctx, &call, rest.trim_start_matches("download/")).await
            }
            _ => Err(AppError::not_found_code(
                "customer_portal_section_not_found",
                "route not found",
            )),
        }
    }
}

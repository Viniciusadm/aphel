use std::collections::BTreeMap;

use async_trait::async_trait;
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{STATUS_EXPIRED, STATUS_VALID};
use crate::{service, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::customer_portal::{PortalCall, PortalReply, PortalSection, PortalSectionInfo};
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

async fn list(ctx: &Ctx<'_>, call: &PortalCall) -> Result<Value, AppError> {
    let owner = company(call)?;
    let types: Vec<_> = store::types(ctx.pool())
        .await?
        .into_iter()
        .filter(|kind| kind.is_active && service::allowed(kind, &owner))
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
    let content = service::file_content(ctx, document.file_id, document.name.clone()).await?;
    let mut tx = ctx.begin().await?;
    service::announce(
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
        .find(|kind| kind.key == input.type_key && kind.is_active && service::allowed(kind, &owner))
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
    let subject: String = format!("Pedido de documento: {}", kind.name)
        .chars()
        .take(200)
        .collect();
    let created = ctx
        .create_record(
            aphel_sdk::tickets::TICKET,
            json!({
                "subject": subject,
                "description": note,
                "channel": "web",
                "organization_id": call.company_id.to_string(),
                "requester_id": call.person_id.to_string(),
            }),
        )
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

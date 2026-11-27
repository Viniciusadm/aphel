use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use chrono::NaiveDate;
use serde::Deserialize;
use serde_json::{Value, json};

use crate::model::SOURCE_PLUGIN;
use crate::recognize::Detected;
use crate::service::{self, Incoming, Outcome, UPLOAD};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::{OperationFuture, operation_input, operation_output};
use aphel_sdk::records::{RecordAccess, accessible_record};

const MAX_BYTES: usize = 20 * 1024 * 1024;
const INVALID: &str = "document_delivery_invalid";

#[derive(Deserialize)]
struct DeliverInput {
    record_type: String,
    record_id: String,
    document_type: String,
    file_name: String,
    content_base64: String,
    #[serde(default)]
    issued_on: Option<NaiveDate>,
    #[serde(default)]
    expires_on: Option<NaiveDate>,
    #[serde(default)]
    identifier: Option<String>,
    #[serde(default)]
    source_detail: Option<String>,
}

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID,
        "invalid delivery",
        vec![FieldViolation::new(field, message)],
    )
}

pub(crate) fn deliver<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: DeliverInput = operation_input(input)?;
        service::require(ctx, UPLOAD)?;
        let content = STANDARD
            .decode(input.content_base64.trim())
            .ok()
            .filter(|bytes| !bytes.is_empty() && bytes.len() <= MAX_BYTES)
            .ok_or_else(|| invalid("content_base64", "send the file in base64, up to 20 MB"))?;
        let name: String = input
            .file_name
            .trim()
            .chars()
            .filter(|c| !c.is_control() && !matches!(c, '/' | '\\'))
            .take(200)
            .collect();
        if name.is_empty() {
            return Err(invalid("file_name", "required"));
        }
        let kind = store::types(ctx.pool())
            .await?
            .into_iter()
            .find(|kind| kind.key == input.document_type.trim())
            .ok_or_else(|| invalid("document_type", "no document type has this key"))?;
        let owner = accessible_record(
            ctx,
            input.record_type.trim(),
            input.record_id.trim(),
            RecordAccess::Read,
        )
        .await?;
        let mime_type = if content.starts_with(b"%PDF-") {
            "application/pdf"
        } else if content.starts_with(b"<?xml") || content.starts_with(b"<") {
            "application/xml"
        } else {
            "application/octet-stream"
        };
        let stored = aphel_sdk::files::put_bytes(
            &ctx.storage()?,
            ctx.scope.user_id(),
            &name,
            mime_type,
            content.clone(),
            ctx.now(),
        )
        .await?;
        let mut tx = ctx.begin().await?;
        aphel_sdk::files::register(ctx.pool(), &mut tx, &stored).await?;
        tx.commit().await.map_err(AppError::from)?;
        let incoming = Incoming {
            file_id: stored.id,
            file_name: name,
            checksum: stored.checksum.clone(),
            size: stored.size,
            source: SOURCE_PLUGIN,
            source_detail: input
                .source_detail
                .map(|detail| detail.chars().take(200).collect()),
            path: None,
            owner: Some(owner),
            type_id: Some(kind.id),
            metadata: Detected {
                issued_on: input.issued_on,
                expires_on: input.expires_on,
                identifier: input
                    .identifier
                    .map(|value| value.chars().take(100).collect()),
                ..Detected::default()
            },
        };
        let output = match service::ingest(ctx, incoming, content).await? {
            Outcome::Stored(document) => json!({ "outcome": "stored", "document_id": document.id }),
            Outcome::AlreadyStored(document) => {
                json!({ "outcome": "already_stored", "document_id": document.id })
            }
            Outcome::Pending(item) => {
                json!({ "outcome": "pending", "pending_id": item.id, "reason": item.reason })
            }
        };
        operation_output(output)
    })
}

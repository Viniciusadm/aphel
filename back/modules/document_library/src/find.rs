use std::collections::BTreeMap;

use chrono::Datelike;
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{STATUS_REPLACED, STATUS_VALID};
use crate::service::{self, READ};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::{OperationFuture, operation_input, operation_output};
use aphel_sdk::records::{RecordAccess, accessible_record};

const INVALID: &str = "document_find_invalid";

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct FindInput {
    record_type: String,
    record_id: String,
    #[serde(default)]
    document_type: Option<String>,
    #[serde(default)]
    period: Option<String>,
}

const MAX_PERIODS: usize = 24;

fn month_of(value: &str) -> Option<(i32, u32)> {
    let mut parts = value.trim().split(['-', '/']);
    let first: u32 = parts.next()?.trim().parse().ok()?;
    let second: u32 = parts.next()?.trim().parse().ok()?;
    let (year, month) = if first > 12 {
        (first, second)
    } else {
        (second, first)
    };
    ((1..=12).contains(&month) && year >= 1900).then_some((year as i32, month))
}

pub(crate) fn input_schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "record_type": { "type": "string", "description": "Type of the record that owns the documents, e.g. organizations.organization for a company" },
            "record_id": { "type": "string", "format": "uuid" },
            "document_type": { "type": "string", "description": "Key of a document type, e.g. cnd; leave it out to see the latest document of every type the record has" },
            "period": { "type": "string", "description": "Month the document refers to (competência), as YYYY-MM, e.g. 2025-09; leave it out for the latest one. Each item lists the periods kept for its type" }
        },
        "required": ["record_type", "record_id"],
        "additionalProperties": false
    })
}

pub(crate) fn output_schema() -> Value {
    json!({ "type": "object" })
}

pub(crate) fn find<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: FindInput = operation_input(input)?;
        service::require(ctx, READ)?;
        let owner = accessible_record(
            ctx,
            input.record_type.trim(),
            input.record_id.trim(),
            RecordAccess::Read,
        )
        .await?;
        let types = store::types(ctx.pool()).await?;
        let wanted = match input
            .document_type
            .as_deref()
            .map(str::trim)
            .filter(|key| !key.is_empty())
        {
            Some(key) => Some(
                types
                    .iter()
                    .find(|kind| kind.key == key)
                    .map(|kind| kind.id)
                    .ok_or_else(|| {
                        AppError::invalid_fields_code(
                            INVALID,
                            "unknown document type",
                            vec![FieldViolation::new(
                                "document_type",
                                format!(
                                    "no document type has this key; known keys: {}",
                                    types
                                        .iter()
                                        .map(|kind| kind.key.as_str())
                                        .collect::<Vec<_>>()
                                        .join(", ")
                                ),
                            )],
                        )
                    })?,
            ),
            None => None,
        };
        let period = match input
            .period
            .as_deref()
            .map(str::trim)
            .filter(|value| !value.is_empty())
        {
            Some(value) => Some(month_of(value).ok_or_else(|| {
                AppError::invalid_fields_code(
                    INVALID,
                    "invalid period",
                    vec![FieldViolation::new("period", "use YYYY-MM, e.g. 2025-09")],
                )
            })?),
            None => None,
        };
        let today = service::today(ctx).await?;
        let mut documents: Vec<_> =
            store::owner_documents(ctx.pool(), owner.record_type.as_str(), owner.record_id)
                .await?
                .into_iter()
                .filter(|document| {
                    document.status != STATUS_REPLACED
                        && wanted.is_none_or(|id| id == document.document_type_id)
                })
                .collect();
        documents.sort_by(|a, b| {
            b.period
                .cmp(&a.period)
                .then(b.issued_on.cmp(&a.issued_on))
                .then(b.created_at.cmp(&a.created_at))
        });
        let mut periods: BTreeMap<Uuid, Vec<String>> = BTreeMap::new();
        for document in &documents {
            if let Some(month) = document.period.map(|date| date.format("%Y-%m").to_string()) {
                let kept = periods.entry(document.document_type_id).or_default();
                if !kept.contains(&month) && kept.len() < MAX_PERIODS {
                    kept.push(month);
                }
            }
        }
        let mut latest: BTreeMap<Uuid, Value> = BTreeMap::new();
        for document in documents {
            if latest.contains_key(&document.document_type_id)
                || period.is_some_and(|(year, month)| {
                    document
                        .period
                        .is_none_or(|date| date.year() != year || date.month() != month)
                })
            {
                continue;
            }
            let kind = types
                .iter()
                .find(|kind| kind.id == document.document_type_id);
            let valid = document.status == STATUS_VALID
                && document.expires_on.is_none_or(|expires| expires >= today);
            latest.insert(
                document.document_type_id,
                json!({
                    "document_id": document.id,
                    "document_type": kind.map(|kind| kind.key.as_str()),
                    "document_type_name": kind.map(|kind| kind.name.as_str()),
                    "file_id": document.file_id,
                    "file_name": document.name,
                    "issued_on": document.issued_on,
                    "expires_on": document.expires_on,
                    "period": document.period,
                    "valid": valid,
                    "periods_kept": periods.get(&document.document_type_id).cloned().unwrap_or_default(),
                }),
            );
        }
        operation_output(json!({
            "today": today,
            "items": latest.into_values().collect::<Vec<_>>(),
        }))
    })
}

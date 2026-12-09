use std::sync::Arc;

use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{OperationFuture, OperationHandler, RuntimeContribution};
use aphel_sdk::connectors::{
    INTAKE_POINT, IntakeDeclaration, IntakeFile, IntakeFiling, IntakeOutcome, IntakeStatus,
};

use crate::model::{Document, InboxItem, SOURCE_CONNECTOR};
use crate::recognize::Detected;
use crate::service::{self, DOCUMENT, Incoming, Outcome};

pub(crate) const NAME: &str = "document_library";

struct Handler;

impl OperationHandler for Handler {
    fn call<'a>(&'a self, ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
        Box::pin(async move {
            let file: IntakeFile = serde_json::from_value(input)
                .map_err(|error| AppError::Validation(format!("invalid intake file: {error}")))?;
            let outcome = receive(ctx, file).await?;
            serde_json::to_value(outcome).map_err(|error| AppError::Internal(error.to_string()))
        })
    }
}

async fn receive(ctx: &Ctx<'_>, file: IntakeFile) -> Result<IntakeOutcome, AppError> {
    let file_id = Uuid::parse_str(&file.file_id)
        .map_err(|_| AppError::Validation("invalid file id".to_owned()))?;
    let content = service::content_of(ctx, file_id).await?;
    let incoming = Incoming {
        replaces: false,
        file_id,
        file_name: file.name.clone(),
        checksum: file.checksum.clone(),
        size: file.size,
        source: SOURCE_CONNECTOR,
        source_detail: Some(file.relative_path.clone()),
        path: Some(file.relative_path.clone()),
        owner: None,
        type_id: None,
        metadata: Detected::default(),
        unregistered: None,
    };
    Ok(match service::ingest(ctx, incoming, content).await? {
        Outcome::Stored(document) => IntakeOutcome {
            status: IntakeStatus::Accepted,
            message: Some(format!("kept as {}", document.name)),
            record_type: Some(DOCUMENT.to_owned()),
            record_id: Some(document.id.to_string()),
            filing: Some(document_filing(&document)),
        },
        Outcome::AlreadyStored(document) => IntakeOutcome {
            status: IntakeStatus::Accepted,
            message: Some(format!("already kept as {}", document.name)),
            record_type: Some(DOCUMENT.to_owned()),
            record_id: Some(document.id.to_string()),
            filing: Some(document_filing(&document)),
        },
        Outcome::Pending(item) => IntakeOutcome {
            status: IntakeStatus::Pending,
            message: item.detail.clone(),
            record_type: None,
            record_id: None,
            filing: Some(pending_filing(&item)),
        },
    })
}

fn document_filing(document: &Document) -> IntakeFiling {
    IntakeFiling {
        name: Some(document.name.clone()),
        owner_type: Some(document.record_type.clone()),
        owner_id: Some(document.record_id.to_string()),
        date: document
            .period
            .or(document.issued_on)
            .map(|date| date.format("%Y-%m-%d").to_string()),
        values: [("identifier", document.identifier.clone())]
            .into_iter()
            .filter_map(|(key, value)| Some((key.to_owned(), value?)))
            .collect(),
    }
}

fn pending_filing(item: &InboxItem) -> IntakeFiling {
    IntakeFiling {
        name: Some(item.file_name.clone()),
        owner_type: item.record_type.clone(),
        owner_id: item.record_id.map(|id| id.to_string()),
        date: None,
        values: Default::default(),
    }
}

pub(crate) fn contribution() -> RuntimeContribution {
    let declaration = IntakeDeclaration {
        label: None,
        extensions: Vec::new(),
    };
    RuntimeContribution::new(
        crate::KEY,
        INTAKE_POINT,
        NAME,
        Some("Document library".to_owned()),
        serde_json::to_value(declaration).unwrap_or_else(|_| json!({})),
        Arc::new(Handler),
    )
}

mod deliver;
mod dto;
mod find;
mod http;
mod identifiers;
mod intake;
mod model;
mod owners;
mod pdf_text;
mod portal;
mod recognize;
mod section;
mod service;
mod store;
mod triggers;
mod vocabulary;

use std::sync::Arc;

use aphel_contract_automation::AutomationBuilder;
use async_trait::async_trait;
use serde_json::Value;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, HookCtx, Manifest, Migration, Module, WorkerParts,
};
use aphel_kernel::records::{RecordSaving, SavingRecord};
use aphel_sdk::platform::application::fields::builtin::{
    field, record_field, timestamps, with_fields,
};
use aphel_sdk::platform::application::fields::{
    EntityDefinition, EntityTraits, LocalizedLabels, WriteMode,
};
use aphel_sdk::platform::application::files::{FileReferenceColumn, FileReferenceSource};
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::shared::{JobContext, JobHandler, RecordType};
use aphel_sdk::platform::domain::access::{AccessScope, Permission, PermissionDefinition};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::records::GenericRecordHandler;

use crate::model::{
    SOURCE_CONNECTOR, SOURCE_PLUGIN, SOURCE_UPLOAD, STATUS_EXPIRED, STATUS_REPLACED, STATUS_VALID,
};
use crate::service::{DOCUMENT, MANAGE, READ, TYPE, UPLOAD};

pub(crate) const KEY: &str = "document_library";
const DESCRIPTION: &str = "Documents kept for each record by type (certificates, contracts, monthly tax slips): recognized from the text or the file name, matched to their owner, versioned, with validity and expiry, and a queue for what needs a person";
const EXPIRE_JOB: &str = "document_library.expire";
const EXPIRE_CRON: &str = "0 15 3 * * *";

pub(crate) fn labels(key: &str) -> LocalizedLabels {
    LocalizedLabels::from_catalog(include_str!("../locales/labels.json"), key)
}

struct KeptFiles;

impl FileReferenceSource for KeptFiles {
    fn file_columns(&self) -> Vec<FileReferenceColumn> {
        vec![
            FileReferenceColumn::new("library_documents", "file_id"),
            FileReferenceColumn::new("document_inbox", "file_id"),
        ]
    }
}

struct ExpireHandler;

#[async_trait]
impl JobHandler for ExpireHandler {
    fn kind(&self) -> &str {
        EXPIRE_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let state = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = Ctx::from_state(state.as_ref(), &scope).await?;
        let expired = service::expire_due(&ctx).await?;
        let expiring = service::warn_expiring(&ctx).await?;
        let missing = service::notice_missing(&ctx).await?;
        if expired + expiring + missing > 0 {
            tracing::info!(expired, expiring, missing, "documents checked");
        }
        Ok(())
    }
}

async fn create_only_by_upload(
    _ctx: &mut HookCtx<'_>,
    saving: SavingRecord,
) -> Result<SavingRecord, AppError> {
    if saving.record_type.as_str() == DOCUMENT && saving.draft.mode == WriteMode::Create {
        return Err(AppError::validation_code(
            service::DOCUMENT_INVALID,
            "documents are added by uploading a file to the document library",
        ));
    }
    Ok(saving)
}

fn type_definition() -> Result<EntityDefinition, AppError> {
    let definition = EntityDefinition::new(
        RecordType::from_static(TYPE),
        "document_types",
        Permission::from_static(READ),
    )
    .capabilities(
        EntityTraits::default()
            .with_trait("records.global")
            .localized_labels(labels("Document types"))
            .singular_labels(labels("Document type")),
    )
    .title_field("name")
    .system_field(field("name", labels("Name"), FieldType::Text)?.searchable())
    .system_field(field("key", labels("Key"), FieldType::Text)?)
    .system_field(field("group_name", labels("Group"), FieldType::Text)?)
    .system_field(field("is_active", labels("Active"), FieldType::Checkbox)?)
    .system_field(
        field(
            "tracking_field",
            labels("Tracked by field"),
            FieldType::Text,
        )?
        .read_only(),
    );
    Ok(with_fields(definition, timestamps()?))
}

fn document_definition() -> Result<EntityDefinition, AppError> {
    let update = Permission::from_static(UPLOAD);
    let manage = Permission::from_static(MANAGE);
    let record_type = RecordType::from_static(DOCUMENT);
    let definition = EntityDefinition::new(
        record_type.clone(),
        "library_documents",
        Permission::from_static(READ),
    )
    .events("document")
    .capabilities(
        EntityTraits::default()
            .primary_type()
            .automatable()
            .localized_labels(labels("Documents"))
            .singular_labels(labels("Document"))
            .free_text_fields(&["notes"]),
    )
    .generic_mutations(manage.clone(), manage)
    .update_permission(update)
    .title_field("name")
    .system_field(
        field("name", labels("Name"), FieldType::Text)?
            .required()
            .searchable(),
    )
    .system_field(
        record_field("document_type_id", labels("Type"), TYPE)?
            .required()
            .read_only(),
    )
    .system_field(field("record_type", labels("Kind of record"), FieldType::Text)?.read_only())
    .system_field(field("record_id", labels("Record"), FieldType::Text)?.read_only())
    .system_field(field("period", labels("Month"), FieldType::Date)?)
    .system_field(field("identifier", labels("Number"), FieldType::Text)?)
    .system_field(field("issued_on", labels("Issued on"), FieldType::Date)?)
    .system_field(field("expires_on", labels("Valid until"), FieldType::Date)?)
    .system_field(
        field("status", labels("Status"), FieldType::Select)?
            .read_only()
            .with_option(STATUS_VALID, labels("Valid"), Some("#1a7f37"))
            .with_option(STATUS_EXPIRED, labels("Expired"), Some("#cf222e"))
            .with_option(STATUS_REPLACED, labels("Replaced"), Some("#6e7781")),
    )
    .system_field(
        field("source", labels("Source"), FieldType::Select)?
            .read_only()
            .with_option(SOURCE_UPLOAD, labels("Upload"), None)
            .with_option(SOURCE_CONNECTOR, labels("Local connector"), None)
            .with_option(SOURCE_PLUGIN, labels("Plugin"), None),
    )
    .system_field(field("notes", labels("Notes"), FieldType::LongText)?)
    .system_field(field("created_by", labels("Added by"), FieldType::User)?.read_only());
    Ok(with_fields(definition, timestamps()?)
        .handler(Arc::new(GenericRecordHandler::new(record_type))))
}

pub struct DocumentLibraryModule;

impl Module for DocumentLibraryModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Document library", APHEL_VERSION)
            .description(DESCRIPTION)
            .owned_tables(&[
                "document_types",
                "library_documents",
                "document_inbox",
                "document_owner_rules",
                "library_gaps",
                "library_downloads",
            ])
            .migration(Migration::new(
                1,
                "create document library",
                include_str!("../migrations/0001_create_document_library.sql"),
            ))
            .migration(Migration::new(
                2,
                "document type tracking field",
                include_str!("../migrations/0002_document_type_tracking_field.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.operation(
            aphel_sdk::operation!("document_library.deliver"),
            aphel_kernel::modules::OperationSpec::write(
                "Deliver a document of a known type to a record, as a plugin that fetched it (a certificate, a tax slip): { record_type, record_id, document_type (key), file_name, content_base64 (up to 20 MB), issued_on?, expires_on?, identifier?, source_detail?, replaces? } -> { outcome: stored|already_stored|pending, document_id?, pending_id?, reason? }. Dates the caller gives win over what is read from the text. With replaces true (a fresh copy fetched from the issuing agency) the document replaces the one of the same date or a newer one instead of waiting in the pending documents. Needs document_library.upload and read access to the record",
            ),
            deliver::deliver,
        );
        app.operation(
            aphel_sdk::operation!("document_library.find"),
            aphel_kernel::modules::OperationSpec::read(
                "Latest document of each type kept for a record, or of one type, or the one of a given month (period YYYY-MM, the competência), with its file, whether it is still valid today and the months kept for that type: { record_type, record_id, document_type? (key), period? } -> { today, items: [{ document_id, document_type, document_type_name, file_id, file_name, issued_on, expires_on, period, valid, periods_kept }] }",
            )
            .requiring(READ)
            .labelled(labels("Find documents"))
            .ai_tool()
            .with_schemas(find::input_schema(), find::output_schema()),
            find::find,
        );
        app.entity(type_definition()?);
        app.entity(document_definition()?);
        app.filter(RecordSaving, DEFAULT_PRIORITY, |ctx, saving| {
            Box::pin(create_only_by_upload(ctx, saving))
        });
        app.permission(PermissionDefinition::record(Permission::from_static(READ)))
            .grant_to(["admin", "manager", "member"]);
        app.permission(PermissionDefinition::record(Permission::from_static(
            UPLOAD,
        )))
        .grant_to(["admin", "manager", "member"]);
        app.permission(PermissionDefinition::administrative(
            Permission::from_static(MANAGE),
        ))
        .grant_to(["admin", "manager"]);
        app.contribute::<dyn FileReferenceSource>(Arc::new(KeptFiles));
        app.contribute::<dyn aphel_sdk::customer_portal::PortalSection>(Arc::new(
            portal::DocumentsSection,
        ));
        app.contribute::<dyn aphel_contract_site::SiteContentSource>(Arc::new(
            aphel_contract_site::CoreIslands {
                owner: KEY,
                islands: portal::ISLANDS,
            },
        ));
        app.contribute(Arc::new(intake::contribution()));
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(75, |pool, registry| {
                Arc::new(section::DocumentTypesSection::new(
                    pool.clone(),
                    registry.clone(),
                ))
            }),
        ));
        app.openapi_tag(http::TAG, DESCRIPTION)
            .routes(|_| http::router())
            .triggers(triggers::document_triggers())
            .worker(|_| {
                WorkerParts::default()
                    .handler(Arc::new(ExpireHandler))
                    .schedule(
                        ScheduledJobDefinition::new(EXPIRE_JOB, EXPIRE_CRON)
                            .expect("the document expiry cron expression is valid")
                            .with_max_attempts(3),
                    )
            });
        Ok(())
    }
}

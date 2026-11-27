mod attachments;
mod decisions;
mod examples;
mod fill;
mod http;
mod jobs;
mod learning;
mod model;
mod options;
mod rules;
mod section;
mod store;

use std::sync::Arc;

use serde_json::json;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, Manifest, Migration, Module, OperationSpec,
};
use aphel_kernel::records::{RecordPurged, RecordSaved};
use aphel_sdk::ai::{AiTask, AiTier, AiVectorSource};
use aphel_sdk::ai_fields::{EXAMPLES_TASK, FILL_TASK, KEY};
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::records::{RecordAccess, accessible_record};
use aphel_sdk::{OperationKey, operation};

use crate::model::{FillQueued, FillRequest, TRIGGER_OPERATION};

const REVIEW_KEY: &str = "ai_fields.review";
const MANAGE_KEY: &str = "ai_fields.manage";
pub(crate) const REVIEW: Permission = Permission::from_static(REVIEW_KEY);
pub(crate) const MANAGE: Permission = Permission::from_static(MANAGE_KEY);
const HOOK_PRIORITY: i32 = DEFAULT_PRIORITY + 50;
const OP_FILL: OperationKey<FillRequest, FillQueued> = operation!("ai_fields.fill");

pub(crate) fn file_ids(raw: &[String]) -> Result<Vec<uuid::Uuid>, AppError> {
    if raw.len() > attachments::MAX_FILES {
        return Err(AppError::validation_code(
            attachments::FILE_UNSUPPORTED,
            format!("send at most {} files", attachments::MAX_FILES),
        ));
    }
    raw.iter()
        .map(|id| {
            uuid::Uuid::parse_str(id.trim()).map_err(|_| {
                AppError::not_found_code(
                    attachments::FILE_NOT_ATTACHED,
                    "the file is not attached to this record",
                )
            })
        })
        .collect()
}

async fn queue_fill(ctx: &Ctx<'_>, request: FillRequest) -> Result<FillQueued, AppError> {
    let record = accessible_record(
        ctx,
        &request.record_type,
        &request.record_id,
        RecordAccess::Update,
    )
    .await?;
    let person = !ctx.scope.is_system() && ctx.scope.service().is_none();
    let mut tx = ctx.begin().await?;
    ctx.jobs()
        .enqueue(
            &mut tx,
            jobs::fill_job(
                &request.record_type,
                record.record_id,
                TRIGGER_OPERATION,
                !person,
                request.text.filter(|text| !text.trim().is_empty()),
                file_ids(&request.file_ids)?,
                person.then(|| ctx.scope.user_id().as_str().to_owned()),
            ),
        )
        .await?;
    tx.commit().await?;
    Ok(FillQueued { queued: true })
}

pub struct AiFieldsModule;

impl Module for AiFieldsModule {
    fn manifest(&self) -> Manifest {
        let mut manifest = Manifest::new(KEY, "AI fields", APHEL_VERSION)
            .description(
                "Fields filled by AI from what people wrote (classify, extract, identify a person or company), with confidence, a review queue for uncertain values and learning from the corrections reviewers approve",
            )
            .depends_on("ai", "*")
            .owned_tables(&[
                "ai_field_rules",
                "ai_field_runs",
                "ai_field_decisions",
                "ai_field_examples",
            ])
            .migration(Migration::new(
                1,
                "create AI field rules, decisions and examples",
                include_str!("../migrations/0001_create_ai_fields.sql"),
            ));
        manifest.base = manifest
            .base
            .permission(REVIEW_KEY, "Revisar os exemplos de correção da IA")
            .permission(MANAGE_KEY, "Configurar os campos preenchidos pela IA");
        manifest
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(50, |pool, registry| {
                Arc::new(section::RulesSection::new(pool.clone(), registry.clone()))
            }),
        ));
        app.contribute(Arc::new(AiTask::new(
            FILL_TASK,
            AiTier::Fast,
            "Preencher campos com IA",
            "Fill fields with AI",
        )));
        app.contribute(Arc::new(AiTask::new(
            EXAMPLES_TASK,
            AiTier::Embedding,
            "Exemplos de correção parecidos",
            "Similar correction examples",
        )));
        app.contribute::<dyn AiVectorSource>(Arc::new(examples::ExampleVectors));
        app.permission(PermissionDefinition::administrative(REVIEW))
            .grant_to(["admin", "manager"]);
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin"]);
        app.on(RecordSaved, HOOK_PRIORITY, |ctx, args| {
            Box::pin(learning::after_save(ctx, args))
        })
        .on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(learning::forget(ctx, args))
        });
        app.job(|env| Arc::new(jobs::Fill::new(env.clone())));
        app.operation(
            OP_FILL,
            OperationSpec::write(
                "Ask the AI to fill the empty fields of a record it is set up for, from the record's own text or from the text given, and from files attached to the record (PDF or image, up to 5, read by models with the files capability): { record_type, record_id, text?, file_ids? } -> { queued: true }",
            )
            .with_schemas(
                json!({
                    "type": "object",
                    "properties": {
                        "record_type": { "type": "string" },
                        "record_id": { "type": "string" },
                        "text": { "type": "string" },
                        "file_ids": { "type": "array", "items": { "type": "string" }, "maxItems": 5 }
                    },
                    "required": ["record_type", "record_id"]
                }),
                json!({ "type": "object", "properties": { "queued": { "type": "boolean" } } }),
            ),
            |ctx, input| Box::pin(queue_fill(ctx, input)),
        );
        app.openapi_tag(
            http::TAG,
            "AI fields: rules, the review queue of uncertain values and the correction examples the AI learns from",
        )
        .routes(|_| http::router());
        Ok(())
    }
}

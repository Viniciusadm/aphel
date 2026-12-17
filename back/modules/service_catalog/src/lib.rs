mod ai_knowledge;
mod config_references;
mod section;
mod store;

use std::sync::Arc;

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, DEFAULT_PRIORITY, Manifest, Migration, Module};
use aphel_kernel::records::RecordSaving;
use aphel_sdk::platform::application::fields::builtin::{
    field, priority_field, timestamps, with_fields,
};
use aphel_sdk::platform::application::fields::{EntityDefinition, EntityTraits, LocalizedLabels};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::records::GenericRecordHandler;
use aphel_sdk::service_catalog::{
    AUDIENCE_BOTH, AUDIENCE_CUSTOMER, AUDIENCE_INTERNAL, CatalogService, EXECUTION_ASSISTED,
    EXECUTION_AUTONOMOUS, EXECUTION_MANUAL, KEY, MANAGE, READ, SERVICE, ServiceCatalog,
};

const TABLE: &str = "service_catalog_services";

fn labels(key: &str) -> LocalizedLabels {
    LocalizedLabels::from_catalog(include_str!("../locales/labels.json"), key)
}

fn definition() -> Result<EntityDefinition, AppError> {
    let read = Permission::from_static(READ);
    let manage = Permission::from_static(MANAGE);
    let record_type = RecordType::from_static(SERVICE);
    let default_priority =
        priority_field("default_priority", Some(labels("Default priority")))?.required();
    let definition = EntityDefinition::new(record_type.clone(), TABLE, read)
        .events("service_catalog.service")
        .capabilities(
            EntityTraits::default()
                .primary_type()
                .localized_labels(labels("Services"))
                .singular_labels(labels("Service"))
                .free_text_fields(&["description", "ai_instructions", "task_templates"]),
        )
        .generic_mutations(manage.clone(), manage.clone())
        .update_permission(manage)
        .title_field("name")
        .archive_column("archived_at")
        .system_field(
            field("name", labels("Name"), FieldType::Text)?
                .required()
                .searchable(),
        )
        .system_field(
            field("description", labels("Description"), FieldType::LongText)?.searchable(),
        )
        .system_field(field(
            "team_id",
            labels("Responsible team"),
            FieldType::Team,
        )?)
        .system_field(default_priority)
        .system_field(
            field(
                "execution_mode",
                labels("Execution mode"),
                FieldType::Select,
            )?
            .required()
            .with_option(EXECUTION_MANUAL, labels("Manual"), Some("#6e7781"))
            .with_option(
                EXECUTION_ASSISTED,
                labels("Assisted by AI"),
                Some("#1f6feb"),
            )
            .with_option(
                EXECUTION_AUTONOMOUS,
                labels("Autonomous AI"),
                Some("#8250df"),
            ),
        )
        .system_field(
            field("audience", labels("Who it is for"), FieldType::Select)?
                .with_option(AUDIENCE_CUSTOMER, labels("Customers"), Some("#1f6feb"))
                .with_option(AUDIENCE_INTERNAL, labels("Internal"), Some("#6e7781"))
                .with_option(
                    AUDIENCE_BOTH,
                    labels("Customers and internal"),
                    Some("#1a7f37"),
                ),
        )
        .system_field(field(
            "required_info",
            labels("Required information"),
            FieldType::LongText,
        )?)
        .system_field(field(
            "task_templates",
            labels("Service tasks"),
            FieldType::LongText,
        )?)
        .system_field(field(
            "ai_instructions",
            labels("Instructions for the AI"),
            FieldType::LongText,
        )?)
        .system_field(field(
            "customer_requestable",
            labels("Customers can request it in the customer area"),
            FieldType::Checkbox,
        )?);
    Ok(with_fields(definition, timestamps()?)
        .handler(Arc::new(GenericRecordHandler::new(record_type))))
}

struct Catalog;

#[async_trait]
impl ServiceCatalog for Catalog {
    async fn find(&self, pool: &Db, id: Uuid) -> Result<Option<CatalogService>, AppError> {
        store::find(pool, id).await
    }

    async fn active(&self, pool: &Db) -> Result<Vec<CatalogService>, AppError> {
        store::active(pool).await
    }
}

pub struct ServiceCatalogModule;

impl Module for ServiceCatalogModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Service catalog", APHEL_VERSION)
            .description(
                "The services a company handles: description, responsible team, default priority, the information each one needs, instructions for the AI and how it may run (manual, assisted or autonomous)",
            )
            .owned_tables(&[TABLE])
            .migration(Migration::new(
                1,
                "create service catalog",
                include_str!("../migrations/0001_create_service_catalog.sql"),
            ))
            .migration(Migration::new(
                2,
                "add service tasks",
                include_str!("../migrations/0002_service_tasks.sql"),
            ))
            .migration(Migration::new(
                3,
                "who a service is for",
                include_str!("../migrations/0003_service_audience.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.entity(definition()?);
        app.provide::<dyn ServiceCatalog>(Arc::new(Catalog));
        app.contribute::<dyn aphel_sdk::ai_knowledge::KnowledgeScope>(Arc::new(
            ai_knowledge::Services,
        ));
        app.contribute::<dyn aphel_sdk::ai_knowledge::KnowledgeSource>(Arc::new(
            ai_knowledge::Services,
        ));
        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(Arc::new(
            config_references::References,
        ));
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(20, |pool, _registry| {
                Arc::new(section::ServicesSection::new(pool.clone()))
            }),
        ));
        app.filter(RecordSaving, DEFAULT_PRIORITY, |_ctx, mut saving| {
            Box::pin(async move {
                if saving.record_type.as_str() == SERVICE {
                    let values = &mut saving.draft.values;
                    for (field, default) in [
                        ("customer_requestable", json!(false)),
                        ("audience", json!(AUDIENCE_CUSTOMER)),
                    ] {
                        if values.get(field).is_none_or(Value::is_null) {
                            values.insert(field.to_owned(), default);
                        }
                    }
                }
                Ok(saving)
            })
        });
        app.permission(PermissionDefinition::record(Permission::from_static(READ)))
            .grant_to(["admin", "manager", "member"]);
        app.permission(PermissionDefinition::administrative(
            Permission::from_static(MANAGE),
        ));
        Ok(())
    }
}

mod catalog;
mod config_references;
mod dashboard;
mod defaults;
pub mod domain;
pub(crate) mod exposed_operations;
pub(crate) mod guidance;
pub(crate) mod hooks;
pub mod http;
pub(crate) mod lost_reason_section;
pub(crate) mod requirements;
pub mod rotting;
pub mod section;
pub mod seed;
pub mod service;
pub mod store;

use aphel_kernel::modules::Migration;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Module};
use aphel_kernel::records::RecordValidating;
use aphel_sdk::platform::application::public_events::{
    PublicEventDefinition, PublicResource, event,
};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

const CHECKLIST_RESOURCE: PublicResource = PublicResource::payload("workflow.record");

pub const KEY: &str = "workflow";
pub(crate) const STAGE_REQUIREMENTS_PRIORITY: i32 = 5;
pub(crate) const STAGE_CHECKLIST_PRIORITY: i32 = 20;

const PUBLIC_EVENTS: &[PublicEventDefinition] = &[
    event(
        guidance::domain::RECORD_CHECKLIST_ITEM_CHECKED,
        CHECKLIST_RESOURCE,
        "An item of the stage checklist of the record was checked",
    ),
    event(
        guidance::domain::RECORD_CHECKLIST_ITEM_UNCHECKED,
        CHECKLIST_RESOURCE,
        "An item of the stage checklist of the record was unchecked",
    ),
];

pub struct WorkflowModule;

impl Module for WorkflowModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Workflow", APHEL_VERSION)
            .description(
                "Workflow stages (probability, rotting, required fields, guidance and checklist) and lost reasons",
            )
            .owned_tables(&["lost_reasons", "workflow", "workflow_stage_checklist_items", "workflow_stage_guidance", "workflow_stages", "workflow_teams", "workflow_checklist_progress"])
            .migration(Migration::new(
                1,
                "create workflow",
                include_str!("../migrations/0001_create_pipelines.sql"),
            ))
            .migration(Migration::new(
                2,
                "pipelines per record type",
                include_str!("../migrations/0002_pipelines_per_record_type.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.provide::<dyn aphel_sdk::workflow::WorkflowViews>(std::sync::Arc::new(
            catalog::NativeWorkflowCatalog,
        ));
        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(
            std::sync::Arc::new(config_references::References),
        );
        app.transform_entities("workflow.staged", rotting::extend_staged);
        app.contribute::<dyn aphel_sdk::points::ReferenceProvider>(std::sync::Arc::new(
            catalog::StageRefs,
        ));
        app.provide::<dyn aphel_sdk::workflow::WorkflowCatalog>(std::sync::Arc::new(
            catalog::NativeWorkflowCatalog,
        ));
        app.contribute::<dyn aphel_sdk::dashboard::DashboardReferenceCatalog>(std::sync::Arc::new(
            dashboard::WorkflowDashboardReferences,
        ));
        app.contract(aphel_sdk::workflow::DESCRIPTOR);
        app.permission(
            aphel_sdk::platform::domain::access::PermissionDefinition::administrative(
                aphel_sdk::platform::domain::access::Permission::from_static("workflow.read"),
            ),
        )
        .grant_to(["admin", "manager", "member"]);
        app.contribute(std::sync::Arc::new(
            aphel_sdk::platform::infrastructure::custom_objects::RecordTypeScopedTable(
                "workflow_checklist_progress",
            ),
        ));
        app.on(aphel_kernel::records::RecordPurged, 10, |ctx, args| {
            Box::pin(async move {
                store::forget_checklist(
                    ctx.tx,
                    args.record_type.as_str(),
                    &args.record.record_id.to_string(),
                )
                .await?;
                Ok(())
            })
        });

        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::versioning::fragments::SectionFragmentLayout {
                section: "lost_reasons",
                collections: vec![
                    aphel_sdk::configuration::versioning::fragments::FragmentCollection {
                        path: None,
                        kind: "lost_reason",
                        key_fields: &["key"],
                    },
                ],
            },
        ));

        app.entity(
            aphel_sdk::platform::application::fields::builtin::with_fields(
                aphel_sdk::platform::application::fields::EntityDefinition::new(
                    aphel_sdk::platform::application::shared::RecordType::from_static(
                        "workflow.pipeline",
                    ),
                    "workflow",
                    aphel_sdk::platform::domain::access::Permission::from_static("workflow.read"),
                )
                .capabilities(
                    aphel_sdk::platform::application::fields::EntityTraits::default()
                        .with_trait("records.global")
                        .localized_labels(crate::labels("Funnels"))
                        .singular_labels(crate::labels("Funnel")),
                )
                .title_field("name")
                .system_field(aphel_sdk::platform::application::fields::builtin::field(
                    "name",
                    "Name",
                    aphel_sdk::platform::domain::fields::FieldType::Text,
                )?)
                .system_field(
                    aphel_sdk::platform::application::fields::builtin::field(
                        "is_active",
                        "Active",
                        aphel_sdk::platform::domain::fields::FieldType::Checkbox,
                    )?,
                ),
                aphel_sdk::platform::application::fields::builtin::timestamps()?,
            ),
        );

        app.entity(
            aphel_sdk::platform::application::fields::builtin::with_fields(
                aphel_sdk::platform::application::fields::EntityDefinition::new(
                    aphel_sdk::platform::application::shared::RecordType::from_static(
                        "workflow.stage",
                    ),
                    "workflow_stages",
                    aphel_sdk::platform::domain::access::Permission::from_static("workflow.read"),
                )
                .capabilities(
                    aphel_sdk::platform::application::fields::EntityTraits::default()
                        .with_trait("records.global")
                        .localized_labels(crate::labels("Stages"))
                        .singular_labels(crate::labels("Stage")),
                )
                .title_field("name")
                .system_field(aphel_sdk::platform::application::fields::builtin::field(
                    "name",
                    "Name",
                    aphel_sdk::platform::domain::fields::FieldType::Text,
                )?)
                .system_field(
                    aphel_sdk::platform::application::fields::builtin::field(
                        "is_active",
                        "Active",
                        aphel_sdk::platform::domain::fields::FieldType::Checkbox,
                    )?,
                ),
                aphel_sdk::platform::application::fields::builtin::timestamps()?,
            ),
        );

        app.entity(
            aphel_sdk::platform::application::fields::builtin::with_fields(
                aphel_sdk::platform::application::fields::EntityDefinition::new(
                    aphel_sdk::platform::application::shared::RecordType::from_static(
                        "workflow.lost_reason",
                    ),
                    "lost_reasons",
                    aphel_sdk::platform::domain::access::Permission::from_static("workflow.read"),
                )
                .capabilities(
                    aphel_sdk::platform::application::fields::EntityTraits::default()
                        .with_trait("records.global")
                        .localized_labels(crate::labels("Lost reasons"))
                        .singular_labels(crate::labels("Lost reason")),
                )
                .title_field("name")
                .system_field(aphel_sdk::platform::application::fields::builtin::field(
                    "name",
                    "Name",
                    aphel_sdk::platform::domain::fields::FieldType::Text,
                )?)
                .system_field(
                    aphel_sdk::platform::application::fields::builtin::field(
                        "is_active",
                        "Active",
                        aphel_sdk::platform::domain::fields::FieldType::Checkbox,
                    )?,
                ),
                aphel_sdk::platform::application::fields::builtin::timestamps()?,
            ),
        );

        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::versioning::fragments::NestedFragmentLayout {
                section: "workflow",
                parent_kind: "pipeline",
                child_kind: "stage",
                children_field: "stages",
            },
        ));
        for (record_type, table) in [
            ("workflow.pipeline", "workflow"),
            ("workflow.stage", "workflow_stages"),
            ("workflow.lost_reason", "lost_reasons"),
        ] {
            app.contribute(std::sync::Arc::new(
                aphel_sdk::platform::infrastructure::query::aggregate::LookupTitleSource {
                    record_type,
                    table,
                    title_column: "name",
                },
            ));
        }
        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(30, |pool, registry| {
                let _ = registry;
                std::sync::Arc::new(crate::section::PipelinesSection::new(
                    registry.clone(),
                    crate::store::PipelineStore::new(pool.clone()),
                    aphel_sdk::configuration::ConfigKeyClient::new(pool.clone()),
                    aphel_sdk::platform::infrastructure::fields::MySqlFieldDefinitionRepository::new(
                        pool.clone(),
                    ),
                ))
            }),
        ));
        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(40, |pool, registry| {
                let _ = registry;
                std::sync::Arc::new(crate::lost_reason_section::LostReasonsSection::new(
                    crate::store::PipelineStore::new(pool.clone()),
                    aphel_sdk::configuration::ConfigKeyClient::new(pool.clone()),
                ))
            }),
        ));
        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(200, |pool, registry| {
                let _ = registry;
                std::sync::Arc::new(crate::guidance::section::stage_guidance_section(pool))
            }),
        ));
        app.on(
            RecordValidating,
            STAGE_REQUIREMENTS_PRIORITY,
            |ctx, args| Box::pin(hooks::check_stage_requirements(ctx, args)),
        )
        .on(RecordValidating, STAGE_CHECKLIST_PRIORITY, |ctx, args| {
            Box::pin(hooks::check_stage_checklist(ctx, args))
        })
        .on(
            RecordValidating,
            STAGE_REQUIREMENTS_PRIORITY,
            |ctx, args| Box::pin(hooks::check_pipeline_owner(ctx, args)),
        )
        .on(
            RecordValidating,
            STAGE_REQUIREMENTS_PRIORITY,
            |ctx, args| Box::pin(hooks::check_completion_team(ctx, args)),
        )
        .on(
            RecordValidating,
            STAGE_REQUIREMENTS_PRIORITY,
            |ctx, args| Box::pin(hooks::check_stage_kept(ctx, args)),
        )
        .filter(
            aphel_kernel::records::RecordSaving,
            STAGE_REQUIREMENTS_PRIORITY,
            |ctx, saving| Box::pin(hooks::fill_stage(ctx, saving)),
        )
        .consumer(|env| {
            defaults::DefaultPipelines::shared(env.pool.clone(), env.record_types.clone())
        })
        .openapi_tag(http::TAG, "Pipelines, stages and lost reasons")
        .routes(|_| http::router().merge(guidance::http::router()));
        for definition in PUBLIC_EVENTS {
            app.public_event(*definition);
        }
        exposed_operations::register(app);
        Ok(())
    }
}

pub(crate) fn labels(key: &str) -> aphel_sdk::platform::application::fields::LocalizedLabels {
    aphel_sdk::platform::application::fields::LocalizedLabels::from_catalog(
        include_str!("../locales/labels.json"),
        key,
    )
}

mod ai_context;
mod config_references;
mod engine;
mod hooks;
mod http;
mod model;
mod notifications;
mod policies;
mod runtime;
mod section;
mod store;

use std::sync::Arc;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, DEFAULT_PRIORITY, Manifest, Migration, Module};
use aphel_kernel::records::{RecordPurged, RecordSaved};
use aphel_sdk::notifications::NotificationKindDefinition;
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::sla::{KEY, SlaMilestones};

pub struct SlaModule;

impl Module for SlaModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "SLA", APHEL_VERSION)
            .description(
                "Deadlines for any record with stages: policies by kind of record and rule, first response and resolution targets in working time, stages that pause the clock, attention and critical levels, and events when a deadline is at risk or missed",
            )
            .depends_on("workflow", "*")
            .optional("business_calendar")
            .owned_tables(&["sla_policies", "sla_clocks"])
            .migration(Migration::new(
                1,
                "create sla policies and clocks",
                include_str!("../migrations/0001_create_sla.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.provide::<dyn SlaMilestones>(Arc::new(hooks::Milestones));
        app.provide::<dyn aphel_sdk::sla::SlaReader>(Arc::new(hooks::Reader));
        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(Arc::new(
            config_references::References,
        ));
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(30, |pool, registry| {
                Arc::new(section::PoliciesSection::new(
                    pool.clone(),
                    registry.clone(),
                ))
            }),
        ));
        app.contribute::<dyn aphel_sdk::ai::AiContextSource>(Arc::new(ai_context::AiDeadlines));
        app.on(RecordSaved, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::on_saved(ctx, args))
        })
        .on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::forget(ctx, args))
        })
        .job(|env| {
            Arc::new(runtime::Evaluate::new(
                env.pool.clone(),
                env.record_types.clone(),
            ))
        })
        .schedule(runtime::evaluate_schedule())
        .openapi_tag(http::TAG, "SLA policies and the deadline clocks of records")
        .routes(|_| http::router());
        app.contribute::<dyn aphel_sdk::notifications::NotificationSource>(Arc::new(
            notifications::SlaNotifications,
        ));
        app.contribute::<dyn aphel_sdk::notifications::NotificationTexts>(Arc::new(
            notifications::SlaNotificationTexts,
        ));
        for kind in [notifications::SLA_AT_RISK, notifications::SLA_MISSED] {
            app.contribute(Arc::new(
                NotificationKindDefinition::new(kind)
                    .email_by_default()
                    .push_by_default(),
            ));
        }
        Ok(())
    }
}

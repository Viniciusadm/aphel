mod attention;
pub(crate) mod compose;
mod http;
mod model;
mod notifications;
mod propose;
mod scopes;
mod section;
mod service;
pub(crate) mod sources;
pub(crate) mod store;
mod trial;
mod uses;

use std::sync::Arc;

use aphel_kernel::modules::{AppBuilder, DEFAULT_PRIORITY, Manifest, Migration};
use aphel_kernel::records::RecordPurged;
use aphel_sdk::ai_knowledge::{KnowledgeLog, KnowledgeSource};
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};

const TEACH_KEY: &str = "ai_knowledge.teach";
pub(crate) const TEACH: Permission = Permission::from_static(TEACH_KEY);

pub(crate) fn manifest(manifest: Manifest) -> Manifest {
    let mut manifest = manifest
        .owned_tables(&[
            "ai_knowledge_rules",
            "ai_knowledge_changes",
            "ai_knowledge_uses",
        ])
        .migration(Migration::new(
            9,
            "create the rules taught to the AI, their history and where knowledge was used",
            include_str!("../../migrations/0009_ai_knowledge.sql"),
        ));
    manifest.base = manifest
        .base
        .permission(TEACH_KEY, "Ver e ensinar o que a IA sabe");
    manifest
}

pub(crate) fn register(app: &mut AppBuilder) {
    app.permission(PermissionDefinition::administrative(TEACH))
        .grant_to(["admin", "manager", "member"]);
    app.contribute(Arc::new(propose::PROPOSE));
    app.contribute::<dyn KnowledgeSource>(Arc::new(sources::FieldRules));
    app.contribute::<dyn KnowledgeSource>(Arc::new(sources::AgentInstructions));
    app.contribute::<dyn KnowledgeSource>(Arc::new(sources::Examples));
    app.provide::<dyn KnowledgeLog>(Arc::new(compose::Log));
    app.contribute(Arc::new(
        aphel_sdk::configuration::ConfigSectionFactory::new(80, |pool, registry| {
            Arc::new(section::KnowledgeRulesSection::new(
                pool.clone(),
                registry.clone(),
            ))
        }),
    ));
    app.contribute(Arc::new(notifications::kind()));
    app.contribute::<dyn aphel_sdk::notifications::NotificationSource>(Arc::new(
        notifications::RuleNotifications,
    ));
    app.contribute::<dyn aphel_sdk::notifications::NotificationTexts>(Arc::new(
        notifications::RuleTexts,
    ));
    app.on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
        Box::pin(async move {
            store::forget_record(ctx.tx, args.record_type.as_str(), args.record.record_id).await
        })
    });
    app.openapi_tag(
        http::TAG,
        "What the AI knows: the rules people taught, where each one applies, their history and what was used on each record",
    )
    .routes(|_| http::router());
}

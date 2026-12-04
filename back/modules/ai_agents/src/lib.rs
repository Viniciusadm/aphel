mod agents;
mod autonomous;
mod conversation;
mod engine;
mod http;
mod model;
mod runner;
mod section;
mod store;
mod tools;

use std::sync::Arc;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, DEFAULT_PRIORITY, Manifest, Migration, Module};
use aphel_kernel::records::{RecordPurged, RecordSaved};
use aphel_sdk::ai::{AiTask, AiTier};
use aphel_sdk::ai_agents::KEY;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

const USE_KEY: &str = "ai_agents.use";
const MANAGE_KEY: &str = "ai_agents.manage";
pub(crate) const USE: Permission = Permission::from_static(USE_KEY);
pub(crate) const MANAGE: Permission = Permission::from_static(MANAGE_KEY);
pub(crate) const ASSIST_TASK: &str = "ai_agents.assist";
pub(crate) const CONVERSE_TASK: &str = "ai_agents.converse";
pub(crate) const AUTONOMOUS_TASK: &str = "ai_agents.autonomous";

pub struct AiAgentsModule;

impl Module for AiAgentsModule {
    fn manifest(&self) -> Manifest {
        let mut manifest = Manifest::new(KEY, "AI agents", APHEL_VERSION)
            .description(
                "AI agents that help people with a record: they read its context, use the tools the organization allows and suggest a summary, a reply, missing information and next steps; every run is kept step by step",
            )
            .depends_on("ai", "*")
            .owned_tables(&["ai_agents", "ai_agent_runs", "ai_agent_run_steps"])
            .migration(Migration::new(
                1,
                "create AI agents and their runs",
                include_str!("../migrations/0001_create_ai_agents.sql"),
            ))
            .migration(Migration::new(
                2,
                "add the autonomous mode to AI agents",
                include_str!("../migrations/0002_add_autonomous_mode.sql"),
            ))
            .migration(Migration::new(
                3,
                "choose which agent actions need approval",
                include_str!("../migrations/0003_approval_scope.sql"),
            ));
        manifest.base = manifest
            .base
            .permission(USE_KEY, "Usar o copiloto de IA nos registros")
            .permission(MANAGE_KEY, "Configurar os agentes de IA");
        manifest
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(60, |pool, registry| {
                Arc::new(section::AgentsSection::new(pool.clone(), registry.clone()))
            }),
        ));
        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(Arc::new(
            section::AgentReferences,
        ));
        app.contribute(Arc::new(AiTask::new(
            ASSIST_TASK,
            AiTier::Strong,
            "Copiloto nos registros",
            "Record copilot",
        )));
        app.contribute(Arc::new(AiTask::new(
            CONVERSE_TASK,
            AiTier::Strong,
            "Conversa com clientes",
            "Customer conversations",
        )));
        app.contribute(Arc::new(AiTask::new(
            AUTONOMOUS_TASK,
            AiTier::Strong,
            "Agentes no modo autônomo",
            "Agents in autonomous mode",
        )));
        app.contribute::<dyn aphel_sdk::approvals::ApprovalMomentSource>(Arc::new(
            autonomous::Moments,
        ));
        app.job(|_| Arc::new(autonomous::Start));
        app.consumer(|_| autonomous::consumer());
        app.on(RecordSaved, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(autonomous::after_save(ctx, args))
        });
        app.provide::<dyn aphel_sdk::ai_agents::AgentConversations>(Arc::new(
            conversation::Conversations,
        ));
        app.permission(PermissionDefinition::administrative(USE))
            .grant_to(["admin", "manager", "member"]);
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin"]);
        app.on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(async move {
                store::forget_record(ctx.tx, args.record_type.as_str(), args.record.record_id).await
            })
        });
        app.openapi_tag(
            http::TAG,
            "AI agents: the copilot on records, its runs step by step and the agents the organization sets up",
        )
        .routes(|_| http::router());
        Ok(())
    }
}

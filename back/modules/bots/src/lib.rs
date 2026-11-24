mod engine;
mod flows;
mod http;
mod model;
mod router;
mod runtime;
mod section;
mod store;

use std::sync::Arc;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Migration, Module};
use aphel_sdk::messaging::ConversationRouter;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub(crate) const KEY: &str = "bots";
pub(crate) const HANDLER: &str = "bots";
pub(crate) const BOT_ACTOR: &str = "bot";
const READ_KEY: &str = "bots.read";
const MANAGE_KEY: &str = "bots.manage";
pub(crate) const READ: Permission = Permission::from_static(READ_KEY);
pub(crate) const MANAGE: Permission = Permission::from_static(MANAGE_KEY);

pub struct BotsModule;

impl Module for BotsModule {
    fn manifest(&self) -> Manifest {
        let mut manifest = Manifest::new(KEY, "Bots", APHEL_VERSION)
            .description(
                "Chat bots on the messaging channels: a menu chosen by the contact's profile, answers, a conversation with an AI agent and passing to a person with the ticket already open",
            )
            .depends_on("messaging", "*")
            .optional("ai_agents")
            .optional("tickets")
            .owned_tables(&["bot_flows", "bot_sessions", "bot_session_steps"])
            .migration(Migration::new(
                1,
                "create bot flows and sessions",
                include_str!("../migrations/0001_create_bots.sql"),
            ));
        manifest.base = manifest
            .base
            .permission(READ_KEY, "Ver o que o bot fez nas conversas")
            .permission(MANAGE_KEY, "Configurar os bots");
        manifest
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(80, |pool, _| {
                std::sync::Arc::new(section::FlowsSection::new(pool.clone()))
            }),
        ));
        app.contribute::<dyn ConversationRouter>(Arc::new(router::Router));
        app.consumer(|env| runtime::Consumer::shared(env.clone()));
        app.job(|env| Arc::new(runtime::Expire::new(env.clone())))
            .schedule(runtime::expire_schedule());
        app.permission(PermissionDefinition::administrative(READ))
            .grant_to(["admin", "manager", "member"]);
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin"]);
        app.openapi_tag(
            http::TAG,
            "Bots: flows on the messaging channels and what they did in each conversation",
        )
        .routes(|_| http::router());
        Ok(())
    }
}

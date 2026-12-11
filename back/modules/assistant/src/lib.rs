mod bot;
mod chat;
mod http;
mod link;
mod store;
mod telegram;
mod texts;
mod tools;
mod values;

use std::sync::Arc;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Migration, Module, SettingField, SettingKind};
use aphel_sdk::ai::{AiTask, AiTier};
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub(crate) const KEY: &str = "assistant";
pub(crate) const ACTOR: &str = "assistant";
pub(crate) const TASK: &str = "assistant.chat";
pub(crate) const SETTING_INSTRUCTIONS: &str = "instructions";
pub(crate) const WEBHOOK_PATH: &str = "/public/assistant/telegram";
const USE_KEY: &str = "assistant.use";
const MANAGE_KEY: &str = "assistant.manage";
pub(crate) const USE: Permission = Permission::from_static(USE_KEY);
pub(crate) const MANAGE: Permission = Permission::from_static(MANAGE_KEY);

pub struct AssistantModule;

impl Module for AssistantModule {
    fn manifest(&self) -> Manifest {
        let mut manifest = Manifest::new(KEY, "Assistente", APHEL_VERSION)
            .description(
                "An AI assistant for the organization's members on an internal Telegram bot: they link their Telegram account and look up or change Aphel data in plain language, with their own permissions and a confirmation before every change. It is separate from the customer channels of the inbox",
            )
            .depends_on("ai", "*")
            .owned_tables(&[
                "assistant_telegram",
                "assistant_links",
                "assistant_link_codes",
                "assistant_messages",
                "assistant_pending",
            ])
            .setting(
                SettingField::new(
                    SETTING_INSTRUCTIONS,
                    "Instruções para o assistente",
                    SettingKind::LongText,
                )
                .help("O que o assistente deve saber sobre a organização e o jeito de trabalhar: o que significam os campos, como a equipe chama as coisas. Vai junto de toda conversa"),
            )
            .migration(Migration::new(
                1,
                "create the assistant bot, links, codes, messages and pending changes",
                include_str!("../migrations/0001_create_assistant.sql"),
            ));
        manifest.base = manifest
            .base
            .permission(USE_KEY, "Usar o assistente pelo Telegram")
            .permission(MANAGE_KEY, "Configurar o assistente");
        manifest
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute(Arc::new(AiTask::new(
            TASK,
            AiTier::Strong,
            "Assistente da equipe",
            "Team assistant",
        )));
        app.job(|env| chat::UpdateJob::shared(env.clone()));
        app.permission(PermissionDefinition::administrative(USE))
            .grant_to(["admin"]);
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin"]);
        app.openapi_tag(
            http::TAG,
            "Assistant: members link their Telegram accounts and use Aphel through an AI assistant",
        )
        .routes(|_| http::router())
        .public_routes(|_| http::public_router());
        Ok(())
    }
}

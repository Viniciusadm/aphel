pub(crate) mod access;
mod cli;
mod handling;
mod opt_out_http;
mod opt_out_store;
mod opt_outs;
use aphel_contract_automation::AutomationBuilder;
use aphel_sdk::platform::database::Db;
pub(crate) mod actor;
pub(crate) mod ai_context;
pub(crate) mod automation;
pub(crate) mod channel_routes;
pub(crate) mod channels;
pub(crate) mod errors;
pub(crate) mod exposed_operations;
pub(crate) mod inbound;
pub(crate) mod inbox_routes;
pub(crate) mod intake;
pub(crate) mod jobs;
pub(crate) mod links;
pub(crate) mod media;
pub(crate) mod model;
pub(crate) mod notices;
pub(crate) mod notifications;
pub(crate) mod outbound;
pub(crate) mod outbound_action;
pub(crate) mod sending;
pub(crate) mod store;
use store::reference_cleanup;
pub(crate) mod text;
pub(crate) mod transfer;
pub(crate) mod triggers;
pub(crate) mod webhook_http;

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, Manifest, Migration, Module, ModuleCtx, SettingField, SettingKind, module_settings,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{AccessScope, Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub(crate) const KEY: &str = "messaging";
pub(crate) const TAG: &str = "messaging";
pub(crate) const VIEW: Permission = Permission::from_static("messaging.view");
pub(crate) const REPLY: Permission = Permission::from_static("messaging.reply");
pub(crate) const MANAGE_CHANNELS: Permission = Permission::from_static("messaging.manage_channels");

pub(crate) use aphel_sdk::messaging::{CONVERSATION_TRANSFERRED, MESSAGE_RECEIVED, MESSAGE_SENT};
pub(crate) const MESSAGE_FAILED: &str = "message.failed";
pub(crate) const MESSAGE_STATUS_CHANGED: &str = "message.status_changed";
pub(crate) const CONVERSATION_ASSIGNED: &str = "conversation.assigned";
pub(crate) const CONVERSATION_STATUS_CHANGED: &str = "conversation.status_changed";
pub(crate) const CONVERSATION_LINKED: &str = "conversation.linked";
pub(crate) const CHANNEL_CREATED: &str = "messaging_channel.created";
pub(crate) const CHANNEL_UPDATED: &str = "messaging_channel.updated";
pub(crate) const CHANNEL_DELETED: &str = "messaging_channel.deleted";

pub(crate) const SETTING_CREATE_CONTACTS: &str = "create_unknown_contacts";
pub(crate) const SETTING_ACTING_USER: &str = "acting_user_email";

pub(crate) fn job_kind(kind: &str) -> String {
    format!("{KEY}.{kind}")
}

pub(crate) fn job_unique_key(key: &str) -> String {
    format!("{KEY}.{key}")
}

pub(crate) async fn settings(ctx: &Ctx<'_>) -> Result<Value, AppError> {
    module_settings(ctx.pool(), KEY).await
}

pub(crate) fn user_uuid(scope: &AccessScope) -> Result<Uuid, AppError> {
    Uuid::parse_str(scope.user_id().as_str()).map_err(|error| AppError::Internal(error.to_string()))
}

pub(crate) fn can(scope: &AccessScope, permission: &Permission) -> bool {
    scope.scope_for(permission).is_some()
}

pub(crate) fn error_code(error: &AppError) -> &'static str {
    match error {
        AppError::Coded { code, .. }
        | AppError::CodedFields { code, .. }
        | AppError::CodedDetails { code, .. } => code,
        AppError::Configuration(_) => "configuration_error",
        AppError::Conflict(_) => "conflict",
        AppError::Forbidden(_) => "forbidden",
        AppError::NotFound(_) => "not_found",
        AppError::RateLimited(_) => "rate_limited",
        AppError::Unauthorized(_) => "unauthorized",
        AppError::Validation(_) | AppError::InvalidFields { .. } => "validation_error",
        AppError::Persistence(_) | AppError::Internal(_) => "internal_error",
    }
}

pub struct MessagingModule;

#[async_trait]
impl Module for MessagingModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Messaging channels", APHEL_VERSION)
            .description(
                "Shared inbox for WhatsApp Cloud API and email (IMAP/SMTP), with conversations on the contact timeline",
            )
            .depends_on(aphel_sdk::people::KEY, "*")
            .optional(aphel_sdk::deals::KEY)
            .optional("tasks")
            .optional("notifications")
            .setting(
                SettingField::new(
                    SETTING_CREATE_CONTACTS,
                    "Criar contato para remetente desconhecido",
                    SettingKind::Boolean,
                )
                .help("Quando ligado, mensagens de telefones ou e-mails sem contato criam o contato automaticamente; desligado, a conversa fica sem vínculo até alguém vincular")
                .default_value(json!(false)),
            )
            .setting(
                SettingField::new(
                    SETTING_ACTING_USER,
                    "Usuário de execução",
                    SettingKind::Email,
                )
                .help("E-mail do usuário em nome de quem os webhooks e a leitura de e-mails buscam e criam contatos e registram mensagens, quando o canal não define um. Vazio: quem criou o canal"),
            )
            .setting(
                SettingField::new(
                    media::SETTING_TRANSCRIBE,
                    "Transcrever áudios recebidos",
                    SettingKind::Boolean,
                )
                .help("Usa a camada de IA (tarefa de transcrição) para transformar áudios dos clientes em texto")
                .default_value(json!(true)),
            )
            .setting(
                SettingField::new(
                    media::SETTING_KEEP_AUDIO,
                    "Guardar o áudio depois de transcrito",
                    SettingKind::Boolean,
                )
                .help("Desligado, o arquivo de áudio é apagado assim que a transcrição dá certo; fica só o texto")
                .default_value(json!(false)),
            )
                        .owned_tables(&["messaging_ingest_locks", "messaging_message_html", "communication_opt_outs", "messaging_channel_teams", "messaging_transfers"])
            .migration(Migration::new(
                1,
                "create messaging channels, conversations and messages",
                include_str!("../migrations/0001_messaging.sql"),
            ))
            .migration(Migration::new(2, "create communication opt outs", include_str!("../migrations/2830_create_communication_opt_outs.sql")))
            .migration(Migration::new(
                3,
                "conversation links, attachments and structured content",
                include_str!("../migrations/0003_links_attachments_content.sql"),
            ))
            .migration(Migration::new(
                4,
                "automatic handler of a conversation",
                include_str!("../migrations/0004_conversation_handler.sql"),
            ))
            .migration(Migration::new(
                5,
                "per channel lock for inbound messages",
                include_str!("../migrations/0005_ingest_locks.sql"),
            ))
            .migration(Migration::new(
                6,
                "service that sent a message",
                include_str!("../migrations/0006_message_service.sql"),
            ))
            .migration(Migration::new(
                7,
                "formatted version of received messages",
                include_str!("../migrations/0007_message_html.sql"),
            ))
            .migration(Migration::new(
                8,
                "teams of each channel and transfers between channels",
                include_str!("../migrations/0008_channel_teams.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute::<dyn aphel_kernel::modules::ModuleCommand>(std::sync::Arc::new(
            cli::MessagingCli,
        ));
        reference_cleanup::register(app);
        app.contract(aphel_sdk::messaging::DESCRIPTOR);
        app.provide::<dyn aphel_sdk::messaging::ConversationLinks>(std::sync::Arc::new(
            links::Links,
        ));
        app.provide::<dyn aphel_sdk::messaging::ConversationHandling>(std::sync::Arc::new(
            handling::Handling,
        ));
        app.provide::<dyn aphel_sdk::messaging::RecordReplies>(std::sync::Arc::new(
            handling::Handling,
        ));
        app.contribute::<dyn aphel_sdk::ai::AiContextSource>(std::sync::Arc::new(
            ai_context::LinkedConversation,
        ));
        app.contribute::<dyn aphel_sdk::notifications::NotificationSource>(std::sync::Arc::new(
            notifications::ConversationNotifications,
        ));
        app.contribute::<dyn aphel_sdk::privacy::PrivacySource>(std::sync::Arc::new(
            store::privacy::MessagingPrivacy,
        ));
        app.contribute::<dyn aphel_sdk::notifications::NotificationTexts>(std::sync::Arc::new(
            notifications::ConversationNotificationTexts,
        ));
        app.contribute::<dyn aphel_sdk::points::RecordTeamAccess>(std::sync::Arc::new(
            store::access::MailboxTeams,
        ));
        app.contribute::<dyn aphel_sdk::timeline::TimelineEventExtension>(std::sync::Arc::new(
            store::access::ConversationTimeline,
        ));
        for kind in [
            notifications::NEW_MESSAGE,
            notifications::ASSIGNED,
            notifications::TRANSFERRED,
        ] {
            app.contribute(std::sync::Arc::new(
                aphel_sdk::notifications::NotificationKindDefinition::new(kind).push_by_default(),
            ));
        }
        app.contribute::<dyn aphel_sdk::platform::application::files::FileReferenceSource>(
            std::sync::Arc::new(AttachmentFiles),
        );
        app.contribute::<dyn aphel_sdk::notifications::NotificationMessenger>(std::sync::Arc::new(
            notices::StaffNotices,
        ));
        app.openapi_tag(opt_out_http::TAG, "Communication opt-outs")
            .routes(|_| opt_out_http::router());
        app.contribute::<dyn aphel_sdk::platform::application::mail::MailRecipientPolicy>(
            std::sync::Arc::new(RecipientPolicy),
        );
        app.openapi_tag(
            TAG,
            "Shared inbox for the channels contributed by modules and plugins",
        )
        .routes(|_| {
            channel_routes::router()
                .merge(inbox_routes::router())
                .merge(transfer::router())
        })
        .public_routes(|_| webhook_http::router())
        .triggers(triggers::messaging_triggers())
        .action(std::sync::Arc::new(automation::SendMessage))
        .action(std::sync::Arc::new(outbound_action::SendToPhone))
        .worker(jobs::messaging_worker);
        app.permission(PermissionDefinition::record(VIEW));
        app.permission(PermissionDefinition::record(REPLY));
        app.permission(PermissionDefinition::administrative(MANAGE_CHANNELS));
        exposed_operations::register(app);
        Ok(())
    }

    async fn export_data(&self, ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        let channels = store::list_channels(ctx.pool).await?;
        Ok(json!({
            "credentials": channels
                .iter()
                .map(|channel| json!({
                    "channel_id": channel.id,
                    "secrets": aphel_sdk::messaging::compiled_channel_provider(channel.kind.as_str()).map(|provider| provider.secret_names()).unwrap_or_default(),
                    "note": "credentials are encrypted and never exported",
                }))
                .collect::<Vec<Value>>()
        }))
    }

    async fn purge_data(&self, ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        let channels = store::list_channels(ctx.pool).await?;
        let state = aphel_sdk::runtime()?;
        let ctx = state.ctx(ctx.scope).await?;
        for channel in channels {
            channels::remove_credentials(&ctx, tx, &channel).await?;
        }
        Ok(())
    }
}

struct AttachmentFiles;

impl aphel_sdk::platform::application::files::FileReferenceSource for AttachmentFiles {
    fn file_columns(&self) -> Vec<aphel_sdk::platform::application::files::FileReferenceColumn> {
        vec![
            aphel_sdk::platform::application::files::FileReferenceColumn::new(
                "messaging_attachments",
                "file_id",
            ),
        ]
    }
}

struct RecipientPolicy;
#[async_trait]
impl aphel_sdk::platform::application::mail::MailRecipientPolicy for RecipientPolicy {
    async fn check(&self, pool: &Db, address: &str, purpose: &str) -> Result<(), AppError> {
        let purpose = opt_outs::Purpose::parse(purpose).unwrap_or(opt_outs::Purpose::Transactional);
        if opt_out_store::opted_out(pool, address, purpose).await? {
            return Err(opt_outs::opted_out_error(address));
        }
        Ok(())
    }
}

pub mod runtime_channel;
pub mod text;

pub const CHANNEL_POINT: &str = "messaging.channel";
use crate::AppError;
use crate::party::ContactPointKind;
pub use aphel_contract_messaging::*;
use aphel_kernel::errors::FieldViolation;
use async_trait::async_trait;
use serde_json::Value;
pub struct ValidatedConfig {
    pub config: Value,
    pub violations: Vec<FieldViolation>,
}

pub const WEBHOOK_UNSUPPORTED: &str = "messaging_webhook_unsupported";

pub struct WebhookRequest<'a> {
    pub headers: &'a std::collections::BTreeMap<String, String>,
    pub body: &'a [u8],
}

#[derive(Debug, Default)]
pub struct WebhookBatch {
    pub messages: Vec<InboundMessage>,
    pub statuses: Vec<StatusUpdate>,
}

pub fn channel_webhook_url(public_base_url: &str, channel_id: uuid::Uuid) -> String {
    format!(
        "{}/api/v1/public/messaging/channels/{channel_id}/webhook",
        public_base_url.trim_end_matches('/')
    )
}

#[async_trait]
pub trait MessagingChannel: Send + Sync {
    fn definition(&self) -> ChannelDefinition;
    fn key(&self) -> &'static str;
    fn contact_kind(&self) -> ContactPointKind;
    fn uses_references(&self) -> bool;
    fn family(&self) -> Option<String> {
        None
    }
    fn rules(&self) -> Option<FamilyRules> {
        self.family().as_deref().and_then(family_rules)
    }
    fn reply_window(&self) -> Option<ReplyWindow> {
        self.rules().and_then(|rules| rules.reply_window)
    }
    fn start_link(&self, config: &Value, code: &str) -> Option<String> {
        start_link_from(self.definition().start_link.as_deref()?, config, code)
    }
    fn secret_names(&self) -> Vec<&'static str>;
    fn required_secrets(&self) -> Vec<&'static str>;
    fn validate_config(&self, config: &Value) -> ValidatedConfig;
    fn max_body_chars(&self) -> usize;
    fn address(&self, config: &Value) -> String;
    async fn test(
        &self,
        ctx: &crate::Ctx<'_>,
        context: &ChannelContext<'_>,
    ) -> Result<String, ChannelError>;
    async fn send(
        &self,
        ctx: &crate::Ctx<'_>,
        context: &ChannelContext<'_>,
        message: &OutgoingMessage,
    ) -> Result<SentMessage, ChannelError>;
    async fn fetch(
        &self,
        _ctx: &crate::Ctx<'_>,
        _context: &ChannelContext<'_>,
        state: FetchState,
        _limit: usize,
    ) -> Result<FetchBatch, ChannelError> {
        Ok(FetchBatch {
            state,
            messages: Vec::new(),
        })
    }
    fn polls(&self) -> bool {
        false
    }
    async fn fetch_media(
        &self,
        _ctx: &crate::Ctx<'_>,
        _context: &ChannelContext<'_>,
        _media_ref: &str,
    ) -> Result<FetchedMedia, ChannelError> {
        Err(ChannelError::permanent(
            "messaging_media_unsupported",
            "this channel cannot download media",
        ))
    }
    fn webhook_url(&self, _public_base_url: &str, _channel_id: uuid::Uuid) -> Option<String> {
        None
    }
    fn source(&self) -> Option<String> {
        None
    }
    fn verify_webhook(
        &self,
        _context: &ChannelContext<'_>,
        _query: &std::collections::BTreeMap<String, String>,
    ) -> Result<String, ChannelError> {
        Err(ChannelError::permanent(
            WEBHOOK_UNSUPPORTED,
            "this channel does not receive webhooks",
        ))
    }
    fn read_webhook(
        &self,
        _context: &ChannelContext<'_>,
        _request: &WebhookRequest<'_>,
    ) -> Result<WebhookBatch, ChannelError> {
        Err(ChannelError::permanent(
            WEBHOOK_UNSUPPORTED,
            "this channel does not receive webhooks",
        ))
    }
}

#[derive(Debug, Clone)]
pub struct FetchedMedia {
    pub mime_type: String,
    pub filename: Option<String>,
    pub bytes: Vec<u8>,
}

fn runtime_channels() -> Vec<std::sync::Arc<dyn MessagingChannel>> {
    aphel_kernel::modules::app()
        .runtime_contributions(CHANNEL_POINT)
        .into_iter()
        .filter_map(runtime_channel::RuntimeChannel::of)
        .map(|channel| std::sync::Arc::new(channel) as std::sync::Arc<dyn MessagingChannel>)
        .collect()
}

pub fn channel_providers() -> Vec<std::sync::Arc<dyn MessagingChannel>> {
    let mut providers = aphel_kernel::modules::app().contributions::<dyn MessagingChannel>();
    providers.extend(runtime_channels());
    providers
}

pub fn channel_provider(key: &str) -> Result<std::sync::Arc<dyn MessagingChannel>, AppError> {
    channel_providers()
        .into_iter()
        .find(|provider| provider.key() == key)
        .ok_or_else(|| {
            AppError::conflict_code(
                "messaging_provider_unavailable",
                format!("messaging provider {key} is unavailable"),
            )
        })
}
pub fn compiled_channel_provider(key: &str) -> Option<std::sync::Arc<dyn MessagingChannel>> {
    aphel_kernel::modules::app()
        .all_contributions::<dyn MessagingChannel>()
        .into_iter()
        .map(|(_, provider)| provider)
        .chain(runtime_channels())
        .find(|provider| provider.key() == key)
}

pub mod mentions;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SentReply {
    pub body: String,
    pub at: chrono::DateTime<chrono::Utc>,
}

#[async_trait]
pub trait RecordReplies: Send + Sync {
    async fn delivered_to(
        &self,
        ctx: &crate::Ctx<'_>,
        record: &aphel_kernel::application::shared::RecordRef,
        contact_id: uuid::Uuid,
        since: chrono::DateTime<chrono::Utc>,
    ) -> Result<Vec<SentReply>, AppError>;
}

pub fn record_replies(
    services: &aphel_kernel::modules::Services,
) -> Option<std::sync::Arc<dyn RecordReplies>> {
    services.get::<dyn RecordReplies>()
}

pub const MESSAGE_RECEIVED: &str = "message.received";
pub const MESSAGE_SENT: &str = "message.sent";

#[async_trait]
pub trait ConversationLinks: Send + Sync {
    async fn link(
        &self,
        ctx: &crate::Ctx<'_>,
        conversation_id: uuid::Uuid,
        record: &aphel_kernel::application::shared::RecordRef,
    ) -> Result<bool, AppError>;
}

pub fn conversation_links(
    services: &aphel_kernel::modules::Services,
) -> Option<std::sync::Arc<dyn ConversationLinks>> {
    services.get::<dyn ConversationLinks>()
}

pub const BULK_MESSAGE_TYPE: &str = "bulk_email";

pub const AUTOMATIC_MESSAGE_TYPES: [&str; 2] = ["auto_reply", "bounce"];

pub fn is_automatic_message(message_type: &str) -> bool {
    AUTOMATIC_MESSAGE_TYPES.contains(&message_type)
}

pub const HANDLER_KEY: &str = "handler";
pub const CONVERSATION_RELEASED: &str = "conversation.released";

pub struct RoutingRequest<'a> {
    pub conversation_id: uuid::Uuid,
    pub channel_id: uuid::Uuid,
    pub channel_kind: &'a str,
    pub links: &'a [aphel_kernel::application::shared::RecordRef],
    pub reopened: bool,
    pub new_conversation: bool,
}

#[async_trait]
pub trait ConversationRouter: Send + Sync {
    fn key(&self) -> &'static str;

    async fn claims(
        &self,
        ctx: &crate::Ctx<'_>,
        request: &RoutingRequest<'_>,
    ) -> Result<bool, AppError>;
}

pub fn conversation_routers(ctx: &crate::Ctx<'_>) -> Vec<std::sync::Arc<dyn ConversationRouter>> {
    ctx.app().contributions::<dyn ConversationRouter>()
}

pub fn start_link_from(template: &str, config: &Value, code: &str) -> Option<String> {
    let mut link = String::with_capacity(template.len() + code.len());
    let mut rest = template;
    while let Some(start) = rest.find('{') {
        let end = start + rest[start..].find('}')?;
        link.push_str(&rest[..start]);
        let key = &rest[start + 1..end];
        let value = match key {
            "code" => code,
            _ => config
                .get(key)
                .and_then(Value::as_str)
                .map(|value| value.trim().trim_start_matches('@'))
                .filter(|value| !value.is_empty())?,
        };
        link.push_str(value);
        rest = &rest[end + 1..];
    }
    link.push_str(rest);
    Some(link)
}

pub struct PeerRequest<'a> {
    pub channel_id: uuid::Uuid,
    pub channel_kind: &'a str,
    pub peer: &'a str,
    pub body: &'a str,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PeerClaim {
    pub user_id: String,
}

#[async_trait]
pub trait PeerHandler: Send + Sync {
    fn key(&self) -> &'static str;

    async fn claims(
        &self,
        ctx: &crate::Ctx<'_>,
        request: &PeerRequest<'_>,
    ) -> Result<Option<PeerClaim>, AppError>;
}

pub fn peer_handlers(ctx: &crate::Ctx<'_>) -> Vec<std::sync::Arc<dyn PeerHandler>> {
    ctx.app().contributions::<dyn PeerHandler>()
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SenderRules {
    pub blocked: Vec<String>,
    pub allowed: Vec<String>,
}

impl SenderRules {
    pub fn blocks(&self, sender: &str) -> bool {
        let sender = sender.trim().to_lowercase();
        let rank = |patterns: &[String]| {
            patterns
                .iter()
                .filter(|pattern| sender_matches(&sender, pattern))
                .map(String::len)
                .max()
        };
        match (rank(&self.blocked), rank(&self.allowed)) {
            (Some(blocked), Some(allowed)) => blocked > allowed,
            (Some(_), None) => true,
            _ => false,
        }
    }
}

pub fn sender_matches(sender: &str, pattern: &str) -> bool {
    match pattern.strip_prefix('@') {
        Some(domain) => sender
            .rsplit_once('@')
            .is_some_and(|(_, host)| host == domain),
        None => sender == pattern,
    }
}

#[async_trait]
pub trait BlockedSenders: Send + Sync {
    async fn rules(&self, ctx: &crate::Ctx<'_>) -> Result<SenderRules, AppError>;
}

pub async fn sender_rules(ctx: &crate::Ctx<'_>) -> SenderRules {
    let mut rules = SenderRules::default();
    for source in ctx.app().contributions::<dyn BlockedSenders>() {
        match source.rules(ctx).await {
            Ok(found) => {
                rules.blocked.extend(found.blocked);
                rules.allowed.extend(found.allowed);
            }
            Err(error) => tracing::warn!(%error, "blocked sender rules unavailable"),
        }
    }
    for pattern in rules.blocked.iter_mut().chain(rules.allowed.iter_mut()) {
        *pattern = pattern.trim().to_lowercase();
    }
    rules
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TranscriptLine {
    pub inbound: bool,
    pub body: String,
    pub option_id: Option<String>,
    pub at: chrono::DateTime<chrono::Utc>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ConversationFile {
    pub file_id: uuid::Uuid,
    pub name: String,
    pub mime_type: String,
    pub size: Option<u64>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ConversationInfo {
    pub id: uuid::Uuid,
    pub channel_id: uuid::Uuid,
    pub channel_kind: String,
    pub peer_name: Option<String>,
    pub handler: Option<String>,
    pub links: Vec<aphel_kernel::application::shared::RecordRef>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ChannelInfo {
    pub id: uuid::Uuid,
    pub kind: String,
    pub name: String,
    pub is_active: bool,
}

#[async_trait]
pub trait ConversationHandling: Send + Sync {
    async fn channels(&self, _ctx: &crate::Ctx<'_>) -> Result<Vec<ChannelInfo>, AppError> {
        Ok(Vec::new())
    }

    async fn start_link(
        &self,
        _ctx: &crate::Ctx<'_>,
        _channel_id: uuid::Uuid,
        _code: &str,
    ) -> Result<Option<String>, AppError> {
        Ok(None)
    }

    async fn conversation(
        &self,
        ctx: &crate::Ctx<'_>,
        conversation_id: uuid::Uuid,
    ) -> Result<Option<ConversationInfo>, AppError>;

    async fn transcript(
        &self,
        ctx: &crate::Ctx<'_>,
        conversation_id: uuid::Uuid,
        limit: u32,
    ) -> Result<Vec<TranscriptLine>, AppError>;

    async fn inbound_files(
        &self,
        _ctx: &crate::Ctx<'_>,
        _conversation_id: uuid::Uuid,
    ) -> Result<Vec<ConversationFile>, AppError> {
        Ok(Vec::new())
    }

    async fn release(
        &self,
        ctx: &crate::Ctx<'_>,
        conversation_id: uuid::Uuid,
        handler: &str,
        resolve: bool,
    ) -> Result<bool, AppError>;
}

pub fn conversation_handling(
    services: &aphel_kernel::modules::Services,
) -> Option<std::sync::Arc<dyn ConversationHandling>> {
    services.get::<dyn ConversationHandling>()
}

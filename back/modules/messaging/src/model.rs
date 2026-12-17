use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;
use uuid::Uuid;

use crate::channels::ChannelKind;

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
pub(crate) struct ChannelNotices {
    pub(crate) enabled: bool,
    #[serde(default)]
    #[schema(example = "aviso_equipe")]
    pub(crate) template_name: Option<String>,
    #[serde(default)]
    #[schema(example = "pt_BR")]
    pub(crate) template_language: Option<String>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
pub(crate) struct ChannelRequest {
    #[schema(example = "whatsapp")]
    pub(crate) kind: Option<ChannelKind>,
    #[schema(example = "Sales WhatsApp")]
    pub(crate) name: String,
    #[serde(default)]
    pub(crate) is_active: Option<bool>,
    #[serde(default)]
    #[schema(value_type = Option<String>)]
    pub(crate) acting_user_id: Option<Uuid>,
    #[schema(value_type = Object)]
    pub(crate) config: Value,
    #[serde(default)]
    pub(crate) secrets: BTreeMap<String, String>,
    #[serde(default)]
    pub(crate) clear_secrets: Vec<String>,
    #[serde(default)]
    pub(crate) notices: Option<ChannelNotices>,
    #[serde(default)]
    #[schema(value_type = Option<Vec<String>>)]
    pub(crate) team_ids: Option<Vec<Uuid>>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ChannelResponse {
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    pub(crate) kind: ChannelKind,
    pub(crate) name: String,
    pub(crate) address: String,
    pub(crate) is_active: bool,
    #[schema(example = "active")]
    pub(crate) status: String,
    pub(crate) last_error: Option<String>,
    pub(crate) last_checked_at: Option<String>,
    pub(crate) last_polled_at: Option<String>,
    #[schema(value_type = Option<String>)]
    pub(crate) acting_user_id: Option<Uuid>,
    #[schema(value_type = String)]
    pub(crate) created_by: Uuid,
    #[schema(value_type = Option<Object>)]
    pub(crate) config: Option<Value>,
    pub(crate) secrets: Option<BTreeMap<String, bool>>,
    pub(crate) webhook_url: Option<String>,
    pub(crate) notices: ChannelNotices,
    #[schema(value_type = Vec<String>)]
    pub(crate) team_ids: Vec<Uuid>,
    pub(crate) created_at: String,
    pub(crate) updated_at: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ChannelTestResult {
    pub(crate) ok: bool,
    pub(crate) detail: Option<String>,
    pub(crate) error_code: Option<String>,
    pub(crate) message: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ConversationStatus {
    Open,
    Pending,
    Resolved,
}

impl ConversationStatus {
    pub(crate) fn as_str(&self) -> &'static str {
        match self {
            Self::Open => "open",
            Self::Pending => "pending",
            Self::Resolved => "resolved",
        }
    }

    pub(crate) fn parse(value: &str) -> Option<Self> {
        match value {
            "open" => Some(Self::Open),
            "pending" => Some(Self::Pending),
            "resolved" => Some(Self::Resolved),
            _ => None,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct LinkedRecord {
    #[schema(example = "people.person")]
    pub(crate) record_type: String,
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    pub title: Option<String>,
    pub(crate) accessible: bool,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ConversationChannel {
    pub(crate) available: bool,
    pub(crate) uses_references: bool,
    pub(crate) max_body_chars: usize,
    pub(crate) reply_window_seconds: Option<i64>,
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) kind: ChannelKind,
    pub(crate) address: String,
    pub(crate) is_active: bool,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ConversationSummary {
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    pub(crate) channel: ConversationChannel,
    pub(crate) peer: String,
    pub(crate) peer_name: Option<String>,
    pub(crate) subject: Option<String>,
    pub(crate) status: ConversationStatus,
    #[schema(value_type = Option<String>)]
    pub(crate) assignee_user_id: Option<Uuid>,
    #[schema(example = "bots")]
    pub(crate) handler: Option<String>,
    pub(crate) unread_count: u32,
    pub(crate) last_message_at: String,
    pub(crate) last_message_preview: Option<String>,
    pub(crate) last_message_direction: Option<String>,
    pub(crate) links: Vec<LinkedRecord>,
    pub(crate) reply_window_ends_at: Option<String>,
    pub(crate) created_at: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, ToSchema)]
#[serde(rename_all = "snake_case")]
pub(crate) enum HtmlView {
    Designed,
    Simple,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ReceivingMailbox {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(value_type = String)]
    pub(crate) record_id: Uuid,
    #[schema(example = "Departamento Pessoal")]
    pub(crate) name: String,
    #[schema(example = "dp@example.com")]
    pub(crate) address: String,
    #[schema(value_type = String, example = "email")]
    pub(crate) kind: aphel_sdk::messaging::ChannelKind,
    #[schema(value_type = String)]
    pub(crate) conversation_id: Uuid,
    #[schema(value_type = String)]
    pub(crate) channel_id: Uuid,
    pub(crate) moved_to: Option<ChannelReference>,
    pub(crate) can_transfer: bool,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ChannelReference {
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    #[schema(example = "Departamento Pessoal")]
    pub(crate) name: String,
    #[schema(example = "dp@example.com")]
    pub(crate) address: String,
    #[schema(value_type = String, example = "email")]
    pub(crate) kind: ChannelKind,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct TransferRequest {
    #[schema(value_type = String)]
    pub(crate) channel_id: Uuid,
    #[serde(default)]
    #[schema(example = "Pedido de folha enviado ao e-mail do fiscal")]
    pub(crate) reason: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct TransferResult {
    pub(crate) channel: ChannelReference,
    pub(crate) visible: bool,
    pub(crate) undo_until: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct TransferInfo {
    pub(crate) received_in: ChannelReference,
    pub(crate) reason: Option<String>,
    #[schema(value_type = Option<String>)]
    pub(crate) moved_by: Option<Uuid>,
    pub(crate) moved_at: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct FormattedMessage {
    pub(crate) html: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct MessageItem {
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    #[schema(example = "in")]
    pub(crate) direction: String,
    pub(crate) sender: String,
    pub(crate) sender_name: Option<String>,
    pub(crate) subject: Option<String>,
    pub(crate) body: String,
    #[schema(example = 6)]
    pub(crate) quote_line: Option<u32>,
    pub(crate) html: Option<HtmlView>,
    #[schema(example = "text")]
    pub(crate) message_type: String,
    #[schema(example = "delivered")]
    pub(crate) status: String,
    pub(crate) error_code: Option<String>,
    pub(crate) error_message: Option<String>,
    #[schema(value_type = Option<String>)]
    pub(crate) sent_by_user_id: Option<Uuid>,
    #[schema(example = "bot")]
    pub(crate) sent_by_service: Option<String>,
    pub(crate) provider_timestamp: Option<String>,
    pub(crate) sent_at: Option<String>,
    pub(crate) delivered_at: Option<String>,
    pub(crate) read_at: Option<String>,
    pub(crate) created_at: String,
    pub(crate) option_id: Option<String>,
    #[schema(value_type = Option<Object>)]
    pub(crate) content: Option<Value>,
    pub(crate) attachments: Vec<AttachmentItem>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AttachmentItem {
    #[schema(value_type = String)]
    pub(crate) id: Uuid,
    #[schema(example = "audio")]
    pub(crate) kind: String,
    pub(crate) mime_type: Option<String>,
    pub(crate) filename: Option<String>,
    pub(crate) size: Option<u64>,
    #[schema(example = "stored")]
    pub(crate) status: String,
    pub(crate) downloadable: bool,
    pub(crate) transcript: Option<String>,
    #[schema(example = "done")]
    pub(crate) transcript_status: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ConversationDetail {
    pub(crate) conversation: ConversationSummary,
    pub(crate) messages: Vec<MessageItem>,
    pub(crate) total_messages: u64,
    pub(crate) transfer: Option<TransferInfo>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
pub(crate) struct ReplyRequest {
    #[serde(default)]
    pub(crate) body: String,
    #[serde(default)]
    #[schema(value_type = Option<Object>)]
    pub(crate) content: Option<aphel_sdk::messaging::OutgoingContent>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
pub(crate) struct AssignRequest {
    #[serde(default)]
    #[schema(value_type = Option<String>)]
    pub(crate) user_id: Option<Uuid>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
pub(crate) struct StatusRequest {
    pub(crate) status: ConversationStatus,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
pub(crate) struct LinkTarget {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(value_type = String)]
    pub(crate) record_id: Uuid,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct LinkRequest {
    pub(crate) links: Vec<LinkTarget>,
}

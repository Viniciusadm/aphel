use aphel_contract::{
    Contract, ContractDescriptor, ExtensionPoint, KeyEntry, KeyKind, contract, extension_point,
};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::{collections::BTreeMap, fmt};
use utoipa::ToSchema;
pub const CONTRACT: Contract = contract!("messaging", "1.1.0");
pub const CHANNEL: ExtensionPoint<ChannelDefinition> = extension_point!("messaging.channel");
pub const DESCRIPTOR: ContractDescriptor = ContractDescriptor {
    contract: CONTRACT,
    entries: &[KeyEntry::new(
        "messaging.channel",
        KeyKind::ExtensionPoint,
        "Transport, validation, threading and delivery policy supplied by channel owners",
    )],
};
#[derive(Debug, Clone, PartialEq, Eq, Serialize, ToSchema)]
#[serde(transparent)]
pub struct ChannelKind(String);
impl ChannelKind {
    pub fn as_str(&self) -> &str {
        &self.0
    }
    pub fn parse(value: &str) -> Option<Self> {
        (!value.is_empty()
            && value.len() <= 100
            && value
                .chars()
                .all(|character| character.is_ascii_alphanumeric() || "._-".contains(character)))
        .then(|| Self(value.to_owned()))
    }
}
impl<'de> Deserialize<'de> for ChannelKind {
    fn deserialize<D: serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let value = String::deserialize(deserializer)?;
        Self::parse(&value).ok_or_else(|| serde::de::Error::custom("invalid channel kind"))
    }
}
#[derive(Debug, Clone, Copy)]
pub struct ReplyWindow {
    pub seconds: i64,
    pub code: &'static str,
    pub message: &'static str,
}
#[derive(Clone, Default)]
pub struct ChannelCredentials(BTreeMap<String, String>);

impl fmt::Debug for ChannelCredentials {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_set().entries(self.0.keys()).finish()
    }
}

impl ChannelCredentials {
    pub fn get(&self, name: &str) -> Option<&str> {
        self.0
            .get(name)
            .map(String::as_str)
            .filter(|value| !value.is_empty())
    }

    pub fn require(&self, name: &str) -> Result<&str, ChannelError> {
        self.get(name).ok_or_else(|| {
            ChannelError::permanent(
                "messaging_channel_credentials_missing",
                format!("the channel credential {name} is not configured"),
            )
        })
    }

    pub fn insert(&mut self, name: &str, value: String) {
        self.0.insert(name.to_owned(), value);
    }

    pub fn to_map(&self) -> BTreeMap<String, String> {
        self.0.clone()
    }
}

#[derive(Debug, Clone)]
pub struct ChannelError {
    pub code: &'static str,
    pub message: String,
    pub permanent: bool,
}

impl ChannelError {
    pub fn permanent(code: &'static str, message: impl Into<String>) -> Self {
        Self {
            code,
            message: message.into(),
            permanent: true,
        }
    }

    pub fn transient(code: &'static str, message: impl Into<String>) -> Self {
        Self {
            code,
            message: message.into(),
            permanent: false,
        }
    }
}

impl fmt::Display for ChannelError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}", self.code, self.message)
    }
}

pub struct ChannelContext<'a> {
    pub channel_id: uuid::Uuid,
    pub config: &'a Value,
    pub credentials: &'a ChannelCredentials,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct OutgoingMessage {
    pub to: String,
    pub to_name: Option<String>,
    pub body: String,
    pub subject: Option<String>,
    pub message_id: String,
    pub in_reply_to: Option<String>,
    pub references: Vec<String>,
    #[serde(default)]
    pub content: OutgoingContent,
    #[serde(default)]
    pub media: Option<OutgoingMedia>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
pub struct ChoiceOption {
    pub id: String,
    pub title: String,
    #[serde(default)]
    pub description: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
pub struct ChoiceSection {
    #[serde(default)]
    pub title: Option<String>,
    pub options: Vec<ChoiceOption>,
}

#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize, ToSchema)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum OutgoingContent {
    #[default]
    Text,
    Media {
        kind: String,
        file_id: String,
        #[serde(default)]
        filename: Option<String>,
    },
    Buttons {
        options: Vec<ChoiceOption>,
    },
    List {
        button: String,
        sections: Vec<ChoiceSection>,
    },
    Template {
        name: String,
        language: String,
        #[serde(default)]
        parameters: Vec<String>,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        header: Option<TemplateHeader>,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
pub struct TemplateHeader {
    pub kind: String,
    pub file_id: String,
    #[serde(default)]
    pub filename: Option<String>,
}

impl OutgoingContent {
    pub fn kind(&self) -> &'static str {
        match self {
            Self::Text => "text",
            Self::Media { .. } => "media",
            Self::Buttons { .. } => "buttons",
            Self::List { .. } => "list",
            Self::Template { .. } => "template",
        }
    }
}

#[derive(Clone, Serialize, Deserialize)]
pub struct OutgoingMedia {
    pub kind: String,
    pub filename: String,
    pub mime_type: String,
    #[serde(with = "base64_bytes")]
    pub bytes: Vec<u8>,
    #[serde(default)]
    pub url: Option<String>,
}

impl fmt::Debug for OutgoingMedia {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("OutgoingMedia")
            .field("kind", &self.kind)
            .field("filename", &self.filename)
            .field("mime_type", &self.mime_type)
            .field("size", &self.bytes.len())
            .field("url", &self.url.is_some())
            .finish()
    }
}

mod base64_bytes {
    use base64::Engine;
    use base64::engine::general_purpose::STANDARD;
    use serde::{Deserialize, Deserializer, Serializer};

    pub fn serialize<S: Serializer>(bytes: &[u8], serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(&STANDARD.encode(bytes))
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(deserializer: D) -> Result<Vec<u8>, D::Error> {
        let text = String::deserialize(deserializer)?;
        STANDARD.decode(text).map_err(serde::de::Error::custom)
    }
}

pub const FAMILY_WHATSAPP: &str = "whatsapp";
pub const FAMILY_TELEGRAM: &str = "telegram";
pub const WHATSAPP_WINDOW_CLOSED: &str = "whatsapp_window_closed";

#[derive(Debug, Clone, Copy)]
pub struct FamilyRules {
    pub reply_window: Option<ReplyWindow>,
    pub max_body_chars: usize,
    pub max_buttons: usize,
    pub max_button_title: usize,
    pub max_list_options: usize,
    pub templates: bool,
    pub media: bool,
}

pub fn family_rules(family: &str) -> Option<FamilyRules> {
    match family {
        FAMILY_WHATSAPP => Some(FamilyRules {
            reply_window: Some(ReplyWindow {
                seconds: 86_400,
                code: WHATSAPP_WINDOW_CLOSED,
                message: "the channel reply window has closed; an approved template is required",
            }),
            max_body_chars: 4096,
            max_buttons: 3,
            max_button_title: 20,
            max_list_options: 10,
            templates: true,
            media: true,
        }),
        _ => None,
    }
}

#[derive(Debug, Clone)]
pub struct SentMessage {
    pub external_id: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
pub struct InboundAttachment {
    pub kind: String,
    #[serde(default)]
    pub mime_type: Option<String>,
    #[serde(default)]
    pub filename: Option<String>,
    #[serde(default)]
    pub file_id: Option<String>,
    #[serde(default)]
    pub media_ref: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct InboundMessage {
    pub external_id: String,
    pub from: String,
    pub from_name: Option<String>,
    pub subject: Option<String>,
    pub body: String,
    pub message_type: String,
    pub in_reply_to: Option<String>,
    #[serde(default)]
    pub references: Vec<String>,
    pub sent_at: Option<i64>,
    #[serde(default)]
    pub attachments: Vec<InboundAttachment>,
    #[serde(default)]
    pub option_id: Option<String>,
    #[serde(skip)]
    pub html: Option<MessageHtml>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MessageHtml {
    pub html: String,
    pub designed: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct StatusUpdate {
    pub external_id: String,
    pub status: String,
    #[serde(default)]
    pub at: Option<i64>,
    #[serde(default)]
    pub error: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct FetchState {
    pub uid_validity: Option<u64>,
    pub last_uid: Option<u64>,
}

#[derive(Debug, Clone, Default)]
pub struct FetchBatch {
    pub state: FetchState,
    pub messages: Vec<(u64, Option<InboundMessage>)>,
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct ChannelOption {
    pub value: String,
    pub label: BTreeMap<String, String>,
}
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct ChannelField {
    pub key: String,
    pub input_type: String,
    pub required: bool,
    pub label: BTreeMap<String, String>,
    pub hint: BTreeMap<String, String>,
    pub options: Vec<ChannelOption>,
}
#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub struct ChannelDefinition {
    pub key: String,
    #[serde(default)]
    pub family: Option<String>,
    #[serde(default)]
    pub contact_kind: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub reply_window_seconds: Option<i64>,
    pub label: BTreeMap<String, String>,
    pub fields: Vec<ChannelField>,
    pub secrets: Vec<ChannelField>,
    pub defaults: BTreeMap<String, String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub webhook_path: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rules: Option<ChannelRules>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
pub struct ChannelRules {
    pub max_body_chars: usize,
    #[serde(default)]
    pub media: bool,
    #[serde(default)]
    pub max_buttons: usize,
    #[serde(default)]
    pub max_button_title: usize,
    #[serde(default)]
    pub max_list_options: usize,
}

impl ChannelRules {
    pub fn into_family_rules(self) -> FamilyRules {
        FamilyRules {
            reply_window: None,
            max_body_chars: self.max_body_chars,
            max_buttons: self.max_buttons,
            max_button_title: self.max_button_title,
            max_list_options: self.max_list_options,
            templates: false,
            media: self.media,
        }
    }
}

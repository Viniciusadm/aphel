use aphel_contract::{ContractDescriptor, KeyEntry, KeyKind, contract};
use serde::{Deserialize, Serialize};
use serde_json::Value;

pub const DESCRIPTOR: ContractDescriptor = ContractDescriptor {
    contract: contract!("ai", "2.1.0"),
    entries: &[
        KeyEntry::new(
            "ai.task",
            KeyKind::ExtensionPoint,
            "Kinds of AI work a module performs (classify, summarize, transcribe...), each with a default model tier the organization routes to its providers",
        ),
        KeyEntry::new(
            "ai.gateway",
            KeyKind::ExtensionPoint,
            "Completions, structured output, tool calls, embeddings and transcription routed by task to the configured providers, with fallback, limits and a cost log",
        ),
        KeyEntry::new(
            "ai.context_source",
            KeyKind::ExtensionPoint,
            "Sections a module adds to the context the AI sees about a record (notes, related records, deadlines...), cleaned of sensitive and, when the organization says so, personal fields",
        ),
        KeyEntry::new(
            "ai.record_context",
            KeyKind::ExtensionPoint,
            "The context of one record for a prompt: its readable fields plus every applicable context section, with the records it came from",
        ),
        KeyEntry::new(
            "ai.vector_index",
            KeyKind::ExtensionPoint,
            "Texts embedded by the routed embedding model, kept per collection and group, and searched by meaning",
        ),
        KeyEntry::new(
            "ai.vector_source",
            KeyKind::ExtensionPoint,
            "A collection owner that can hand back all its texts, so the index is rebuilt when the embedding model changes",
        ),
        KeyEntry::new(
            "ai.complete",
            KeyKind::Operation,
            "Free completion for plugins under the ai.plugin task: { system?, prompt? | messages?, max_tokens?, temperature? } -> { text, model }",
        ),
        KeyEntry::new(
            "ai.summary",
            KeyKind::Operation,
            "Summary of a contact, company or deal: { record_type, record_id } -> { summary, sources, model }",
        ),
        KeyEntry::new(
            "ai.next_actions",
            KeyKind::Operation,
            "Suggested next actions for a record: { record_type, record_id } -> { actions, sources, model }",
        ),
        KeyEntry::new(
            "ai.compose",
            KeyKind::Operation,
            "Draft a note, email or message about a record: { record_type, record_id, kind, instructions? } -> { subject?, body, model }",
        ),
    ],
};

pub const PLUGIN_TASK: &str = "ai.plugin";
pub const TRANSCRIBE_TASK: &str = "ai.transcribe";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize, PartialOrd, Ord)]
#[serde(rename_all = "snake_case")]
pub enum AiTier {
    Fast,
    Strong,
    LongContext,
    Embedding,
    Transcription,
}

impl AiTier {
    pub const ALL: [Self; 5] = [
        Self::Fast,
        Self::Strong,
        Self::LongContext,
        Self::Embedding,
        Self::Transcription,
    ];

    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Fast => "fast",
            Self::Strong => "strong",
            Self::LongContext => "long_context",
            Self::Embedding => "embedding",
            Self::Transcription => "transcription",
        }
    }

    pub fn parse(value: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|tier| tier.as_str() == value)
    }

    pub fn capability(&self) -> AiCapability {
        match self {
            Self::Fast | Self::Strong | Self::LongContext => AiCapability::Chat,
            Self::Embedding => AiCapability::Embeddings,
            Self::Transcription => AiCapability::Transcription,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AiCapability {
    Chat,
    Tools,
    Structured,
    Embeddings,
    Transcription,
    Files,
}

impl AiCapability {
    pub const ALL: [Self; 6] = [
        Self::Chat,
        Self::Tools,
        Self::Structured,
        Self::Embeddings,
        Self::Transcription,
        Self::Files,
    ];

    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Chat => "chat",
            Self::Tools => "tools",
            Self::Structured => "structured",
            Self::Embeddings => "embeddings",
            Self::Transcription => "transcription",
            Self::Files => "files",
        }
    }

    pub fn parse(value: &str) -> Option<Self> {
        Self::ALL
            .into_iter()
            .find(|capability| capability.as_str() == value)
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct AiTask {
    pub key: &'static str,
    pub tier: AiTier,
    pub label_pt: &'static str,
    pub label_en: &'static str,
}

impl AiTask {
    pub const fn new(
        key: &'static str,
        tier: AiTier,
        label_pt: &'static str,
        label_en: &'static str,
    ) -> Self {
        Self {
            key,
            tier,
            label_pt,
            label_en,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AiRole {
    User,
    Assistant,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum AiContent {
    Text {
        text: String,
    },
    ToolCall {
        id: String,
        name: String,
        input: Value,
    },
    ToolResult {
        id: String,
        content: String,
        #[serde(default)]
        is_error: bool,
    },
    File {
        media_type: String,
        #[serde(default)]
        name: Option<String>,
        data: String,
    },
}

pub const AI_FILE_TYPES: [&str; 5] = [
    "application/pdf",
    "image/png",
    "image/jpeg",
    "image/webp",
    "image/gif",
];

impl AiContent {
    pub fn file(media_type: impl Into<String>, name: Option<String>, bytes: &[u8]) -> Self {
        use base64::Engine;
        Self::File {
            media_type: media_type.into(),
            name,
            data: base64::engine::general_purpose::STANDARD.encode(bytes),
        }
    }

    pub fn is_image(&self) -> bool {
        matches!(self, Self::File { media_type, .. } if media_type.starts_with("image/"))
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiMessage {
    pub role: AiRole,
    pub content: Vec<AiContent>,
}

impl AiMessage {
    pub fn user(text: impl Into<String>) -> Self {
        Self {
            role: AiRole::User,
            content: vec![AiContent::Text { text: text.into() }],
        }
    }

    pub fn assistant(text: impl Into<String>) -> Self {
        Self {
            role: AiRole::Assistant,
            content: vec![AiContent::Text { text: text.into() }],
        }
    }

    pub fn has_files(&self) -> bool {
        self.content
            .iter()
            .any(|content| matches!(content, AiContent::File { .. }))
    }

    pub fn text(&self) -> String {
        self.content
            .iter()
            .filter_map(|content| match content {
                AiContent::Text { text } => Some(text.as_str()),
                _ => None,
            })
            .collect::<Vec<_>>()
            .join("")
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiTool {
    pub name: String,
    pub description: String,
    pub input_schema: Value,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiToolCall {
    pub id: String,
    pub name: String,
    pub input: Value,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiOutputSchema {
    pub name: String,
    pub schema: Value,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiRequest {
    pub system: String,
    pub messages: Vec<AiMessage>,
    pub max_tokens: u32,
    #[serde(default)]
    pub temperature: Option<f32>,
    #[serde(default)]
    pub tools: Vec<AiTool>,
    #[serde(default)]
    pub output: Option<AiOutputSchema>,
}

impl AiRequest {
    pub fn new(system: impl Into<String>, messages: Vec<AiMessage>, max_tokens: u32) -> Self {
        Self {
            system: system.into(),
            messages,
            max_tokens,
            temperature: None,
            tools: Vec::new(),
            output: None,
        }
    }

    pub fn temperature(mut self, temperature: f32) -> Self {
        self.temperature = Some(temperature);
        self
    }

    pub fn tools(mut self, tools: Vec<AiTool>) -> Self {
        self.tools = tools;
        self
    }

    pub fn structured(mut self, name: impl Into<String>, schema: Value) -> Self {
        self.output = Some(AiOutputSchema {
            name: name.into(),
            schema,
        });
        self
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AiStop {
    End,
    ToolUse,
    MaxTokens,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct AiUsage {
    pub input_tokens: Option<u32>,
    pub output_tokens: Option<u32>,
    pub audio_seconds: Option<u32>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiResponse {
    pub text: String,
    pub tool_calls: Vec<AiToolCall>,
    pub output: Option<Value>,
    pub stop: AiStop,
    pub usage: AiUsage,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AiRecordRef {
    pub record_type: String,
    pub record_id: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AiCallOptions {
    pub task: String,
    #[serde(default)]
    pub tier: Option<AiTier>,
    #[serde(default)]
    pub record: Option<AiRecordRef>,
    #[serde(default)]
    pub correlation_id: Option<String>,
    #[serde(default)]
    pub agent: Option<String>,
}

impl AiCallOptions {
    pub fn task(task: impl Into<String>) -> Self {
        Self {
            task: task.into(),
            tier: None,
            record: None,
            correlation_id: None,
            agent: None,
        }
    }

    pub fn at_tier(mut self, tier: AiTier) -> Self {
        self.tier = Some(tier);
        self
    }

    pub fn about(mut self, record_type: impl Into<String>, record_id: impl Into<String>) -> Self {
        self.record = Some(AiRecordRef {
            record_type: record_type.into(),
            record_id: record_id.into(),
        });
        self
    }

    pub fn by_agent(mut self, agent_id: impl Into<String>) -> Self {
        self.agent = Some(agent_id.into());
        self
    }

    pub fn correlated(mut self, correlation_id: impl Into<String>) -> Self {
        self.correlation_id = Some(correlation_id.into());
        self
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiOutcome {
    pub call_id: String,
    pub response: AiResponse,
    pub provider: String,
    pub model: String,
    pub cost_usd: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AiAudio {
    pub bytes: Vec<u8>,
    pub mime_type: String,
    pub file_name: String,
    pub language: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiTranscript {
    pub call_id: String,
    pub text: String,
    pub model: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiEmbeddings {
    pub call_id: String,
    pub vectors: Vec<Vec<f32>>,
    pub model: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AiSourceRef {
    pub record_type: String,
    pub record_id: String,
    pub label: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiContextSection {
    pub key: String,
    pub data: Value,
    pub sources: Vec<AiSourceRef>,
}

impl AiContextSection {
    pub fn new(key: impl Into<String>, data: Value) -> Self {
        Self {
            key: key.into(),
            data,
            sources: Vec::new(),
        }
    }

    pub fn with_sources(mut self, sources: Vec<AiSourceRef>) -> Self {
        self.sources = sources;
        self
    }

    pub fn is_empty(&self) -> bool {
        match &self.data {
            Value::Null => true,
            Value::Array(items) => items.is_empty(),
            Value::Object(object) => object.is_empty(),
            Value::String(text) => text.trim().is_empty(),
            _ => false,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AiContextDepth {
    RecordOnly,
    Full,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiRecordContext {
    pub record_type: String,
    pub record_id: String,
    pub label: Option<String>,
    pub entity_label: String,
    pub text: String,
    pub values: Value,
    pub sources: Vec<AiSourceRef>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AiVectorItem {
    pub item_id: String,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AiVectorGroup {
    pub group: String,
    pub items: Vec<AiVectorItem>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AiVectorMatch {
    pub group: String,
    pub item_id: String,
    pub score: f32,
}

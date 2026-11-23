use aphel_contract::{ContractDescriptor, KeyEntry, KeyKind, contract};
use serde::{Deserialize, Serialize};
use serde_json::Value;

pub const DESCRIPTOR: ContractDescriptor = ContractDescriptor {
    contract: contract!("ai", "2.0.0"),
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
}

impl AiCapability {
    pub const ALL: [Self; 5] = [
        Self::Chat,
        Self::Tools,
        Self::Structured,
        Self::Embeddings,
        Self::Transcription,
    ];

    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Chat => "chat",
            Self::Tools => "tools",
            Self::Structured => "structured",
            Self::Embeddings => "embeddings",
            Self::Transcription => "transcription",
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
}

impl AiCallOptions {
    pub fn task(task: impl Into<String>) -> Self {
        Self {
            task: task.into(),
            tier: None,
            record: None,
            correlation_id: None,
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

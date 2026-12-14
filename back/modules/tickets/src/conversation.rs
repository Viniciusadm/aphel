use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiCallOptions, AiMessage, AiRequest, truncate};

pub(crate) const KIND_QUESTION: &str = "question";
pub(crate) const KIND_PROPOSAL: &str = "proposal";
const ROLE_ASSISTANT: &str = "assistant";
const ROLE_USER: &str = "user";
const MAX_LINES: usize = 30;
pub(crate) const MAX_LINE_CHARS: usize = 2_000;
const MAX_OPTIONS: usize = 4;
const FINISH: &str = "Send the proposal now with what you know.";

#[derive(Debug, Clone, Deserialize, Serialize, ToSchema)]
pub(crate) struct ConversationLine {
    role: String,
    text: String,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct ConversationInput {
    #[serde(default)]
    pub lines: Vec<ConversationLine>,
}

pub(crate) struct Turn<'a> {
    pub task: &'static str,
    pub about_type: &'static str,
    pub about_id: String,
    pub system: &'static str,
    pub schema_name: &'static str,
    pub schema: Value,
    pub max_tokens: u32,
    pub max_answers: usize,
    pub lines: &'a [ConversationLine],
}

pub(crate) fn text(values: &Value, key: &str) -> String {
    values
        .get(key)
        .and_then(Value::as_str)
        .map(str::trim)
        .unwrap_or_default()
        .to_owned()
}

pub(crate) fn clean_list(items: Vec<String>) -> Vec<String> {
    items
        .into_iter()
        .map(|item| item.trim().to_owned())
        .filter(|item| !item.is_empty())
        .collect()
}

pub(crate) fn optional(value: &str) -> Option<String> {
    let value = value.trim();
    (!value.is_empty()).then(|| value.to_owned())
}

pub(crate) fn string_list() -> Value {
    serde_json::json!({ "type": "array", "items": { "type": "string" } })
}

fn recent(lines: &[ConversationLine]) -> &[ConversationLine] {
    &lines[lines.len().saturating_sub(MAX_LINES)..]
}

pub(crate) fn answers(lines: &[ConversationLine]) -> Vec<String> {
    recent(lines)
        .iter()
        .filter(|line| line.role == ROLE_USER)
        .map(|line| truncate(line.text.trim(), MAX_LINE_CHARS))
        .filter(|line| !line.is_empty())
        .collect()
}

fn parse_json(text: &str) -> Option<Value> {
    let start = text.find('{')?;
    let end = text.rfind('}')?;
    serde_json::from_str(text.get(start..=end)?).ok()
}

pub(crate) fn kind(output: &Value) -> &'static str {
    if text(output, "kind") == KIND_PROPOSAL {
        KIND_PROPOSAL
    } else {
        KIND_QUESTION
    }
}

pub(crate) fn options(output: &Value) -> Vec<String> {
    output
        .get("options")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .map(str::trim)
        .filter(|option| !option.is_empty())
        .take(MAX_OPTIONS)
        .map(str::to_owned)
        .collect()
}

pub(crate) async fn ask(ctx: &Ctx<'_>, turn: Turn<'_>, context: Value) -> Result<Value, AppError> {
    let gateway = aphel_sdk::ai::gateway(ctx)?;
    let lines = recent(turn.lines);
    let mut messages = vec![AiMessage::user(context.to_string())];
    for line in lines {
        let body = truncate(line.text.trim(), MAX_LINE_CHARS);
        if body.is_empty() {
            continue;
        }
        messages.push(if line.role == ROLE_ASSISTANT {
            AiMessage::assistant(body)
        } else {
            AiMessage::user(body)
        });
    }
    if lines.iter().filter(|line| line.role == ROLE_USER).count() >= turn.max_answers {
        messages.push(AiMessage::user(FINISH.to_owned()));
    }
    let request = AiRequest::new(turn.system, messages, turn.max_tokens)
        .temperature(0.2)
        .structured(turn.schema_name, turn.schema);
    let outcome = gateway
        .complete(
            ctx,
            AiCallOptions::task(turn.task).about(turn.about_type, turn.about_id),
            request,
        )
        .await?;
    outcome
        .response
        .output
        .or_else(|| parse_json(&outcome.response.text))
        .ok_or_else(|| {
            AppError::unavailable_code(
                aphel_sdk::ai::AI_UNAVAILABLE,
                "the AI did not answer in the expected shape",
            )
        })
}

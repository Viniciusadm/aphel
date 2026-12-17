use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;
use uuid::Uuid;

use aphel_sdk::ai_fields::AiFieldKind;

pub(crate) const DECISION_APPLIED: &str = "applied";
pub(crate) const DECISION_SUGGESTED: &str = "suggested";
pub(crate) const DECISION_ACCEPTED: &str = "accepted";
pub(crate) const DECISION_CORRECTED: &str = "corrected";
pub(crate) const DECISION_DISMISSED: &str = "dismissed";
pub(crate) const DECISION_NOT_FOUND: &str = "not_found";
pub(crate) const DECISION_SUPERSEDED: &str = "superseded";
pub(crate) const OPEN_DECISIONS: [&str; 2] = [DECISION_APPLIED, DECISION_SUGGESTED];

pub(crate) const EXAMPLE_PENDING: &str = "pending";
pub(crate) const EXAMPLE_APPROVED: &str = "approved";
pub(crate) const EXAMPLE_REJECTED: &str = "rejected";
pub(crate) const EXAMPLE_STATUSES: [&str; 3] =
    [EXAMPLE_PENDING, EXAMPLE_APPROVED, EXAMPLE_REJECTED];

pub(crate) const RUN_DONE: &str = "done";
pub(crate) const RUN_FAILED: &str = "failed";

pub(crate) const TRIGGER_CREATED: &str = "created";
pub(crate) const TRIGGER_MANUAL: &str = "manual";
pub(crate) const TRIGGER_OPERATION: &str = "operation";

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Rule {
    pub(crate) record_type: String,
    pub(crate) field_key: String,
    pub(crate) kind: AiFieldKind,
    pub(crate) instructions: String,
    pub(crate) threshold: u8,
    pub(crate) enabled: bool,
    pub(crate) customized: bool,
    pub(crate) has_default: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct StoredRule {
    pub(crate) id: Uuid,
    pub(crate) record_type: String,
    pub(crate) field_key: String,
    pub(crate) kind: String,
    pub(crate) instructions: Option<String>,
    pub(crate) threshold: u8,
    pub(crate) enabled: bool,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Run {
    pub(crate) id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) trigger: String,
    pub(crate) input_text: String,
    pub(crate) model: Option<String>,
    pub(crate) status: String,
    pub(crate) error: Option<String>,
    pub(crate) requested_by: Option<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Decision {
    pub(crate) id: Uuid,
    pub(crate) run_id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) field_key: String,
    pub(crate) kind: String,
    pub(crate) value: Option<Value>,
    pub(crate) value_label: Option<String>,
    pub(crate) confidence: u8,
    pub(crate) threshold: u8,
    pub(crate) rationale: Option<String>,
    pub(crate) status: String,
    pub(crate) model: String,
    pub(crate) call_id: Option<String>,
    pub(crate) resolved_by: Option<String>,
    pub(crate) resolved_at: Option<DateTime<Utc>>,
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Example {
    pub(crate) id: Uuid,
    pub(crate) record_type: String,
    pub(crate) field_key: String,
    pub(crate) record_id: Option<String>,
    pub(crate) decision_id: Option<Uuid>,
    pub(crate) input_text: String,
    pub(crate) ai_value: Option<Value>,
    pub(crate) ai_label: Option<String>,
    pub(crate) correct_value: Option<Value>,
    pub(crate) correct_label: Option<String>,
    pub(crate) note: Option<String>,
    pub(crate) status: String,
    pub(crate) version: u32,
    pub(crate) created_by: Option<String>,
    pub(crate) reviewed_by: Option<String>,
    pub(crate) reviewed_at: Option<DateTime<Utc>>,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct RuleResponse {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(example = "Chamados")]
    pub(crate) record_label: String,
    #[schema(example = "service_id")]
    pub(crate) field_key: String,
    #[schema(example = "Serviço")]
    pub(crate) field_label: String,
    #[schema(example = "classify")]
    pub(crate) kind: String,
    pub(crate) instructions: String,
    #[schema(example = 75)]
    pub(crate) threshold: u8,
    pub(crate) enabled: bool,
    pub(crate) customized: bool,
    pub(crate) has_default: bool,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct RuleInput {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(example = "service_id")]
    pub(crate) field_key: String,
    #[schema(example = "classify")]
    pub(crate) kind: String,
    #[serde(default)]
    pub(crate) instructions: Option<String>,
    #[schema(example = 75)]
    pub(crate) threshold: u8,
    pub(crate) enabled: bool,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct FieldChoice {
    #[schema(example = "service_id")]
    pub(crate) key: String,
    #[schema(example = "Serviço")]
    pub(crate) label: String,
    #[schema(example = json!(["classify"]))]
    pub(crate) kinds: Vec<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct RecordTypeChoice {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(example = "Chamados")]
    pub(crate) label: String,
    pub(crate) fields: Vec<FieldChoice>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct DecisionResponse {
    pub(crate) id: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) record_label: Option<String>,
    #[schema(example = "service_id")]
    pub(crate) field_key: String,
    #[schema(example = "Serviço")]
    pub(crate) field_label: String,
    #[schema(example = "classify")]
    pub(crate) kind: String,
    pub(crate) value: Option<Value>,
    #[schema(example = "Segunda via de boleto")]
    pub(crate) value_label: Option<String>,
    #[schema(example = 62)]
    pub(crate) confidence: u8,
    #[schema(example = 75)]
    pub(crate) threshold: u8,
    pub(crate) rationale: Option<String>,
    pub(crate) input_text: Option<String>,
    #[schema(example = "suggested")]
    pub(crate) status: String,
    #[schema(example = "deepseek-chat")]
    pub(crate) model: String,
    pub(crate) call_id: Option<String>,
    #[schema(value_type = Option<String>, format = DateTime)]
    pub(crate) resolved_at: Option<DateTime<Utc>>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ExampleResponse {
    pub(crate) id: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: Option<String>,
    #[schema(example = "Chamados")]
    pub(crate) record_label: String,
    #[schema(example = "service_id")]
    pub(crate) field_key: String,
    #[schema(example = "Serviço")]
    pub(crate) field_label: String,
    pub(crate) input_text: String,
    pub(crate) ai_value: Option<Value>,
    pub(crate) ai_label: Option<String>,
    pub(crate) correct_value: Option<Value>,
    pub(crate) correct_label: Option<String>,
    pub(crate) note: Option<String>,
    #[schema(example = "pending")]
    pub(crate) status: String,
    #[schema(example = 1)]
    pub(crate) version: u32,
    pub(crate) created_by: Option<String>,
    pub(crate) reviewed_by: Option<String>,
    #[schema(value_type = Option<String>, format = DateTime)]
    pub(crate) reviewed_at: Option<DateTime<Utc>>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) created_at: DateTime<Utc>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) updated_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct ExampleInput {
    #[schema(example = 1)]
    pub(crate) version: u32,
    #[serde(default)]
    pub(crate) correct_value: Option<Value>,
    #[serde(default)]
    pub(crate) note: Option<String>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct ExampleReview {
    #[schema(example = 1)]
    pub(crate) version: u32,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct FillRequest {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    #[serde(default)]
    pub(crate) text: Option<String>,
    #[serde(default)]
    pub(crate) file_ids: Vec<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct FillQueued {
    pub(crate) queued: bool,
}

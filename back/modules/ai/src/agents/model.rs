use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;

use aphel_sdk::platform::api::dto::query::FilterNodeSchema;
use uuid::Uuid;

pub(crate) const RUN_RUNNING: &str = "running";
pub(crate) const RUN_DONE: &str = "done";
pub(crate) const RUN_FAILED: &str = "failed";
pub(crate) const RUN_WAITING: &str = "waiting";
pub(crate) const STEP_MODEL: &str = "model";
pub(crate) const STEP_TOOL: &str = "tool";
pub(crate) const STEP_DONE: &str = "done";
pub(crate) const STEP_FAILED: &str = "failed";
pub(crate) const STEP_REFUSED: &str = "refused";
pub(crate) const STEP_WAITING: &str = "waiting";
pub(crate) const STEP_APPROVED: &str = "approved";
pub(crate) const OUTCOME_RESOLVED: &str = "resolved";
pub(crate) const OUTCOME_HANDOFF: &str = "handoff";
pub(crate) const OUTCOME_WAITING_REPLY: &str = "waiting_reply";
pub(crate) const DEFAULT_MAX_STEPS: u32 = 6;
pub(crate) const MAX_STEPS: u32 = 20;
pub(crate) const APPROVE_WRITES: &str = "writes";
pub(crate) const APPROVE_EXTERNAL: &str = "external";
pub(crate) const APPROVAL_SCOPES: [&str; 2] = [APPROVE_WRITES, APPROVE_EXTERNAL];

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Agent {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) record_type: String,
    pub(crate) instructions: Option<String>,
    pub(crate) conditions: Option<Value>,
    pub(crate) tools: Vec<String>,
    pub(crate) success_conditions: Option<Value>,
    pub(crate) requires_approval: bool,
    pub(crate) approval_scope: String,
    pub(crate) max_steps: u32,
    pub(crate) tier: String,
    pub(crate) position: i32,
    pub(crate) enabled: bool,
    pub(crate) version: u32,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Run {
    pub(crate) id: Uuid,
    pub(crate) agent_id: Uuid,
    pub(crate) agent_name: String,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) mode: String,
    pub(crate) status: String,
    pub(crate) requested_by: Option<String>,
    pub(crate) output: Option<Value>,
    pub(crate) error: Option<String>,
    pub(crate) started_at: DateTime<Utc>,
    pub(crate) finished_at: Option<DateTime<Utc>>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Step {
    pub(crate) id: Uuid,
    pub(crate) run_id: Uuid,
    pub(crate) position: u32,
    pub(crate) kind: String,
    pub(crate) tool: Option<String>,
    pub(crate) input: Option<Value>,
    pub(crate) output: Option<Value>,
    pub(crate) status: String,
    pub(crate) error: Option<String>,
    pub(crate) model: Option<String>,
    pub(crate) call_id: Option<String>,
    pub(crate) started_at: DateTime<Utc>,
    pub(crate) duration_ms: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub(crate) struct AgentResponse {
    pub(crate) id: String,
    #[schema(example = "Copiloto de atendimento")]
    pub(crate) name: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[schema(example = "Chamados")]
    pub(crate) record_label: String,
    pub(crate) instructions: Option<String>,
    #[schema(value_type = Option<FilterNodeSchema>)]
    pub(crate) conditions: Option<Value>,
    #[schema(example = json!(["knowledge.search"]))]
    pub(crate) tools: Vec<String>,
    #[schema(value_type = Option<FilterNodeSchema>)]
    pub(crate) success_conditions: Option<Value>,
    pub(crate) requires_approval: bool,
    #[schema(example = "external")]
    pub(crate) approval_scope: String,
    #[schema(example = 6)]
    pub(crate) max_steps: u32,
    #[schema(example = "strong")]
    pub(crate) tier: String,
    pub(crate) position: i32,
    pub(crate) enabled: bool,
    pub(crate) version: u32,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct AgentInput {
    #[schema(example = "Copiloto de atendimento")]
    pub(crate) name: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    #[serde(default)]
    pub(crate) instructions: Option<String>,
    #[serde(default)]
    #[schema(value_type = Option<FilterNodeSchema>)]
    pub(crate) conditions: Option<Value>,
    #[serde(default)]
    pub(crate) tools: Vec<String>,
    #[serde(default)]
    #[schema(value_type = Option<FilterNodeSchema>)]
    pub(crate) success_conditions: Option<Value>,
    #[serde(default = "yes")]
    pub(crate) requires_approval: bool,
    #[serde(default = "default_approval_scope")]
    #[schema(example = "external")]
    pub(crate) approval_scope: String,
    #[serde(default = "default_max_steps")]
    #[schema(example = 6)]
    pub(crate) max_steps: u32,
    #[schema(example = "strong")]
    pub(crate) tier: String,
    #[serde(default)]
    pub(crate) position: i32,
    pub(crate) enabled: bool,
    #[serde(default)]
    pub(crate) version: Option<u32>,
}

pub(crate) fn yes() -> bool {
    true
}

pub(crate) fn default_approval_scope() -> String {
    APPROVE_WRITES.to_owned()
}

pub(crate) fn default_max_steps() -> u32 {
    DEFAULT_MAX_STEPS
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ToolInfo {
    #[schema(example = "knowledge.search")]
    pub(crate) key: String,
    #[schema(example = "Busca na base de conhecimento")]
    pub(crate) label: String,
    pub(crate) description: String,
    #[schema(example = "read")]
    pub(crate) effect: String,
    pub(crate) permission: Option<String>,
    pub(crate) runs_in_assisted_mode: bool,
    pub(crate) for_customers: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub(crate) struct MissingItem {
    #[schema(example = "Número do contrato")]
    pub(crate) item: String,
    #[schema(example = "Pode me informar o número do contrato?")]
    pub(crate) question: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub(crate) struct NextStep {
    #[schema(example = "Emitir a segunda via do boleto")]
    pub(crate) title: String,
    pub(crate) reason: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub(crate) struct CopilotOutput {
    pub(crate) summary: String,
    pub(crate) reply: String,
    pub(crate) missing_information: Vec<MissingItem>,
    pub(crate) next_steps: Vec<NextStep>,
}

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
pub(crate) struct AutonomousOutput {
    #[schema(example = "resolved")]
    pub(crate) outcome: String,
    pub(crate) summary: String,
    pub(crate) note: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct StepResponse {
    pub(crate) position: u32,
    #[schema(example = "tool")]
    pub(crate) kind: String,
    #[schema(example = "knowledge.search")]
    pub(crate) tool: Option<String>,
    #[schema(example = "Busca na base de conhecimento")]
    pub(crate) tool_label: Option<String>,
    #[schema(value_type = Option<Object>)]
    pub(crate) input: Option<Value>,
    #[schema(value_type = Option<Object>)]
    pub(crate) output: Option<Value>,
    #[schema(example = "done")]
    pub(crate) status: String,
    pub(crate) error: Option<String>,
    pub(crate) model: Option<String>,
    pub(crate) call_id: Option<String>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) started_at: DateTime<Utc>,
    pub(crate) duration_ms: u32,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct RunResponse {
    pub(crate) id: String,
    pub(crate) agent_id: String,
    #[schema(example = "Copiloto de atendimento")]
    pub(crate) agent_name: String,
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    #[schema(example = "assisted")]
    pub(crate) mode: String,
    #[schema(example = "done")]
    pub(crate) status: String,
    pub(crate) requested_by: Option<String>,
    pub(crate) output: Option<CopilotOutput>,
    pub(crate) result: Option<AutonomousOutput>,
    pub(crate) error: Option<String>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) started_at: DateTime<Utc>,
    #[schema(value_type = Option<String>, format = DateTime)]
    pub(crate) finished_at: Option<DateTime<Utc>>,
    pub(crate) steps: Vec<StepResponse>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AgentChoice {
    pub(crate) id: String,
    #[schema(example = "Copiloto de atendimento")]
    pub(crate) name: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct CopilotState {
    pub(crate) available: bool,
    #[schema(example = "assisted")]
    pub(crate) mode: String,
    #[schema(example = "manual_mode")]
    pub(crate) reason: Option<String>,
    pub(crate) agents: Vec<AgentChoice>,
    pub(crate) last_run: Option<RunResponse>,
    pub(crate) checks: Vec<CopilotCheck>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct CopilotCheck {
    #[schema(example = "service")]
    pub(crate) key: String,
    pub(crate) ok: bool,
    #[schema(example = "Segunda via de boleto")]
    pub(crate) detail: Option<String>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct RunRequest {
    #[schema(example = "tickets.ticket")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    #[serde(default)]
    pub(crate) agent_id: Option<String>,
}

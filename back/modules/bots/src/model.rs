use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;
use uuid::Uuid;

use aphel_sdk::platform::api::dto::query::FilterNodeSchema;

pub(crate) const SESSION_ACTIVE: &str = "active";
pub(crate) const SESSION_RESOLVED: &str = "resolved";
pub(crate) const SESSION_HANDOFF: &str = "handoff";
pub(crate) const SESSION_EXPIRED: &str = "expired";
pub(crate) const SESSION_RELEASED: &str = "released";

pub(crate) const MODE_MENU: &str = "menu";
pub(crate) const MODE_AGENT: &str = "agent";

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = BotOptionAction)]
#[serde(tag = "type", rename_all = "snake_case")]
pub(crate) enum OptionAction {
    Menu {
        menu: String,
    },
    Message {
        text: String,
        #[serde(default)]
        end: bool,
    },
    Agent {
        #[schema(value_type = String)]
        agent_id: Uuid,
        #[serde(default)]
        goal: Option<String>,
    },
    Handoff {
        #[serde(default = "yes")]
        open_ticket: bool,
    },
}

fn yes() -> bool {
    true
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = BotMenuOption)]
pub(crate) struct MenuOption {
    #[schema(example = "boleto")]
    pub(crate) key: String,
    #[schema(example = "2ª via de boleto")]
    pub(crate) label: String,
    #[serde(default)]
    pub(crate) description: Option<String>,
    pub(crate) action: OptionAction,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = BotMenu)]
pub(crate) struct Menu {
    #[schema(example = "main")]
    pub(crate) key: String,
    #[schema(example = "Como posso ajudar?")]
    pub(crate) text: String,
    #[serde(default)]
    pub(crate) button: Option<String>,
    pub(crate) options: Vec<MenuOption>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = BotProfile)]
pub(crate) struct Profile {
    #[schema(example = "customers")]
    pub(crate) key: String,
    #[schema(example = "Clientes")]
    pub(crate) name: String,
    #[serde(default)]
    #[schema(value_type = Option<FilterNodeSchema>)]
    pub(crate) condition: Option<Value>,
    #[schema(example = "main")]
    pub(crate) menu: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = BotFlowDefinition)]
pub(crate) struct FlowDefinition {
    #[serde(default)]
    pub(crate) greeting: Option<String>,
    pub(crate) fallback: String,
    pub(crate) handoff_message: String,
    #[serde(default = "default_misses")]
    pub(crate) max_misses: u8,
    #[serde(default = "default_idle")]
    pub(crate) idle_minutes: u32,
    #[serde(default)]
    pub(crate) handoff_keywords: Vec<String>,
    pub(crate) profiles: Vec<Profile>,
    pub(crate) menus: Vec<Menu>,
}

fn default_misses() -> u8 {
    2
}

fn default_idle() -> u32 {
    30
}

impl FlowDefinition {
    pub(crate) fn menu(&self, key: &str) -> Option<&Menu> {
        self.menus.iter().find(|menu| menu.key == key)
    }
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Flow {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) channel_ids: Vec<Uuid>,
    pub(crate) definition: FlowDefinition,
    pub(crate) position: i32,
    pub(crate) enabled: bool,
    pub(crate) version: u32,
}

impl Flow {
    pub(crate) fn serves(&self, channel_id: Uuid) -> bool {
        self.enabled && (self.channel_ids.is_empty() || self.channel_ids.contains(&channel_id))
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub(crate) struct SessionState {
    pub(crate) mode: String,
    pub(crate) menu: String,
    #[serde(default)]
    pub(crate) agent_id: Option<Uuid>,
    #[serde(default)]
    pub(crate) goal: Option<String>,
    #[serde(default)]
    pub(crate) misses: u8,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Session {
    pub(crate) id: Uuid,
    pub(crate) flow_id: Uuid,
    pub(crate) flow_name: String,
    pub(crate) conversation_id: Uuid,
    pub(crate) party_type: Option<String>,
    pub(crate) party_id: Option<Uuid>,
    pub(crate) profile_key: Option<String>,
    pub(crate) state: SessionState,
    pub(crate) status: String,
    pub(crate) outcome_note: Option<String>,
    pub(crate) started_at: DateTime<Utc>,
    pub(crate) last_activity_at: DateTime<Utc>,
    pub(crate) expires_at: DateTime<Utc>,
    pub(crate) ended_at: Option<DateTime<Utc>>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct SessionStep {
    pub(crate) position: i32,
    pub(crate) kind: String,
    pub(crate) message_id: Option<Uuid>,
    pub(crate) input: Option<String>,
    pub(crate) output: Option<Value>,
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = BotFlowResponse)]
pub(crate) struct FlowResponse {
    pub(crate) id: String,
    #[schema(example = "Atendimento WhatsApp")]
    pub(crate) name: String,
    pub(crate) channel_ids: Vec<String>,
    pub(crate) definition: FlowDefinition,
    pub(crate) position: i32,
    pub(crate) enabled: bool,
    pub(crate) version: u32,
}

impl From<Flow> for FlowResponse {
    fn from(flow: Flow) -> Self {
        Self {
            id: flow.id.to_string(),
            name: flow.name,
            channel_ids: flow.channel_ids.iter().map(Uuid::to_string).collect(),
            definition: flow.definition,
            position: flow.position,
            enabled: flow.enabled,
            version: flow.version,
        }
    }
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[schema(as = BotFlowInput)]
#[serde(deny_unknown_fields)]
pub(crate) struct FlowInput {
    #[schema(example = "Atendimento WhatsApp")]
    pub(crate) name: String,
    #[serde(default)]
    pub(crate) channel_ids: Vec<String>,
    pub(crate) definition: FlowDefinition,
    #[serde(default)]
    pub(crate) position: i32,
    pub(crate) enabled: bool,
    #[serde(default)]
    pub(crate) version: Option<u32>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = BotStepResponse)]
pub(crate) struct StepResponse {
    pub(crate) position: i32,
    #[schema(example = "choice")]
    pub(crate) kind: String,
    pub(crate) input: Option<String>,
    #[schema(value_type = Option<Object>)]
    pub(crate) output: Option<Value>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = BotSessionResponse)]
pub(crate) struct SessionResponse {
    pub(crate) id: String,
    pub(crate) flow_id: String,
    #[schema(example = "Atendimento WhatsApp")]
    pub(crate) flow_name: String,
    pub(crate) conversation_id: String,
    pub(crate) profile_key: Option<String>,
    #[schema(example = "handoff")]
    pub(crate) status: String,
    pub(crate) outcome_note: Option<String>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) started_at: DateTime<Utc>,
    #[schema(value_type = Option<String>, format = DateTime)]
    pub(crate) ended_at: Option<DateTime<Utc>>,
    pub(crate) steps: Vec<StepResponse>,
}

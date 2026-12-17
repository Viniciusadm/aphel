use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;
use uuid::Uuid;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Snapshot {
    pub(crate) text: String,
    pub(crate) scope_kind: String,
    pub(crate) scope_id: String,
}

#[derive(Debug, Clone)]
pub(crate) struct Rule {
    pub(crate) id: Uuid,
    pub(crate) text: String,
    pub(crate) scope_kind: String,
    pub(crate) scope_id: String,
    pub(crate) package_key: Option<String>,
    pub(crate) source_record_type: Option<String>,
    pub(crate) source_record_id: Option<String>,
    pub(crate) created_by: Option<String>,
    pub(crate) updated_by: Option<String>,
    pub(crate) used_count: u64,
    pub(crate) last_used_at: Option<DateTime<Utc>>,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
    pub(crate) removed: bool,
}

impl Rule {
    pub(crate) fn snapshot(&self) -> Snapshot {
        Snapshot {
            text: self.text.clone(),
            scope_kind: self.scope_kind.clone(),
            scope_id: self.scope_id.clone(),
        }
    }
}

#[derive(Debug, Clone)]
pub(crate) struct Change {
    pub(crate) id: Uuid,
    pub(crate) rule_id: Uuid,
    pub(crate) action: String,
    pub(crate) before: Option<Snapshot>,
    pub(crate) after: Option<Snapshot>,
    pub(crate) changed_by: Option<String>,
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone)]
pub(crate) struct Use {
    pub(crate) kind: String,
    pub(crate) item_id: String,
    pub(crate) title: String,
    pub(crate) task: String,
    pub(crate) times: u32,
    pub(crate) last_used_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct KnowledgeRuleInput {
    #[schema(example = "Não prometa prazo ao cliente")]
    pub(crate) text: String,
    #[schema(example = "all")]
    pub(crate) scope_kind: String,
    #[serde(default)]
    pub(crate) scope_id: Option<String>,
    #[serde(default)]
    pub(crate) record_type: Option<String>,
    #[serde(default)]
    pub(crate) record_id: Option<String>,
    #[serde(default)]
    pub(crate) confirmed: bool,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeScopeResponse {
    #[schema(example = "agent")]
    pub(crate) kind: String,
    #[schema(example = "Agente")]
    pub(crate) label: String,
    pub(crate) targets: Vec<KnowledgeTargetResponse>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeTargetResponse {
    pub(crate) id: String,
    pub(crate) label: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeRuleResponse {
    pub(crate) id: String,
    pub(crate) text: String,
    #[schema(example = "all")]
    pub(crate) scope_kind: String,
    pub(crate) scope_id: Option<String>,
    #[schema(example = "Toda a IA")]
    pub(crate) scope_label: String,
    pub(crate) scope_missing: bool,
    pub(crate) from_package: bool,
    pub(crate) source_record_type: Option<String>,
    pub(crate) source_record_id: Option<String>,
    pub(crate) created_by: Option<String>,
    pub(crate) created_by_name: Option<String>,
    pub(crate) updated_by_name: Option<String>,
    pub(crate) used_count: u64,
    #[schema(value_type = Option<String>, format = "date-time")]
    pub(crate) last_used_at: Option<DateTime<Utc>>,
    #[schema(value_type = String, format = "date-time")]
    pub(crate) created_at: DateTime<Utc>,
    #[schema(value_type = String, format = "date-time")]
    pub(crate) updated_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct RuleSnapshotResponse {
    pub(crate) text: String,
    pub(crate) scope_label: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct RuleChangeResponse {
    pub(crate) id: String,
    pub(crate) rule_id: String,
    #[schema(example = "created")]
    pub(crate) action: String,
    pub(crate) before: Option<RuleSnapshotResponse>,
    pub(crate) after: Option<RuleSnapshotResponse>,
    pub(crate) changed_by_name: Option<String>,
    #[schema(value_type = String, format = "date-time")]
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) can_undo: bool,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeUseResponse {
    #[schema(example = "rule")]
    pub(crate) kind: String,
    pub(crate) id: String,
    pub(crate) title: String,
    pub(crate) path: Option<String>,
    pub(crate) task: Option<String>,
    pub(crate) times: u32,
    #[schema(value_type = String, format = "date-time")]
    pub(crate) last_used_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeItemResponse {
    #[schema(example = "procedure")]
    pub(crate) kind: String,
    #[schema(example = "article")]
    pub(crate) origin: String,
    pub(crate) id: String,
    pub(crate) title: String,
    pub(crate) text: String,
    pub(crate) scope: Option<String>,
    #[schema(value_type = Option<String>, format = "date-time")]
    pub(crate) updated_at: Option<DateTime<Utc>>,
    pub(crate) path: Option<String>,
}

impl From<aphel_sdk::ai_knowledge::KnowledgeItem> for KnowledgeItemResponse {
    fn from(item: aphel_sdk::ai_knowledge::KnowledgeItem) -> Self {
        Self {
            kind: item.kind.to_owned(),
            origin: item.origin.to_owned(),
            id: item.id,
            title: item.title,
            text: item.text,
            scope: item.scope,
            updated_at: item.updated_at,
            path: item.path,
        }
    }
}

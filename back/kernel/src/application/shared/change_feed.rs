use chrono::{DateTime, NaiveDateTime, Utc};
use serde::Serialize;
use serde_json::Value;
use utoipa::ToSchema;

pub const CHANGES_CONSUMER: &str = "kernel.record_changes";
pub const CHANGES_PRUNE_JOB: &str = "record_changes.prune";
pub const CHANGES_PRUNE_CRON: &str = "0 20 * * * *";
pub const CHANGES_RETENTION_HOURS: i64 = 24;
pub const CHANGES_MAX_PAGE: u32 = 500;
pub const MAX_FIELDS: usize = 100;
pub const CHANGE_AUDIENCE_KEY: &str = "audience_user_id";
pub const MAX_EVENT_PREFIXES: usize = 10;

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ChangeFilter {
    pub record_types: Vec<String>,
    pub event_prefixes: Vec<String>,
    pub audience: Option<String>,
}

#[derive(Debug, Clone)]
pub struct NewChange {
    pub event_id: String,
    pub event_type: String,
    pub record_type: Option<String>,
    pub record_id: Option<String>,
    pub audience_user_id: Option<String>,
    pub fields: Vec<String>,
    pub occurred_at: NaiveDateTime,
}

#[derive(Debug, Clone)]
pub struct StoredChange {
    pub seq: u64,
    pub event_type: String,
    pub record_type: Option<String>,
    pub record_id: Option<String>,
    pub fields: Vec<String>,
    pub occurred_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub struct ChangeResponse {
    pub seq: u64,
    pub event_type: String,
    pub record_type: Option<String>,
    pub record_id: Option<String>,
    pub fields: Vec<String>,
    pub occurred_at: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub struct ChangesPage {
    pub data: Vec<ChangeResponse>,
    pub next: u64,
    pub reset: bool,
}

pub fn change_audience(payload: &Value) -> Option<String> {
    payload
        .get(CHANGE_AUDIENCE_KEY)
        .and_then(Value::as_str)
        .filter(|value| uuid::Uuid::parse_str(value).is_ok())
        .map(str::to_owned)
}

pub fn changed_fields(payload: &Value) -> Vec<String> {
    payload
        .get("changes")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|change| change.get("field").and_then(Value::as_str))
        .map(str::to_owned)
        .take(MAX_FIELDS)
        .collect()
}

impl From<StoredChange> for ChangeResponse {
    fn from(change: StoredChange) -> Self {
        Self {
            seq: change.seq,
            event_type: change.event_type,
            record_type: change.record_type,
            record_id: change.record_id,
            fields: change.fields,
            occurred_at: change
                .occurred_at
                .to_rfc3339_opts(chrono::SecondsFormat::Micros, true),
        }
    }
}

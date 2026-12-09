use chrono::{DateTime, Utc};
use serde_json::Value;
use uuid::Uuid;

pub(crate) const FILE_ERROR: &str = "error";
pub(crate) const FILING_WAITING: &str = "waiting";
pub(crate) const FILING_MOVED: &str = "moved";
pub(crate) const FILING_FAILED: &str = "failed";
pub(crate) const FILING_SKIPPED: &str = "skipped";
pub(crate) const REQUEST_PENDING: &str = "pending";
pub(crate) const REQUEST_CLAIMED: &str = "claimed";
pub(crate) const REQUEST_DONE: &str = "done";
pub(crate) const REQUEST_FAILED: &str = "failed";
pub(crate) const REQUEST_EXPIRED: &str = "expired";

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Connector {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) token_prefix: String,
    pub(crate) sources: Vec<String>,
    pub(crate) agent_version: Option<String>,
    pub(crate) agent_host: Option<String>,
    pub(crate) last_seen_at: Option<DateTime<Utc>>,
    pub(crate) created_by: Option<String>,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Folder {
    pub(crate) id: Uuid,
    pub(crate) connector_id: Uuid,
    pub(crate) name: String,
    pub(crate) path: String,
    pub(crate) intake: String,
    pub(crate) include_subfolders: bool,
    pub(crate) filing: Option<Filing>,
    pub(crate) enabled: bool,
    pub(crate) position: i32,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Filing {
    pub(crate) root: String,
    pub(crate) accepted: Option<String>,
    pub(crate) unaccepted: Option<String>,
}

#[derive(Debug, Clone, Default, PartialEq)]
pub(crate) struct FilingState {
    pub(crate) status: Option<String>,
    pub(crate) target: Option<String>,
    pub(crate) root: Option<String>,
    pub(crate) message: Option<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct ReceivedFile {
    pub(crate) id: Uuid,
    pub(crate) connector_id: Uuid,
    pub(crate) folder_id: Option<Uuid>,
    pub(crate) relative_path: String,
    pub(crate) checksum: String,
    pub(crate) size: u64,
    pub(crate) file_id: Option<Uuid>,
    pub(crate) status: String,
    pub(crate) message: Option<String>,
    pub(crate) record_type: Option<String>,
    pub(crate) record_id: Option<String>,
    pub(crate) filing: FilingState,
    pub(crate) received_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Request {
    pub(crate) id: Uuid,
    pub(crate) connector_id: Option<Uuid>,
    pub(crate) source: String,
    pub(crate) query: String,
    pub(crate) params: Value,
    pub(crate) status: String,
    pub(crate) result: Option<Value>,
    pub(crate) error: Option<String>,
    pub(crate) claimed_by: Option<Uuid>,
    pub(crate) requested_at: DateTime<Utc>,
    pub(crate) finished_at: Option<DateTime<Utc>>,
}

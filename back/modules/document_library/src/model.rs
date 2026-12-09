use chrono::{DateTime, NaiveDate, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;
use uuid::Uuid;

pub(crate) const VALIDITY_NONE: &str = "none";
pub(crate) const VALIDITY_FIXED: &str = "fixed_days";
pub(crate) const VALIDITY_DOCUMENT: &str = "from_document";
pub(crate) const VALIDITIES: [&str; 3] = [VALIDITY_NONE, VALIDITY_FIXED, VALIDITY_DOCUMENT];

pub(crate) const VERSION_REPLACE: &str = "replace";
pub(crate) const VERSION_SEQUENCE: &str = "sequence";
pub(crate) const VERSION_PERIOD: &str = "period";
pub(crate) const VERSIONINGS: [&str; 3] = [VERSION_REPLACE, VERSION_SEQUENCE, VERSION_PERIOD];

pub(crate) const STATUS_VALID: &str = "valid";
pub(crate) const STATUS_EXPIRED: &str = "expired";
pub(crate) const STATUS_REPLACED: &str = "replaced";

pub(crate) const SOURCE_UPLOAD: &str = "upload";
pub(crate) const SOURCE_CONNECTOR: &str = "connector";
pub(crate) const SOURCE_PLUGIN: &str = "plugin";

pub(crate) const INBOX_OPEN: &str = "open";
pub(crate) const INBOX_RESOLVED: &str = "resolved";
pub(crate) const INBOX_DISCARDED: &str = "discarded";

pub(crate) const REASON_UNRECOGNIZED: &str = "unrecognized";
pub(crate) const REASON_OWNER_NOT_FOUND: &str = "owner_not_found";
pub(crate) const REASON_INCOMPLETE: &str = "incomplete";
pub(crate) const REASON_OLDER: &str = "older_version";
pub(crate) const REASON_SAME_DATE: &str = "same_date";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[schema(as = DocumentRuleScope)]
#[serde(rename_all = "snake_case")]
pub(crate) enum RuleScope {
    Header,
    Line,
    Anywhere,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[schema(as = DocumentRule)]
pub(crate) struct Rule {
    pub(crate) scope: RuleScope,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) line: Option<u32>,
    pub(crate) text: String,
    #[serde(default = "yes")]
    pub(crate) required: bool,
}

fn yes() -> bool {
    true
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[schema(as = DocumentExtraction)]
pub(crate) struct Extraction {
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) issued: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) expires: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) period: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) year: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) identifier: Vec<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct DocumentType {
    pub(crate) id: Uuid,
    pub(crate) key: String,
    pub(crate) name: String,
    pub(crate) group_name: String,
    pub(crate) record_types: Vec<String>,
    pub(crate) name_pattern: String,
    pub(crate) validity: String,
    pub(crate) validity_days: Option<u32>,
    pub(crate) versioning: String,
    pub(crate) owner_by_root: bool,
    pub(crate) rules: Vec<Rule>,
    pub(crate) extraction: Extraction,
    pub(crate) position: i32,
    pub(crate) is_active: bool,
    pub(crate) is_expected: bool,
    pub(crate) warn_days: u32,
    pub(crate) portal_roles: Vec<String>,
    pub(crate) request_assignee_field: Option<String>,
    pub(crate) request_service: Option<String>,
    pub(crate) tracking_field: Option<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Document {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) document_type_id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) period: Option<NaiveDate>,
    pub(crate) identifier: Option<String>,
    pub(crate) issued_on: Option<NaiveDate>,
    pub(crate) expires_on: Option<NaiveDate>,
    pub(crate) status: String,
    pub(crate) file_id: Uuid,
    pub(crate) checksum: String,
    pub(crate) size: u64,
    pub(crate) source: String,
    pub(crate) source_detail: Option<String>,
    pub(crate) replaced_by: Option<Uuid>,
    pub(crate) notes: Option<String>,
    pub(crate) created_by: Option<String>,
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct InboxItem {
    pub(crate) id: Uuid,
    pub(crate) file_id: Uuid,
    pub(crate) file_name: String,
    pub(crate) checksum: String,
    pub(crate) source: String,
    pub(crate) source_detail: Option<String>,
    pub(crate) reason: String,
    pub(crate) detail: Option<String>,
    pub(crate) document_type_id: Option<Uuid>,
    pub(crate) record_type: Option<String>,
    pub(crate) record_id: Option<Uuid>,
    pub(crate) found_identifier: Option<String>,
    pub(crate) detected: Value,
    pub(crate) existing_document_id: Option<Uuid>,
    pub(crate) status: String,
    pub(crate) resolved_document_id: Option<Uuid>,
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct OwnerRule {
    pub(crate) id: Uuid,
    pub(crate) pattern: String,
    pub(crate) record_type: String,
    pub(crate) field: String,
    pub(crate) position: i32,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Download {
    pub(crate) id: Uuid,
    pub(crate) document_id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) file_name: String,
    pub(crate) user_id: Option<String>,
    pub(crate) customer_name: Option<String>,
    pub(crate) ip: Option<String>,
    pub(crate) downloaded_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct DownloadFilter {
    pub(crate) record_id: Option<Uuid>,
    pub(crate) user_id: Option<String>,
    pub(crate) customers_only: bool,
    pub(crate) from: Option<DateTime<Utc>>,
    pub(crate) until: Option<DateTime<Utc>>,
}

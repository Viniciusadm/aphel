use chrono::{DateTime, NaiveDate, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::ToSchema;

use crate::model::{Document, DocumentType, Extraction, InboxItem, OwnerRule, Rule};
use crate::recognize::Detected;
use crate::service::TypeInput;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = DocumentTypeRequest)]
#[serde(deny_unknown_fields)]
pub(crate) struct TypeRequest {
    #[schema(example = "cnd")]
    pub(crate) key: String,
    #[schema(example = "CND - Receita Federal")]
    pub(crate) name: String,
    #[schema(example = "Certidões")]
    pub(crate) group_name: String,
    #[schema(example = json!(["organizations.organization"]))]
    pub(crate) record_types: Vec<String>,
    #[schema(example = "Cert_CND_{DDMMAA}.pdf")]
    pub(crate) name_pattern: String,
    #[schema(example = "from_document")]
    pub(crate) validity: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) validity_days: Option<u32>,
    #[schema(example = "replace")]
    pub(crate) versioning: String,
    #[serde(default)]
    pub(crate) owner_by_root: bool,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) rules: Vec<Rule>,
    #[serde(default, skip_serializing_if = "is_empty_extraction")]
    pub(crate) extraction: Extraction,
    #[serde(default)]
    pub(crate) position: i32,
    #[serde(default = "active")]
    pub(crate) is_active: bool,
    #[serde(default)]
    pub(crate) is_expected: bool,
    #[serde(default = "warn_window")]
    pub(crate) warn_days: u32,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) portal_roles: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    #[schema(example = "account_manager")]
    pub(crate) request_assignee_field: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) request_service: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    #[schema(example = "tracked_documents")]
    pub(crate) tracking_field: Option<String>,
}

fn warn_window() -> u32 {
    30
}

fn active() -> bool {
    true
}

fn is_empty_extraction(extraction: &Extraction) -> bool {
    extraction == &Extraction::default()
}

impl From<DocumentType> for TypeRequest {
    fn from(kind: DocumentType) -> Self {
        Self {
            key: kind.key,
            name: kind.name,
            group_name: kind.group_name,
            record_types: kind.record_types,
            name_pattern: kind.name_pattern,
            validity: kind.validity,
            validity_days: kind.validity_days,
            versioning: kind.versioning,
            owner_by_root: kind.owner_by_root,
            rules: kind.rules,
            extraction: kind.extraction,
            position: kind.position,
            is_active: kind.is_active,
            is_expected: kind.is_expected,
            warn_days: kind.warn_days,
            portal_roles: kind.portal_roles,
            request_assignee_field: kind.request_assignee_field,
            request_service: kind.request_service,
            tracking_field: kind.tracking_field,
        }
    }
}

impl From<TypeRequest> for TypeInput {
    fn from(request: TypeRequest) -> Self {
        Self {
            key: request.key.trim().to_owned(),
            name: request.name,
            group_name: request.group_name,
            record_types: request.record_types,
            name_pattern: request.name_pattern,
            validity: request.validity,
            validity_days: request.validity_days,
            versioning: request.versioning,
            owner_by_root: request.owner_by_root,
            rules: request.rules,
            extraction: request.extraction,
            position: request.position,
            is_active: request.is_active,
            is_expected: request.is_expected,
            warn_days: request.warn_days,
            portal_roles: request.portal_roles,
            request_assignee_field: request.request_assignee_field,
            request_service: request.request_service,
            tracking_field: request.tracking_field,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentTypeResponse)]
pub(crate) struct TypeResponse {
    pub(crate) id: String,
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

impl From<DocumentType> for TypeResponse {
    fn from(kind: DocumentType) -> Self {
        Self {
            id: kind.id.to_string(),
            key: kind.key,
            name: kind.name,
            group_name: kind.group_name,
            record_types: kind.record_types,
            name_pattern: kind.name_pattern,
            validity: kind.validity,
            validity_days: kind.validity_days,
            versioning: kind.versioning,
            owner_by_root: kind.owner_by_root,
            rules: kind.rules,
            extraction: kind.extraction,
            position: kind.position,
            is_active: kind.is_active,
            is_expected: kind.is_expected,
            warn_days: kind.warn_days,
            portal_roles: kind.portal_roles,
            request_assignee_field: kind.request_assignee_field,
            request_service: kind.request_service,
            tracking_field: kind.tracking_field,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[schema(as = DocumentOwnerRule)]
#[serde(deny_unknown_fields)]
pub(crate) struct OwnerRuleItem {
    #[schema(example = r"(?:^|/)[^/]* - (?<value>\d+)(?:/|$)")]
    pub(crate) pattern: String,
    #[schema(example = "organizations.organization")]
    pub(crate) record_type: String,
    #[schema(example = "client_code")]
    pub(crate) field: String,
}

impl From<OwnerRule> for OwnerRuleItem {
    fn from(rule: OwnerRule) -> Self {
        Self {
            pattern: rule.pattern,
            record_type: rule.record_type,
            field: rule.field,
        }
    }
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[schema(as = DocumentOwnerRulesRequest)]
#[serde(deny_unknown_fields)]
pub(crate) struct OwnerRulesRequest {
    pub(crate) rules: Vec<OwnerRuleItem>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentOwner)]
pub(crate) struct OwnerResponse {
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) title: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = LibraryDocumentResponse)]
pub(crate) struct DocumentResponse {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) document_type_id: String,
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) period: Option<NaiveDate>,
    pub(crate) identifier: Option<String>,
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) issued_on: Option<NaiveDate>,
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) expires_on: Option<NaiveDate>,
    #[schema(example = "valid")]
    pub(crate) status: String,
    pub(crate) size: u64,
    #[schema(example = "connector")]
    pub(crate) source: String,
    pub(crate) source_detail: Option<String>,
    pub(crate) replaced_by: Option<String>,
    pub(crate) notes: Option<String>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) created_at: DateTime<Utc>,
}

impl From<Document> for DocumentResponse {
    fn from(document: Document) -> Self {
        Self {
            id: document.id.to_string(),
            name: document.name,
            document_type_id: document.document_type_id.to_string(),
            record_type: document.record_type,
            record_id: document.record_id.to_string(),
            period: document.period,
            identifier: document.identifier,
            issued_on: document.issued_on,
            expires_on: document.expires_on,
            status: document.status,
            size: document.size,
            source: document.source,
            source_detail: document.source_detail,
            replaced_by: document.replaced_by.map(|id| id.to_string()),
            notes: document.notes,
            created_at: document.created_at,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = LibraryRecordDocumentsResponse)]
pub(crate) struct RecordDocumentsResponse {
    pub(crate) types: Vec<TypeResponse>,
    pub(crate) documents: Vec<DocumentResponse>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentInboxItemResponse)]
pub(crate) struct InboxItemResponse {
    pub(crate) id: String,
    pub(crate) file_name: String,
    #[schema(example = "connector")]
    pub(crate) source: String,
    pub(crate) source_detail: Option<String>,
    #[schema(example = "owner_not_found")]
    pub(crate) reason: String,
    pub(crate) detail: Option<String>,
    pub(crate) document_type_id: Option<String>,
    pub(crate) owner: Option<OwnerResponse>,
    pub(crate) found_identifier: Option<String>,
    #[schema(value_type = Object)]
    pub(crate) detected: Value,
    pub(crate) existing_document_id: Option<String>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) created_at: DateTime<Utc>,
}

impl InboxItemResponse {
    pub(crate) fn new(item: InboxItem, owner_title: Option<String>) -> Self {
        let owner = match (item.record_type, item.record_id) {
            (Some(record_type), Some(record_id)) => Some(OwnerResponse {
                record_type,
                record_id: record_id.to_string(),
                title: owner_title,
            }),
            _ => None,
        };
        Self {
            id: item.id.to_string(),
            file_name: item.file_name,
            source: item.source,
            source_detail: item.source_detail,
            reason: item.reason,
            detail: item.detail,
            document_type_id: item.document_type_id.map(|id| id.to_string()),
            owner,
            found_identifier: item.found_identifier,
            detected: item.detected,
            existing_document_id: item.existing_document_id.map(|id| id.to_string()),
            created_at: item.created_at,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentInboxCountResponse)]
pub(crate) struct InboxCountResponse {
    pub(crate) open: i64,
}

#[derive(Debug, Clone, Default, Deserialize, ToSchema)]
#[schema(as = DocumentMetadataRequest)]
#[serde(deny_unknown_fields)]
pub(crate) struct MetadataRequest {
    #[serde(default)]
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) issued_on: Option<NaiveDate>,
    #[serde(default)]
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) expires_on: Option<NaiveDate>,
    #[serde(default)]
    #[schema(example = "2026-08-01")]
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) period: Option<NaiveDate>,
    #[serde(default)]
    pub(crate) year: Option<i32>,
    #[serde(default)]
    pub(crate) identifier: Option<String>,
}

impl From<MetadataRequest> for Detected {
    fn from(request: MetadataRequest) -> Self {
        Self {
            issued_on: request.issued_on,
            expires_on: request.expires_on,
            period: request.period,
            year: request.year,
            identifier: request
                .identifier
                .map(|value| value.trim().to_owned())
                .filter(|value| !value.is_empty()),
        }
    }
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[schema(as = DocumentResolveRequest)]
#[serde(deny_unknown_fields)]
pub(crate) struct ResolveRequest {
    pub(crate) document_type_id: String,
    #[schema(example = "organizations.organization")]
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    #[serde(default)]
    pub(crate) metadata: MetadataRequest,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentUploadResponse)]
pub(crate) struct UploadResponse {
    #[schema(example = "stored")]
    pub(crate) outcome: String,
    pub(crate) document: Option<DocumentResponse>,
    pub(crate) pending: Option<InboxItemResponse>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentTestResponse)]
pub(crate) struct TestResponse {
    pub(crate) text_excerpt: Option<String>,
    pub(crate) document_type_id: Option<String>,
    pub(crate) document_type_name: Option<String>,
    #[schema(example = "text")]
    pub(crate) matched_by: Option<String>,
    pub(crate) rules_match: Option<bool>,
    pub(crate) owner: Option<OwnerResponse>,
    pub(crate) identifiers: Vec<String>,
    #[schema(value_type = Object)]
    pub(crate) detected: Value,
    pub(crate) file_name: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentMatrixCell)]
pub(crate) struct MatrixCellResponse {
    pub(crate) document_type_id: String,
    #[schema(example = "due_15")]
    pub(crate) situation: String,
    pub(crate) document_id: Option<String>,
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) expires_on: Option<chrono::NaiveDate>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentMatrixRow)]
pub(crate) struct MatrixRowResponse {
    pub(crate) record_id: String,
    pub(crate) title: String,
    pub(crate) cells: Vec<MatrixCellResponse>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentDownload)]
pub(crate) struct DownloadResponse {
    pub(crate) id: String,
    pub(crate) document_id: String,
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) record_title: Option<String>,
    pub(crate) file_name: String,
    pub(crate) user_id: Option<String>,
    pub(crate) customer_name: Option<String>,
    pub(crate) ip: Option<String>,
    pub(crate) downloaded_at: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentInboxText)]
pub(crate) struct InboxTextResponse {
    pub(crate) text: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
#[schema(as = DocumentReprocessed)]
pub(crate) struct ReprocessedResponse {
    pub(crate) stored: u64,
    pub(crate) pending: u64,
}

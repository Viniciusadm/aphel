use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use utoipa::ToSchema;

use crate::model::{Connector, FILING_WAITING, Filing, Folder, ReceivedFile};
use crate::service::{self, AgentConfig, FilingInput, FolderInput, Intake, Source};

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct FolderFiling {
    #[schema(example = "D:\\Clientes")]
    pub(crate) root: String,
    #[serde(default)]
    #[schema(example = "{owner.tax_id|digits}\\{name}")]
    pub(crate) accepted: Option<String>,
    #[serde(default)]
    #[schema(example = "Nao reconhecidos\\{year}-{month}\\{original}")]
    pub(crate) unaccepted: Option<String>,
}

impl From<Filing> for FolderFiling {
    fn from(filing: Filing) -> Self {
        Self {
            root: filing.root,
            accepted: filing.accepted,
            unaccepted: filing.unaccepted,
        }
    }
}

impl From<FolderFiling> for FilingInput {
    fn from(filing: FolderFiling) -> Self {
        Self {
            root: filing.root,
            accepted: filing.accepted,
            unaccepted: filing.unaccepted,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct FolderResponse {
    pub(crate) id: String,
    #[schema(example = "Documentos dos clientes")]
    pub(crate) name: String,
    #[schema(example = "D:\\Documentos")]
    pub(crate) path: String,
    #[schema(example = "document_library.documents")]
    pub(crate) intake: String,
    pub(crate) include_subfolders: bool,
    pub(crate) filing: Option<FolderFiling>,
    pub(crate) enabled: bool,
}

impl From<Folder> for FolderResponse {
    fn from(folder: Folder) -> Self {
        Self {
            id: folder.id.to_string(),
            name: folder.name,
            path: folder.path,
            intake: folder.intake,
            include_subfolders: folder.include_subfolders,
            filing: folder.filing.map(Into::into),
            enabled: folder.enabled,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ConnectorResponse {
    pub(crate) id: String,
    #[schema(example = "Servidor de arquivos")]
    pub(crate) name: String,
    #[schema(example = "apc_1a2b3c4d")]
    pub(crate) token_prefix: String,
    pub(crate) online: bool,
    #[schema(example = json!(["erp"]))]
    pub(crate) sources: Vec<String>,
    pub(crate) agent_version: Option<String>,
    pub(crate) agent_host: Option<String>,
    #[schema(value_type = Option<String>, format = DateTime)]
    pub(crate) last_seen_at: Option<DateTime<Utc>>,
    pub(crate) folders: Vec<FolderResponse>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) created_at: DateTime<Utc>,
}

impl ConnectorResponse {
    pub(crate) fn new(connector: Connector, folders: Vec<Folder>) -> Self {
        Self {
            online: service::is_online(&connector),
            id: connector.id.to_string(),
            name: connector.name,
            token_prefix: connector.token_prefix,
            sources: connector.sources,
            agent_version: connector.agent_version,
            agent_host: connector.agent_host,
            last_seen_at: connector.last_seen_at,
            folders: folders.into_iter().map(Into::into).collect(),
            created_at: connector.created_at,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ConnectorWithToken {
    pub(crate) connector: ConnectorResponse,
    #[schema(example = "apc_1a2b3c4d…")]
    pub(crate) token: String,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct ConnectorRequest {
    #[schema(example = "Servidor de arquivos")]
    pub(crate) name: String,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct FolderRequest {
    #[serde(default)]
    pub(crate) id: Option<String>,
    pub(crate) name: String,
    pub(crate) path: String,
    pub(crate) intake: String,
    #[serde(default)]
    pub(crate) include_subfolders: bool,
    #[serde(default)]
    pub(crate) filing: Option<FolderFiling>,
    #[serde(default = "enabled_default")]
    pub(crate) enabled: bool,
}

fn enabled_default() -> bool {
    true
}

impl From<FolderRequest> for FolderInput {
    fn from(request: FolderRequest) -> Self {
        Self {
            id: request.id,
            name: request.name,
            path: request.path,
            intake: request.intake,
            include_subfolders: request.include_subfolders,
            filing: request.filing.map(Into::into),
            enabled: request.enabled,
        }
    }
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct FoldersRequest {
    pub(crate) folders: Vec<FolderRequest>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct ReceivedFileResponse {
    pub(crate) id: String,
    pub(crate) folder_id: Option<String>,
    #[schema(example = "2026/contrato.pdf")]
    pub(crate) relative_path: String,
    pub(crate) checksum: String,
    pub(crate) size: u64,
    pub(crate) file_id: Option<String>,
    #[schema(example = "accepted")]
    pub(crate) status: String,
    pub(crate) message: Option<String>,
    pub(crate) record_type: Option<String>,
    pub(crate) record_id: Option<String>,
    #[schema(example = "moved")]
    pub(crate) filing_status: Option<String>,
    pub(crate) filing_path: Option<String>,
    pub(crate) filing_message: Option<String>,
    pub(crate) move_to: Option<MoveInstruction>,
    #[schema(value_type = String, format = DateTime)]
    pub(crate) received_at: DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct MoveInstruction {
    #[schema(example = "D:\\Clientes")]
    pub(crate) root: String,
    #[schema(example = "D:\\Clientes\\12345678000190\\CND Federal 2026-11.pdf")]
    pub(crate) path: String,
}

impl From<ReceivedFile> for ReceivedFileResponse {
    fn from(file: ReceivedFile) -> Self {
        let move_to = match (&file.filing.status, &file.filing.root, &file.filing.target) {
            (Some(status), Some(root), Some(path)) if status == FILING_WAITING => {
                Some(MoveInstruction {
                    root: root.clone(),
                    path: path.clone(),
                })
            }
            _ => None,
        };
        Self {
            id: file.id.to_string(),
            folder_id: file.folder_id.map(|id| id.to_string()),
            relative_path: file.relative_path,
            checksum: file.checksum,
            size: file.size,
            file_id: file.file_id.map(|id| id.to_string()),
            status: file.status,
            message: file.message,
            record_type: file.record_type,
            record_id: file.record_id,
            filing_status: file.filing.status,
            filing_path: file.filing.target,
            filing_message: file.filing.message,
            move_to,
            received_at: file.received_at,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct IntakeResponse {
    #[schema(example = "document_library.documents")]
    pub(crate) key: String,
    #[schema(example = "Biblioteca de documentos")]
    pub(crate) label: String,
    #[schema(example = json!(["pdf"]))]
    pub(crate) extensions: Vec<String>,
    pub(crate) source: Option<String>,
}

impl From<Intake> for IntakeResponse {
    fn from(intake: Intake) -> Self {
        Self {
            label: intake
                .declaration
                .label
                .or(intake.title)
                .unwrap_or_else(|| intake.key.clone()),
            key: intake.key,
            extensions: intake.declaration.extensions,
            source: intake.source,
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct SourceResponse {
    #[schema(example = "erp")]
    pub(crate) key: String,
    #[schema(example = "ERP")]
    pub(crate) label: String,
    #[schema(example = "firebird")]
    pub(crate) kind: String,
    pub(crate) queries: Vec<String>,
}

impl From<Source> for SourceResponse {
    fn from(source: Source) -> Self {
        Self {
            label: source
                .declaration
                .label
                .clone()
                .or(source.title)
                .unwrap_or_else(|| source.key.clone()),
            key: source.key,
            kind: source.declaration.kind,
            queries: source
                .declaration
                .queries
                .into_iter()
                .map(|query| query.key)
                .collect(),
        }
    }
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AgentFolder {
    pub(crate) id: String,
    pub(crate) path: String,
    pub(crate) include_subfolders: bool,
    #[schema(example = json!(["pdf", "xml"]))]
    pub(crate) extensions: Vec<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AgentQuery {
    pub(crate) key: String,
    pub(crate) statement: String,
    pub(crate) params: Vec<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AgentSource {
    pub(crate) key: String,
    pub(crate) kind: String,
    pub(crate) queries: Vec<AgentQuery>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AgentConfigResponse {
    pub(crate) connector_id: String,
    pub(crate) name: String,
    pub(crate) poll_seconds: u32,
    pub(crate) folders: Vec<AgentFolder>,
    pub(crate) sources: Vec<AgentSource>,
}

impl From<AgentConfig> for AgentConfigResponse {
    fn from(config: AgentConfig) -> Self {
        Self {
            connector_id: config.connector.id.to_string(),
            name: config.connector.name,
            poll_seconds: service::POLL_SECONDS,
            folders: config
                .folders
                .into_iter()
                .map(|(folder, extensions)| AgentFolder {
                    id: folder.id.to_string(),
                    path: folder.path,
                    include_subfolders: folder.include_subfolders,
                    extensions,
                })
                .collect(),
            sources: config
                .sources
                .into_iter()
                .map(|source| AgentSource {
                    key: source.key,
                    kind: source.declaration.kind,
                    queries: source
                        .declaration
                        .queries
                        .into_iter()
                        .map(|query| AgentQuery {
                            key: query.key,
                            statement: query.statement,
                            params: query.params,
                        })
                        .collect(),
                })
                .collect(),
        }
    }
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct HeartbeatRequest {
    #[serde(default)]
    #[schema(example = "0.1.0")]
    pub(crate) version: Option<String>,
    #[serde(default)]
    #[schema(example = "CAC-GFIN-ASSINA")]
    pub(crate) host: Option<String>,
    #[serde(default)]
    #[schema(example = json!(["erp"]))]
    pub(crate) sources: Vec<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AgentRequestResponse {
    pub(crate) id: String,
    #[schema(example = "erp")]
    pub(crate) source: String,
    #[schema(example = "companies")]
    pub(crate) query: String,
    pub(crate) statement: String,
    #[schema(value_type = Object)]
    pub(crate) params: Value,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct AgentResultRequest {
    #[serde(default)]
    #[schema(value_type = Option<Vec<Object>>)]
    pub(crate) rows: Option<Vec<Map<String, Value>>>,
    #[serde(default)]
    pub(crate) error: Option<String>,
}

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct FilingReportRequest {
    #[serde(default)]
    #[schema(example = "D:\\Clientes\\12345678000190\\CND Federal 2026-11 (2).pdf")]
    pub(crate) path: Option<String>,
    #[serde(default)]
    pub(crate) error: Option<String>,
}

use std::time::Duration;

use bytes::Bytes;
use chrono::Utc;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::filing;
use crate::model::{
    Connector, FILE_ERROR, FILING_FAILED, FILING_MOVED, FILING_SKIPPED, FILING_WAITING, Filing,
    FilingState, Folder, REQUEST_DONE, REQUEST_FAILED, REQUEST_PENDING, ReceivedFile, Request,
};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::connectors::{
    ACTOR_KIND, INTAKE_POINT, IntakeDeclaration, IntakeFile, IntakeOutcome, IntakeStatus,
    QueryDeclaration, QueryRequest, QueryResult, SOURCE_POINT, SourceDeclaration,
};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::files::{DetectedContent, detect_mime_type};
use aphel_sdk::platform::application::security::SecureTokens;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::{AccessScope, Permission};
use aphel_sdk::platform::infrastructure::auth::Sha256SecureTokens;
use aphel_sdk::points::UserId;

pub(crate) const RECORD_TYPE: &str = "connectors.connector";
pub(crate) const TOKEN_PREFIX: &str = "apc_";
pub(crate) const NOT_FOUND: &str = "connector_not_found";
pub(crate) const NAME_TAKEN: &str = "connector_name_taken";
pub(crate) const INVALID: &str = "connector_invalid";
pub(crate) const INVALID_TOKEN: &str = "connector_invalid_token";
pub(crate) const UNKNOWN_SOURCE: &str = "connector_unknown_source";
pub(crate) const UNKNOWN_QUERY: &str = "connector_unknown_query";
pub(crate) const OFFLINE: &str = "connector_offline";
pub(crate) const QUERY_TIMEOUT: &str = "connector_query_timeout";
pub(crate) const QUERY_FAILED: &str = "connector_query_failed";
pub(crate) const REQUEST_NOT_FOUND: &str = "connector_request_not_found";
pub(crate) const FILE_NOT_FOUND: &str = "connector_file_not_found";
pub(crate) const ONLINE_SECONDS: i64 = 120;
pub(crate) const POLL_SECONDS: u32 = 25;
const MAX_NAME_CHARS: usize = 120;
const MAX_PATH_CHARS: usize = 500;
const MAX_FOLDERS: usize = 50;
const MAX_ERROR_CHARS: usize = 1_000;
const DEFAULT_QUERY_SECONDS: u32 = 8;
pub(crate) const MAX_QUERY_SECONDS: u32 = 60;
pub(crate) const MAX_ROWS: usize = 10_000;
const FILE_LOG_DAYS: i64 = 180;
const REQUEST_LOG_DAYS: i64 = 7;

pub(crate) fn not_found() -> AppError {
    AppError::not_found_code(NOT_FOUND, "connector not found")
}

fn parse_id(id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id.trim()).map_err(|_| not_found())
}

pub(crate) fn require_manage(ctx: &Ctx<'_>) -> Result<(), AppError> {
    ctx.scope.require(&Permission::SETTINGS_MANAGE).map(|_| ())
}

fn truncate(text: &str, limit: usize) -> String {
    text.chars().take(limit).collect()
}

pub(crate) fn is_online(connector: &Connector) -> bool {
    connector
        .last_seen_at
        .is_some_and(|seen| Utc::now() - seen < chrono::Duration::seconds(ONLINE_SECONDS))
}

pub(crate) struct Intake {
    pub(crate) key: String,
    pub(crate) title: Option<String>,
    pub(crate) declaration: IntakeDeclaration,
    pub(crate) source: Option<String>,
}

pub(crate) fn intakes() -> Vec<Intake> {
    aphel_sdk::platform::modules::app()
        .runtime_contributions(INTAKE_POINT)
        .into_iter()
        .map(|contribution| Intake {
            key: contribution.name.to_owned(),
            title: contribution.title.clone(),
            declaration: serde_json::from_value(contribution.data.clone()).unwrap_or(
                IntakeDeclaration {
                    label: None,
                    extensions: Vec::new(),
                },
            ),
            source: contribution.source.clone(),
        })
        .collect()
}

pub(crate) struct Source {
    pub(crate) key: String,
    pub(crate) title: Option<String>,
    pub(crate) declaration: SourceDeclaration,
}

pub(crate) fn sources() -> Vec<Source> {
    aphel_sdk::platform::modules::app()
        .runtime_contributions(SOURCE_POINT)
        .into_iter()
        .filter_map(|contribution| {
            Some(Source {
                key: contribution.name.to_owned(),
                title: contribution.title.clone(),
                declaration: serde_json::from_value(contribution.data.clone()).ok()?,
            })
        })
        .collect()
}

pub(crate) struct NewConnector {
    pub(crate) connector: Connector,
    pub(crate) token: String,
}

fn issue_token() -> Result<(String, String, String), AppError> {
    let issued = Sha256SecureTokens.issue()?;
    let secret = issued.token.expose().to_owned();
    let token = format!("{TOKEN_PREFIX}{secret}");
    let prefix = format!("{TOKEN_PREFIX}{}", &secret[..8]);
    Ok((token.clone(), prefix, Sha256SecureTokens.digest(&token)))
}

fn snapshot(connector: Option<&Connector>, folders: &[Folder]) -> Value {
    match connector {
        Some(connector) => json!({
            "name": connector.name,
            "folders": folders.iter().map(|folder| json!({
                "name": folder.name,
                "path": folder.path,
                "intake": folder.intake,
                "include_subfolders": folder.include_subfolders,
                "filing": folder.filing.as_ref().map(|filing| json!({
                    "root": filing.root,
                    "accepted": filing.accepted,
                    "unaccepted": filing.unaccepted,
                })),
                "enabled": folder.enabled,
            })).collect::<Vec<_>>(),
        }),
        None => Value::Null,
    }
}

async fn announce(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    event_type: &'static str,
    id: Uuid,
    changes: Vec<FieldChange>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(RECORD_TYPE), id),
            event_type,
            payload: json!({ "connector_id": id.to_string() }),
            changes,
            ip: None,
        },
    )
    .await
}

fn clean_name(name: &str) -> Result<String, AppError> {
    let name = name.trim();
    if name.is_empty() || name.chars().count() > MAX_NAME_CHARS {
        return Err(AppError::invalid_fields_code(
            INVALID,
            "invalid connector",
            vec![FieldViolation::new(
                "name",
                format!("write a name with up to {MAX_NAME_CHARS} characters"),
            )],
        ));
    }
    Ok(name.to_owned())
}

async fn ensure_free_name(ctx: &Ctx<'_>, name: &str, except: Option<Uuid>) -> Result<(), AppError> {
    if store::name_taken(ctx.pool(), name, except).await? {
        return Err(AppError::conflict_code(
            NAME_TAKEN,
            "another connector already uses this name",
        ));
    }
    Ok(())
}

pub(crate) async fn list(ctx: &Ctx<'_>) -> Result<Vec<(Connector, Vec<Folder>)>, AppError> {
    require_manage(ctx)?;
    let connectors = store::connectors(ctx.pool()).await?;
    let folders = store::folders(ctx.pool(), None).await?;
    Ok(connectors
        .into_iter()
        .map(|connector| {
            let own = folders
                .iter()
                .filter(|folder| folder.connector_id == connector.id)
                .cloned()
                .collect();
            (connector, own)
        })
        .collect())
}

pub(crate) async fn get(ctx: &Ctx<'_>, id: &str) -> Result<(Connector, Vec<Folder>), AppError> {
    require_manage(ctx)?;
    let id = parse_id(id)?;
    let connector = store::find_connector(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let folders = store::folders(ctx.pool(), Some(id)).await?;
    Ok((connector, folders))
}

pub(crate) async fn create(ctx: &Ctx<'_>, name: &str) -> Result<NewConnector, AppError> {
    require_manage(ctx)?;
    let name = clean_name(name)?;
    ensure_free_name(ctx, &name, None).await?;
    let (token, prefix, hash) = issue_token()?;
    let now = Utc::now();
    let connector = Connector {
        id: Uuid::now_v7(),
        name,
        token_prefix: prefix,
        sources: Vec::new(),
        agent_version: None,
        agent_host: None,
        last_seen_at: None,
        created_by: (!ctx.scope.is_system()).then(|| ctx.scope.user_id().as_str().to_owned()),
        created_at: now,
        updated_at: now,
    };
    let mut tx = ctx.begin().await?;
    store::insert_connector(&mut tx, &connector, &hash).await?;
    announce(
        ctx,
        &mut tx,
        "connector.created",
        connector.id,
        vec![FieldChange::new(
            "connector",
            Value::Null,
            snapshot(Some(&connector), &[]),
        )],
    )
    .await?;
    tx.commit().await?;
    Ok(NewConnector { connector, token })
}

pub(crate) async fn rename(ctx: &Ctx<'_>, id: &str, name: &str) -> Result<Connector, AppError> {
    let (before, folders) = get(ctx, id).await?;
    let name = clean_name(name)?;
    ensure_free_name(ctx, &name, Some(before.id)).await?;
    let mut tx = ctx.begin().await?;
    store::rename_connector(&mut tx, before.id, &name).await?;
    announce(
        ctx,
        &mut tx,
        "connector.updated",
        before.id,
        vec![FieldChange::new("name", json!(before.name), json!(name))],
    )
    .await?;
    tx.commit().await?;
    let _ = folders;
    Ok(Connector { name, ..before })
}

pub(crate) async fn rotate_token(ctx: &Ctx<'_>, id: &str) -> Result<NewConnector, AppError> {
    let (connector, _) = get(ctx, id).await?;
    let (token, prefix, hash) = issue_token()?;
    let mut tx = ctx.begin().await?;
    store::replace_token(&mut tx, connector.id, &prefix, &hash).await?;
    announce(
        ctx,
        &mut tx,
        "connector.token_rotated",
        connector.id,
        vec![FieldChange::new(
            "token_prefix",
            json!(connector.token_prefix),
            json!(prefix),
        )],
    )
    .await?;
    tx.commit().await?;
    Ok(NewConnector {
        connector: Connector {
            token_prefix: prefix,
            ..connector
        },
        token,
    })
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: &str) -> Result<(), AppError> {
    let (connector, folders) = get(ctx, id).await?;
    let mut tx = ctx.begin().await?;
    store::delete_connector(&mut tx, connector.id).await?;
    announce(
        ctx,
        &mut tx,
        "connector.deleted",
        connector.id,
        vec![FieldChange::new(
            "connector",
            snapshot(Some(&connector), &folders),
            Value::Null,
        )],
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) struct FolderInput {
    pub(crate) id: Option<String>,
    pub(crate) name: String,
    pub(crate) path: String,
    pub(crate) intake: String,
    pub(crate) include_subfolders: bool,
    pub(crate) filing: Option<FilingInput>,
    pub(crate) enabled: bool,
}

pub(crate) struct FilingInput {
    pub(crate) root: String,
    pub(crate) accepted: Option<String>,
    pub(crate) unaccepted: Option<String>,
}

fn optional_text(value: Option<String>) -> Option<String> {
    value
        .map(|text| text.trim().to_owned())
        .filter(|text| !text.is_empty())
}

fn check_filing(
    input: Option<FilingInput>,
    path: &str,
    include_subfolders: bool,
    field: &dyn Fn(&str) -> String,
    violations: &mut Vec<FieldViolation>,
) -> Option<Filing> {
    let input = input?;
    let accepted = optional_text(input.accepted);
    let unaccepted = optional_text(input.unaccepted);
    let root = input.root.trim().to_owned();
    if accepted.is_none() && unaccepted.is_none() {
        if !root.is_empty() {
            violations.push(FieldViolation::new(
                field("filing.accepted"),
                "write where accepted files go, or where pending and rejected files go",
            ));
        }
        return None;
    }
    if root.chars().count() > MAX_PATH_CHARS {
        violations.push(FieldViolation::new(
            field("filing.root"),
            format!("write a path with up to {MAX_PATH_CHARS} characters"),
        ));
    } else if let Err(message) = filing::check_root(&root) {
        violations.push(FieldViolation::new(field("filing.root"), message));
    }
    for (name, template) in [
        ("filing.accepted", &accepted),
        ("filing.unaccepted", &unaccepted),
    ] {
        let Some(template) = template else { continue };
        if template.chars().count() > MAX_PATH_CHARS {
            violations.push(FieldViolation::new(
                field(name),
                format!("write a path with up to {MAX_PATH_CHARS} characters"),
            ));
        } else if let Err(message) = filing::check_template(template) {
            violations.push(FieldViolation::new(field(name), message));
        }
    }
    let filing = Filing {
        root,
        accepted,
        unaccepted,
    };
    if filing::loops_back(path, include_subfolders, &filing) {
        violations.push(FieldViolation::new(
            field("filing.root"),
            "choose a destination outside the watched folder, or the connector would read the moved files again",
        ));
    }
    Some(filing)
}

fn check_folders(connector_id: Uuid, inputs: Vec<FolderInput>) -> Result<Vec<Folder>, AppError> {
    let mut violations = Vec::new();
    if inputs.len() > MAX_FOLDERS {
        violations.push(FieldViolation::new(
            "folders",
            format!("a connector watches at most {MAX_FOLDERS} folders"),
        ));
    }
    let known: Vec<String> = intakes().into_iter().map(|intake| intake.key).collect();
    let mut paths: Vec<String> = Vec::new();
    let mut folders = Vec::new();
    for (index, input) in inputs.into_iter().enumerate() {
        let field = |name: &str| format!("folders.{index}.{name}");
        let name = input.name.trim().to_owned();
        let path = input.path.trim().to_owned();
        if name.is_empty() || name.chars().count() > MAX_NAME_CHARS {
            violations.push(FieldViolation::new(
                field("name"),
                format!("write a name with up to {MAX_NAME_CHARS} characters"),
            ));
        }
        if path.is_empty() || path.chars().count() > MAX_PATH_CHARS {
            violations.push(FieldViolation::new(
                field("path"),
                "write the folder path on the agent's computer, for example D:\\Documentos",
            ));
        } else if paths.iter().any(|other| other.eq_ignore_ascii_case(&path)) {
            violations.push(FieldViolation::new(field("path"), "is listed twice"));
        }
        if !known.contains(&input.intake) {
            violations.push(FieldViolation::new(
                field("intake"),
                "choose where the files of this folder go",
            ));
        }
        let id = match input
            .id
            .as_deref()
            .map(str::trim)
            .filter(|id| !id.is_empty())
        {
            Some(id) => Uuid::parse_str(id).unwrap_or_else(|_| Uuid::now_v7()),
            None => Uuid::now_v7(),
        };
        let filing = check_filing(
            input.filing,
            &path,
            input.include_subfolders,
            &field,
            &mut violations,
        );
        paths.push(path.clone());
        folders.push(Folder {
            id,
            connector_id,
            name,
            path,
            intake: input.intake,
            include_subfolders: input.include_subfolders,
            filing,
            enabled: input.enabled,
            position: i32::try_from(index).unwrap_or(i32::MAX),
        });
    }
    if violations.is_empty() {
        Ok(folders)
    } else {
        Err(AppError::invalid_fields_code(
            INVALID,
            "invalid folders",
            violations,
        ))
    }
}

pub(crate) async fn save_folders(
    ctx: &Ctx<'_>,
    id: &str,
    inputs: Vec<FolderInput>,
) -> Result<Vec<Folder>, AppError> {
    let (connector, before) = get(ctx, id).await?;
    let folders = check_folders(connector.id, inputs)?;
    let mut tx = ctx.begin().await?;
    store::replace_folders(&mut tx, connector.id, &folders).await?;
    announce(
        ctx,
        &mut tx,
        "connector.updated",
        connector.id,
        vec![FieldChange::new(
            "folders",
            snapshot(Some(&connector), &before)["folders"].clone(),
            snapshot(Some(&connector), &folders)["folders"].clone(),
        )],
    )
    .await?;
    tx.commit().await?;
    Ok(folders)
}

pub(crate) async fn recent_files(ctx: &Ctx<'_>, id: &str) -> Result<Vec<ReceivedFile>, AppError> {
    let (connector, _) = get(ctx, id).await?;
    store::recent_files(ctx.pool(), connector.id, 100).await
}

pub(crate) async fn authenticate(
    pool: &aphel_sdk::platform::database::Db,
    token: &str,
) -> Result<Connector, AppError> {
    let invalid = || AppError::unauthorized_code(INVALID_TOKEN, "invalid connector token");
    if !token.starts_with(TOKEN_PREFIX) {
        return Err(invalid());
    }
    let connector = store::connector_by_token(pool, &Sha256SecureTokens.digest(token))
        .await?
        .ok_or_else(invalid)?;
    store::record_heartbeat(pool, connector.id, None, None, None, Utc::now()).await?;
    Ok(connector)
}

pub(crate) fn agent_scope(connector: &Connector) -> AccessScope {
    AccessScope::system().acting_as(ACTOR_KIND, connector.id.to_string())
}

pub(crate) struct AgentConfig {
    pub(crate) connector: Connector,
    pub(crate) folders: Vec<(Folder, Vec<String>)>,
    pub(crate) sources: Vec<Source>,
}

pub(crate) async fn agent_config(
    pool: &aphel_sdk::platform::database::Db,
    connector: Connector,
) -> Result<AgentConfig, AppError> {
    let intakes = intakes();
    let folders = store::folders(pool, Some(connector.id))
        .await?
        .into_iter()
        .filter(|folder| folder.enabled)
        .filter_map(|folder| {
            let intake = intakes.iter().find(|intake| intake.key == folder.intake)?;
            let extensions = intake.declaration.extensions.clone();
            Some((folder, extensions))
        })
        .collect();
    Ok(AgentConfig {
        connector,
        folders,
        sources: sources(),
    })
}

pub(crate) async fn heartbeat(
    pool: &aphel_sdk::platform::database::Db,
    connector: &Connector,
    version: Option<String>,
    host: Option<String>,
    configured: Vec<String>,
) -> Result<(), AppError> {
    let declared: Vec<String> = sources().into_iter().map(|source| source.key).collect();
    let configured: Vec<String> = configured
        .into_iter()
        .filter(|source| declared.contains(source))
        .collect();
    store::record_heartbeat(
        pool,
        connector.id,
        version.map(|value| truncate(&value, 40)).as_deref(),
        host.map(|value| truncate(&value, 255)).as_deref(),
        Some(&configured),
        Utc::now(),
    )
    .await
}

pub(crate) struct IncomingFile {
    pub(crate) folder_id: String,
    pub(crate) relative_path: String,
    pub(crate) name: String,
    pub(crate) content: Bytes,
}

fn agent_mime_type(content: &[u8], name: &str) -> String {
    let is_xml = std::path::Path::new(name)
        .extension()
        .is_some_and(|extension| extension.eq_ignore_ascii_case("xml"));
    match detect_mime_type(content, name) {
        _ if is_xml => "application/xml".to_owned(),
        DetectedContent::Allowed(mime) | DetectedContent::Rejected(mime) => mime,
        DetectedContent::Unknown => "application/octet-stream".to_owned(),
    }
}

pub(crate) async fn receive_file(
    ctx: &Ctx<'_>,
    connector: &Connector,
    incoming: IncomingFile,
) -> Result<ReceivedFile, AppError> {
    let folder_id = Uuid::parse_str(incoming.folder_id.trim()).ok();
    let folder = store::folders(ctx.pool(), Some(connector.id))
        .await?
        .into_iter()
        .find(|folder| Some(folder.id) == folder_id && folder.enabled)
        .ok_or_else(|| {
            AppError::not_found_code(
                "connector_folder_not_found",
                "this folder is not watched by the connector; reload its configuration",
            )
        })?;
    let checksum = aphel_sdk::platform::application::files::sha256_hex(&incoming.content);
    if let Some(mut existing) = store::file_by_checksum(ctx.pool(), connector.id, &checksum).await?
    {
        if existing.filing.target.is_some()
            && existing.filing.status.as_deref() != Some(FILING_SKIPPED)
            && folder.filing.is_some()
        {
            existing.filing.status = Some(FILING_WAITING.to_owned());
            existing.filing.message = None;
            store::update_filing(ctx.pool(), existing.id, &existing.filing).await?;
        }
        return Ok(existing);
    }
    let size = incoming.content.len() as u64;
    let relative_path = truncate(incoming.relative_path.trim(), 1_000);
    let owner = connector
        .created_by
        .as_deref()
        .and_then(|id| UserId::new(id.to_owned()).ok())
        .ok_or_else(|| {
            AppError::conflict_code(
                "connector_without_owner",
                "the person who created this connector no longer exists; create the connector again",
            )
        })?;
    let mime_type = agent_mime_type(&incoming.content, &incoming.name);
    let stored = aphel_sdk::files::put_bytes(
        &ctx.storage()?,
        &owner,
        &incoming.name,
        &mime_type,
        incoming.content.to_vec(),
        Utc::now(),
    )
    .await?;
    let mut tx = ctx.begin().await?;
    aphel_sdk::files::register(ctx.pool(), &mut tx, &stored).await?;
    tx.commit().await?;
    let outcome = deliver(
        ctx,
        &owner,
        &folder.intake,
        IntakeFile {
            connector_id: connector.id.to_string(),
            folder_id: folder.id.to_string(),
            file_id: stored.id.to_string(),
            name: incoming.name.clone(),
            relative_path: relative_path.clone(),
            checksum: checksum.clone(),
            size,
        },
    )
    .await;
    let received_at = Utc::now();
    let (status, message, record_type, record_id, filing) = match outcome {
        Ok(outcome) => {
            let filing = match filing::resolve(
                ctx,
                &folder,
                outcome.status,
                &incoming.name,
                outcome.filing.as_ref(),
                received_at,
            )
            .await
            {
                Ok(Some(resolved)) => FilingState {
                    status: Some(FILING_WAITING.to_owned()),
                    target: Some(truncate(&resolved.target, 1_000)),
                    root: Some(resolved.root),
                    message: None,
                },
                Ok(None) => FilingState::default(),
                Err(reason) => FilingState {
                    status: Some(FILING_SKIPPED.to_owned()),
                    target: None,
                    root: None,
                    message: Some(truncate(&reason, MAX_ERROR_CHARS)),
                },
            };
            (
                outcome.status.as_str().to_owned(),
                outcome
                    .message
                    .map(|message| truncate(&message, MAX_ERROR_CHARS)),
                outcome.record_type,
                outcome.record_id,
                filing,
            )
        }
        Err(error) => (
            FILE_ERROR.to_owned(),
            Some(truncate(&error.to_string(), MAX_ERROR_CHARS)),
            None,
            None,
            FilingState::default(),
        ),
    };
    let received = ReceivedFile {
        id: Uuid::now_v7(),
        connector_id: connector.id,
        folder_id: Some(folder.id),
        relative_path,
        checksum,
        size,
        file_id: Some(stored.id),
        status,
        message,
        record_type,
        record_id,
        filing,
        received_at,
    };
    store::insert_file(ctx.pool(), &received).await?;
    Ok(received)
}

pub(crate) async fn report_filing(
    ctx: &Ctx<'_>,
    connector: &Connector,
    file_id: &str,
    path: Option<String>,
    error: Option<String>,
) -> Result<(), AppError> {
    let missing = || {
        AppError::not_found_code(
            FILE_NOT_FOUND,
            "this file was not received from this connector",
        )
    };
    let id = Uuid::parse_str(file_id.trim()).map_err(|_| missing())?;
    let file = store::file_of_connector(ctx.pool(), connector.id, id)
        .await?
        .ok_or_else(missing)?;
    let filing = match (path.map(|path| path.trim().to_owned()), error) {
        (_, Some(error)) => FilingState {
            status: Some(FILING_FAILED.to_owned()),
            message: Some(truncate(&error, MAX_ERROR_CHARS)),
            ..file.filing
        },
        (Some(path), None) if !path.is_empty() => FilingState {
            status: Some(FILING_MOVED.to_owned()),
            target: Some(truncate(&path, 1_000)),
            message: None,
            ..file.filing
        },
        _ => {
            return Err(AppError::invalid_fields(
                "invalid filing report",
                vec![FieldViolation::new("path", "send the path or the error")],
            ));
        }
    };
    store::update_filing(ctx.pool(), file.id, &filing).await
}

async fn deliver(
    ctx: &Ctx<'_>,
    owner: &UserId,
    intake: &str,
    file: IntakeFile,
) -> Result<IntakeOutcome, AppError> {
    let contribution = aphel_sdk::platform::modules::app()
        .runtime_contributions(INTAKE_POINT)
        .into_iter()
        .find(|contribution| contribution.name == intake)
        .ok_or_else(|| {
            AppError::not_found_code(
                "connector_intake_unavailable",
                "the destination of this folder is no longer available; enable its module or plugin",
            )
        })?;
    let output = if contribution.source.is_some() {
        let scope = aphel_sdk::platform::infrastructure::repositories::mysql_access::build_requester_scope(
            ctx.pool(),
            owner,
            None,
        )
        .await?
        .ok_or_else(|| {
            AppError::conflict_code(
                "connector_without_owner",
                "the person who created this connector is no longer active; create the connector again",
            )
        })?;
        let runtime = aphel_sdk::runtime()?;
        let owner_ctx = runtime.ctx(&scope).await?;
        contribution.call(&owner_ctx, json!(file)).await?
    } else {
        contribution.call(ctx, json!(file)).await?
    };
    Ok(serde_json::from_value(output).unwrap_or(IntakeOutcome {
        status: IntakeStatus::Accepted,
        message: None,
        record_type: None,
        record_id: None,
        filing: None,
    }))
}

pub(crate) async fn next_request(
    ctx: &Ctx<'_>,
    connector: &Connector,
    wait_seconds: u32,
) -> Result<Option<(Request, QueryDeclaration)>, AppError> {
    let deadline = tokio::time::Instant::now()
        + Duration::from_secs(u64::from(wait_seconds.min(POLL_SECONDS)));
    loop {
        let current = store::find_connector(ctx.pool(), connector.id)
            .await?
            .ok_or_else(not_found)?;
        let mut tx = ctx.begin().await?;
        let claimed =
            store::claim_request(&mut tx, connector.id, &current.sources, Utc::now()).await?;
        tx.commit().await?;
        if let Some(request) = claimed {
            match declared_query(&request.source, &request.query) {
                Ok(query) => return Ok(Some((request, query))),
                Err(error) => {
                    store::finish_request(
                        ctx.pool(),
                        request.id,
                        connector.id,
                        REQUEST_FAILED,
                        None,
                        Some(&error.to_string()),
                        Utc::now(),
                    )
                    .await?;
                    continue;
                }
            }
        }
        if tokio::time::Instant::now() >= deadline {
            return Ok(None);
        }
        tokio::time::sleep(Duration::from_secs(1)).await;
    }
}

pub(crate) async fn finish_request(
    ctx: &Ctx<'_>,
    connector: &Connector,
    request_id: &str,
    rows: Option<Vec<serde_json::Map<String, Value>>>,
    error: Option<String>,
) -> Result<(), AppError> {
    let missing =
        || AppError::not_found_code(REQUEST_NOT_FOUND, "request not found or already answered");
    let id = Uuid::parse_str(request_id.trim()).map_err(|_| missing())?;
    let (status, result, error) = match (rows, error) {
        (_, Some(error)) => (
            REQUEST_FAILED,
            None,
            Some(truncate(&error, MAX_ERROR_CHARS)),
        ),
        (Some(rows), None) => {
            let rows: Vec<_> = rows.into_iter().take(MAX_ROWS).collect();
            (REQUEST_DONE, Some(json!({ "rows": rows })), None)
        }
        (None, None) => (REQUEST_DONE, Some(json!({ "rows": [] })), None),
    };
    if !store::finish_request(
        ctx.pool(),
        id,
        connector.id,
        status,
        result.as_ref(),
        error.as_deref(),
        Utc::now(),
    )
    .await?
    {
        return Err(missing());
    }
    Ok(())
}

fn declared_query(source: &str, query: &str) -> Result<QueryDeclaration, AppError> {
    let source = sources()
        .into_iter()
        .find(|candidate| candidate.key == source)
        .ok_or_else(|| {
            AppError::not_found_code(
                UNKNOWN_SOURCE,
                format!("no installed module or plugin declares the source {source}"),
            )
        })?;
    source
        .declaration
        .queries
        .into_iter()
        .find(|candidate| candidate.key == query)
        .ok_or_else(|| {
            AppError::not_found_code(
                UNKNOWN_QUERY,
                format!(
                    "the source {} does not declare the query {query}",
                    source.key
                ),
            )
        })
}

pub(crate) async fn query(ctx: &Ctx<'_>, request: QueryRequest) -> Result<QueryResult, AppError> {
    let declaration = declared_query(&request.source, &request.query)?;
    if let Some(unknown) = request
        .params
        .keys()
        .find(|key| !declaration.params.contains(key))
    {
        return Err(AppError::invalid_fields(
            "invalid query parameters",
            vec![FieldViolation::new(
                format!("params.{unknown}"),
                "is not a parameter of this query",
            )],
        ));
    }
    let connector_id = request.connector_id.as_deref().map(parse_id).transpose()?;
    let online = store::connectors(ctx.pool())
        .await?
        .into_iter()
        .filter(|connector| connector_id.is_none_or(|id| connector.id == id))
        .any(|connector| is_online(&connector) && connector.sources.contains(&request.source));
    if !online {
        return Err(AppError::unavailable_code(
            OFFLINE,
            format!(
                "no connected agent has the source {} configured; check that the connector is running",
                request.source
            ),
        ));
    }
    let pending = Request {
        id: Uuid::now_v7(),
        connector_id,
        source: request.source,
        query: request.query,
        params: Value::Object(request.params),
        status: REQUEST_PENDING.to_owned(),
        result: None,
        error: None,
        claimed_by: None,
        requested_at: Utc::now(),
        finished_at: None,
    };
    store::insert_request(ctx.pool(), &pending).await?;
    let seconds = request
        .timeout_seconds
        .unwrap_or(DEFAULT_QUERY_SECONDS)
        .clamp(1, MAX_QUERY_SECONDS);
    let deadline = tokio::time::Instant::now() + Duration::from_secs(u64::from(seconds));
    loop {
        tokio::time::sleep(Duration::from_millis(400)).await;
        let current = store::find_request(ctx.pool(), pending.id)
            .await?
            .ok_or_else(|| AppError::not_found_code(REQUEST_NOT_FOUND, "request not found"))?;
        if current.status == REQUEST_DONE {
            store::clear_result(ctx.pool(), pending.id).await?;
            return serde_json::from_value(current.result.unwrap_or(json!({ "rows": [] })))
                .map_err(|error| AppError::Internal(format!("invalid connector result: {error}")));
        }
        if current.status == REQUEST_FAILED {
            return Err(AppError::unavailable_code(
                QUERY_FAILED,
                format!(
                    "the connector could not run the query: {}",
                    current.error.unwrap_or_default()
                ),
            ));
        }
        if tokio::time::Instant::now() >= deadline {
            store::expire_request(ctx.pool(), pending.id, Utc::now()).await?;
            return Err(AppError::unavailable_code(
                QUERY_TIMEOUT,
                format!("the connector did not answer within {seconds} seconds"),
            ));
        }
    }
}

pub(crate) async fn purge(pool: &aphel_sdk::platform::database::Db) -> Result<(), AppError> {
    let now = Utc::now();
    store::purge_files(pool, now - chrono::Duration::days(FILE_LOG_DAYS)).await?;
    store::purge_requests(pool, now - chrono::Duration::days(REQUEST_LOG_DAYS)).await?;
    Ok(())
}

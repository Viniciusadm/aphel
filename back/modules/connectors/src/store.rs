use chrono::{DateTime, NaiveDateTime, Utc};
use serde_json::Value;
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use uuid::Uuid;

use crate::model::{
    Connector, Filing, FilingState, Folder, REQUEST_CLAIMED, REQUEST_EXPIRED, REQUEST_PENDING,
    ReceivedFile, Request,
};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn optional_uuid(value: Option<String>, column: &str) -> Result<Option<Uuid>, AppError> {
    value.map(|value| parse_uuid(&value, column)).transpose()
}

macro_rules! connectors {
    () => {
        "SELECT id, name, token_prefix, sources, agent_version, agent_host, last_seen_at, created_by, created_at, updated_at \
         FROM connectors "
    };
}

fn connector(row: &MySqlRow) -> Result<Connector, AppError> {
    let id: String = row.try_get("id")?;
    let sources: Option<Json<Vec<String>>> = row.try_get("sources")?;
    let last_seen_at: Option<NaiveDateTime> = row.try_get("last_seen_at")?;
    Ok(Connector {
        id: parse_uuid(&id, "connectors.id")?,
        name: row.try_get("name")?,
        token_prefix: row.try_get("token_prefix")?,
        sources: sources.map(|Json(sources)| sources).unwrap_or_default(),
        agent_version: row.try_get("agent_version")?,
        agent_host: row.try_get("agent_host")?,
        last_seen_at: last_seen_at.map(utc),
        created_by: row.try_get("created_by")?,
        created_at: utc(row.try_get("created_at")?),
        updated_at: utc(row.try_get("updated_at")?),
    })
}

pub(crate) async fn connectors(pool: &Db) -> Result<Vec<Connector>, AppError> {
    sqlx::query(concat!(connectors!(), "ORDER BY name"))
        .fetch_all(pool)
        .await?
        .iter()
        .map(connector)
        .collect()
}

pub(crate) async fn find_connector(pool: &Db, id: Uuid) -> Result<Option<Connector>, AppError> {
    sqlx::query(concat!(connectors!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(connector)
        .transpose()
}

pub(crate) async fn connector_by_token(
    pool: &Db,
    token_hash: &str,
) -> Result<Option<Connector>, AppError> {
    sqlx::query(concat!(connectors!(), "WHERE token_hash = ?"))
        .bind(token_hash)
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(connector)
        .transpose()
}

pub(crate) async fn name_taken(
    pool: &Db,
    name: &str,
    except: Option<Uuid>,
) -> Result<bool, AppError> {
    let count: i64 = sqlx::query_scalar(
        "SELECT COUNT(*) FROM connectors WHERE name = ? AND (? IS NULL OR id <> ?)",
    )
    .bind(name)
    .bind(except.map(|id| id.to_string()))
    .bind(except.map(|id| id.to_string()))
    .fetch_one(pool)
    .await?;
    Ok(count > 0)
}

pub(crate) async fn insert_connector(
    tx: &mut Tx,
    connector: &Connector,
    token_hash: &str,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO connectors (id, name, token_prefix, token_hash, created_by) VALUES (?, ?, ?, ?, ?)",
    )
    .bind(connector.id.to_string())
    .bind(&connector.name)
    .bind(&connector.token_prefix)
    .bind(token_hash)
    .bind(&connector.created_by)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn rename_connector(tx: &mut Tx, id: Uuid, name: &str) -> Result<bool, AppError> {
    Ok(sqlx::query("UPDATE connectors SET name = ? WHERE id = ?")
        .bind(name)
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?
        .rows_affected()
        > 0)
}

pub(crate) async fn replace_token(
    tx: &mut Tx,
    id: Uuid,
    prefix: &str,
    token_hash: &str,
) -> Result<bool, AppError> {
    Ok(
        sqlx::query("UPDATE connectors SET token_prefix = ?, token_hash = ? WHERE id = ?")
            .bind(prefix)
            .bind(token_hash)
            .bind(id.to_string())
            .execute(&mut **tx)
            .await?
            .rows_affected()
            > 0,
    )
}

pub(crate) async fn delete_connector(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    Ok(sqlx::query("DELETE FROM connectors WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?
        .rows_affected()
        > 0)
}

pub(crate) async fn record_heartbeat(
    pool: &Db,
    id: Uuid,
    version: Option<&str>,
    host: Option<&str>,
    sources: Option<&[String]>,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE connectors SET last_seen_at = ?, \
         agent_version = COALESCE(?, agent_version), agent_host = COALESCE(?, agent_host), \
         sources = COALESCE(?, sources) WHERE id = ?",
    )
    .bind(at.naive_utc())
    .bind(version)
    .bind(host)
    .bind(sources.map(Json))
    .bind(id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

fn folder(row: &MySqlRow) -> Result<Folder, AppError> {
    let id: String = row.try_get("id")?;
    let connector_id: String = row.try_get("connector_id")?;
    Ok(Folder {
        id: parse_uuid(&id, "connector_folders.id")?,
        connector_id: parse_uuid(&connector_id, "connector_folders.connector_id")?,
        name: row.try_get("name")?,
        path: row.try_get("path")?,
        intake: row.try_get("intake")?,
        include_subfolders: row.try_get("include_subfolders")?,
        filing: row
            .try_get::<Option<String>, _>("filing_root")?
            .map(|root| -> Result<Filing, AppError> {
                Ok(Filing {
                    root,
                    accepted: row.try_get("filing_accepted")?,
                    unaccepted: row.try_get("filing_unaccepted")?,
                })
            })
            .transpose()?,
        enabled: row.try_get("enabled")?,
        position: row.try_get("position")?,
    })
}

pub(crate) async fn folders(
    pool: &Db,
    connector_id: Option<Uuid>,
) -> Result<Vec<Folder>, AppError> {
    sqlx::query(
        "SELECT id, connector_id, name, path, intake, include_subfolders, filing_root, filing_accepted, \
         filing_unaccepted, enabled, position FROM connector_folders WHERE (? IS NULL OR connector_id = ?) ORDER BY position, name",
    )
    .bind(connector_id.map(|id| id.to_string()))
    .bind(connector_id.map(|id| id.to_string()))
    .fetch_all(pool)
    .await?
    .iter()
    .map(folder)
    .collect()
}

pub(crate) async fn replace_folders(
    tx: &mut Tx,
    connector_id: Uuid,
    folders: &[Folder],
) -> Result<(), AppError> {
    let keep: Vec<String> = folders.iter().map(|folder| folder.id.to_string()).collect();
    let existing: Vec<String> =
        sqlx::query_scalar("SELECT id FROM connector_folders WHERE connector_id = ?")
            .bind(connector_id.to_string())
            .fetch_all(&mut **tx)
            .await?;
    for id in existing.iter().filter(|id| !keep.contains(id)) {
        sqlx::query("DELETE FROM connector_folders WHERE id = ?")
            .bind(id)
            .execute(&mut **tx)
            .await?;
    }
    sqlx::query("UPDATE connector_folders SET path = CONCAT('#', id) WHERE connector_id = ?")
        .bind(connector_id.to_string())
        .execute(&mut **tx)
        .await?;
    for folder in folders {
        sqlx::query(
            "INSERT INTO connector_folders (id, connector_id, name, path, intake, include_subfolders, \
             filing_root, filing_accepted, filing_unaccepted, enabled, position) \
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) \
             ON DUPLICATE KEY UPDATE name = VALUES(name), path = VALUES(path), intake = VALUES(intake), \
             include_subfolders = VALUES(include_subfolders), filing_root = VALUES(filing_root), \
             filing_accepted = VALUES(filing_accepted), filing_unaccepted = VALUES(filing_unaccepted), \
             enabled = VALUES(enabled), position = VALUES(position)",
        )
        .bind(folder.id.to_string())
        .bind(connector_id.to_string())
        .bind(&folder.name)
        .bind(&folder.path)
        .bind(&folder.intake)
        .bind(folder.include_subfolders)
        .bind(folder.filing.as_ref().map(|filing| filing.root.as_str()))
        .bind(folder.filing.as_ref().and_then(|filing| filing.accepted.as_deref()))
        .bind(folder.filing.as_ref().and_then(|filing| filing.unaccepted.as_deref()))
        .bind(folder.enabled)
        .bind(folder.position)
        .execute(&mut **tx)
        .await?;
    }
    Ok(())
}

fn received(row: &MySqlRow) -> Result<ReceivedFile, AppError> {
    let id: String = row.try_get("id")?;
    let connector_id: String = row.try_get("connector_id")?;
    Ok(ReceivedFile {
        id: parse_uuid(&id, "connector_files.id")?,
        connector_id: parse_uuid(&connector_id, "connector_files.connector_id")?,
        folder_id: optional_uuid(row.try_get("folder_id")?, "connector_files.folder_id")?,
        relative_path: row.try_get("relative_path")?,
        checksum: row.try_get("checksum")?,
        size: row.try_get("size")?,
        file_id: optional_uuid(row.try_get("file_id")?, "connector_files.file_id")?,
        status: row.try_get("status")?,
        message: row.try_get("message")?,
        record_type: row.try_get("record_type")?,
        record_id: row.try_get("record_id")?,
        filing: FilingState {
            status: row.try_get("filing_status")?,
            target: row.try_get("filing_target")?,
            root: row.try_get("filing_root")?,
            message: row.try_get("filing_message")?,
        },
        received_at: utc(row.try_get("received_at")?),
    })
}

macro_rules! files {
    () => {
        "SELECT id, connector_id, folder_id, relative_path, checksum, size, file_id, status, message, \
         record_type, record_id, filing_status, filing_target, filing_root, filing_message, received_at \
         FROM connector_files "
    };
}

pub(crate) async fn file_by_checksum(
    pool: &Db,
    connector_id: Uuid,
    checksum: &str,
) -> Result<Option<ReceivedFile>, AppError> {
    sqlx::query(concat!(files!(), "WHERE connector_id = ? AND checksum = ?"))
        .bind(connector_id.to_string())
        .bind(checksum)
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(received)
        .transpose()
}

pub(crate) async fn recent_files(
    pool: &Db,
    connector_id: Uuid,
    limit: u32,
) -> Result<Vec<ReceivedFile>, AppError> {
    sqlx::query(concat!(
        files!(),
        "WHERE connector_id = ? ORDER BY received_at DESC LIMIT ?"
    ))
    .bind(connector_id.to_string())
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(received)
    .collect()
}

pub(crate) async fn insert_file(pool: &Db, file: &ReceivedFile) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO connector_files (id, connector_id, folder_id, relative_path, checksum, size, file_id, status, \
         message, record_type, record_id, filing_status, filing_target, filing_root, filing_message, received_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(file.id.to_string())
    .bind(file.connector_id.to_string())
    .bind(file.folder_id.map(|id| id.to_string()))
    .bind(&file.relative_path)
    .bind(&file.checksum)
    .bind(file.size)
    .bind(file.file_id.map(|id| id.to_string()))
    .bind(&file.status)
    .bind(&file.message)
    .bind(&file.record_type)
    .bind(&file.record_id)
    .bind(&file.filing.status)
    .bind(&file.filing.target)
    .bind(&file.filing.root)
    .bind(&file.filing.message)
    .bind(file.received_at.naive_utc())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn file_of_connector(
    pool: &Db,
    connector_id: Uuid,
    id: Uuid,
) -> Result<Option<ReceivedFile>, AppError> {
    sqlx::query(concat!(files!(), "WHERE connector_id = ? AND id = ?"))
        .bind(connector_id.to_string())
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(received)
        .transpose()
}

pub(crate) async fn update_filing(
    pool: &Db,
    id: Uuid,
    filing: &FilingState,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE connector_files SET filing_status = ?, filing_target = ?, filing_root = ?, filing_message = ? \
         WHERE id = ?",
    )
    .bind(&filing.status)
    .bind(&filing.target)
    .bind(&filing.root)
    .bind(&filing.message)
    .bind(id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn purge_files(pool: &Db, before: DateTime<Utc>) -> Result<u64, AppError> {
    Ok(
        sqlx::query("DELETE FROM connector_files WHERE received_at < ?")
            .bind(before.naive_utc())
            .execute(pool)
            .await?
            .rows_affected(),
    )
}

fn request(row: &MySqlRow) -> Result<Request, AppError> {
    let id: String = row.try_get("id")?;
    let Json(params): Json<Value> = row.try_get("params")?;
    let result: Option<Json<Value>> = row.try_get("result")?;
    let finished_at: Option<NaiveDateTime> = row.try_get("finished_at")?;
    Ok(Request {
        id: parse_uuid(&id, "connector_requests.id")?,
        connector_id: optional_uuid(
            row.try_get("connector_id")?,
            "connector_requests.connector_id",
        )?,
        source: row.try_get("source")?,
        query: row.try_get("query")?,
        params,
        status: row.try_get("status")?,
        result: result.map(|Json(value)| value),
        error: row.try_get("error")?,
        claimed_by: optional_uuid(row.try_get("claimed_by")?, "connector_requests.claimed_by")?,
        requested_at: utc(row.try_get("requested_at")?),
        finished_at: finished_at.map(utc),
    })
}

macro_rules! requests {
    () => {
        "SELECT id, connector_id, source, query, params, status, result, error, claimed_by, requested_at, \
         finished_at FROM connector_requests "
    };
}

pub(crate) async fn insert_request(pool: &Db, request: &Request) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO connector_requests (id, connector_id, source, query, params, status, requested_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(request.id.to_string())
    .bind(request.connector_id.map(|id| id.to_string()))
    .bind(&request.source)
    .bind(&request.query)
    .bind(Json(&request.params))
    .bind(&request.status)
    .bind(request.requested_at.naive_utc())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn find_request(pool: &Db, id: Uuid) -> Result<Option<Request>, AppError> {
    sqlx::query(concat!(requests!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(request)
        .transpose()
}

pub(crate) async fn claim_request(
    tx: &mut Tx,
    connector_id: Uuid,
    sources: &[String],
    at: DateTime<Utc>,
) -> Result<Option<Request>, AppError> {
    if sources.is_empty() {
        return Ok(None);
    }
    let mut builder = sqlx::QueryBuilder::<sqlx::MySql>::new(requests!());
    builder
        .push("WHERE status = ")
        .push_bind(REQUEST_PENDING)
        .push(" AND (connector_id IS NULL OR connector_id = ")
        .push_bind(connector_id.to_string())
        .push(") AND requested_at >= ")
        .push_bind(
            (at - chrono::Duration::seconds(i64::from(crate::service::MAX_QUERY_SECONDS)))
                .naive_utc(),
        )
        .push(" AND source IN (");
    let mut separated = builder.separated(", ");
    for source in sources {
        separated.push_bind(source);
    }
    builder.push(") ORDER BY requested_at LIMIT 1 FOR UPDATE SKIP LOCKED");
    let Some(row) = builder.build().fetch_optional(&mut **tx).await? else {
        return Ok(None);
    };
    let mut claimed = request(&row)?;
    sqlx::query(
        "UPDATE connector_requests SET status = ?, claimed_by = ?, claimed_at = ? WHERE id = ?",
    )
    .bind(REQUEST_CLAIMED)
    .bind(connector_id.to_string())
    .bind(at.naive_utc())
    .bind(claimed.id.to_string())
    .execute(&mut **tx)
    .await?;
    claimed.status = REQUEST_CLAIMED.to_owned();
    claimed.claimed_by = Some(connector_id);
    Ok(Some(claimed))
}

pub(crate) async fn finish_request(
    pool: &Db,
    id: Uuid,
    connector_id: Uuid,
    status: &str,
    result: Option<&Value>,
    error: Option<&str>,
    at: DateTime<Utc>,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE connector_requests SET status = ?, result = ?, error = ?, finished_at = ? \
         WHERE id = ? AND claimed_by = ? AND status = ?",
    )
    .bind(status)
    .bind(result.map(Json))
    .bind(error)
    .bind(at.naive_utc())
    .bind(id.to_string())
    .bind(connector_id.to_string())
    .bind(REQUEST_CLAIMED)
    .execute(pool)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn clear_result(pool: &Db, id: Uuid) -> Result<(), AppError> {
    sqlx::query("UPDATE connector_requests SET result = NULL WHERE id = ?")
        .bind(id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn expire_request(pool: &Db, id: Uuid, at: DateTime<Utc>) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE connector_requests SET status = ?, finished_at = ? WHERE id = ? AND status IN (?, ?)",
    )
    .bind(REQUEST_EXPIRED)
    .bind(at.naive_utc())
    .bind(id.to_string())
    .bind(REQUEST_PENDING)
    .bind(REQUEST_CLAIMED)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn purge_requests(pool: &Db, before: DateTime<Utc>) -> Result<u64, AppError> {
    Ok(
        sqlx::query("DELETE FROM connector_requests WHERE requested_at < ?")
            .bind(before.naive_utc())
            .execute(pool)
            .await?
            .rows_affected(),
    )
}

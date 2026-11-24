use chrono::NaiveDateTime;
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;

pub(crate) const PENDING: &str = "pending";
pub(crate) const STORED: &str = "stored";
pub(crate) const FAILED: &str = "failed";
pub(crate) const REMOVED: &str = "removed";

#[derive(Debug, Clone)]
pub(crate) struct StoredAttachment {
    pub(crate) id: Uuid,
    pub(crate) message_id: Uuid,
    pub(crate) kind: String,
    pub(crate) mime_type: Option<String>,
    pub(crate) filename: Option<String>,
    pub(crate) size: Option<u64>,
    pub(crate) file_id: Option<Uuid>,
    pub(crate) media_ref: Option<String>,
    pub(crate) status: String,
    pub(crate) error: Option<String>,
    pub(crate) transcript: Option<String>,
    pub(crate) transcript_status: Option<String>,
    pub(crate) created_at: NaiveDateTime,
}

macro_rules! columns {
    () => {
        "SELECT id, message_id, kind, mime_type, filename, size, file_id, media_ref, status, error, \
         transcript, transcript_status, created_at FROM messaging_attachments "
    };
}

fn uuid(row: &MySqlRow, column: &str) -> Result<Uuid, AppError> {
    let value: String = row.try_get(column)?;
    Uuid::parse_str(&value).map_err(|_| AppError::Internal(format!("{column} is not a UUID")))
}

fn attachment(row: &MySqlRow) -> Result<StoredAttachment, AppError> {
    let file_id: Option<String> = row.try_get("file_id")?;
    Ok(StoredAttachment {
        id: uuid(row, "id")?,
        message_id: uuid(row, "message_id")?,
        kind: row.try_get("kind")?,
        mime_type: row.try_get("mime_type")?,
        filename: row.try_get("filename")?,
        size: row.try_get("size")?,
        file_id: file_id.and_then(|id| Uuid::parse_str(&id).ok()),
        media_ref: row.try_get("media_ref")?,
        status: row.try_get("status")?,
        error: row.try_get("error")?,
        transcript: row.try_get("transcript")?,
        transcript_status: row.try_get("transcript_status")?,
        created_at: row.try_get("created_at")?,
    })
}

pub(crate) async fn insert(tx: &mut Tx, item: &StoredAttachment) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO messaging_attachments (id, message_id, kind, mime_type, filename, size, file_id, \
         media_ref, status, error, transcript, transcript_status, created_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(item.id.to_string())
    .bind(item.message_id.to_string())
    .bind(&item.kind)
    .bind(&item.mime_type)
    .bind(&item.filename)
    .bind(item.size)
    .bind(item.file_id.map(|id| id.to_string()))
    .bind(&item.media_ref)
    .bind(&item.status)
    .bind(&item.error)
    .bind(&item.transcript)
    .bind(&item.transcript_status)
    .bind(item.created_at)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn of_messages(
    pool: &Db,
    message_ids: &[Uuid],
) -> Result<Vec<StoredAttachment>, AppError> {
    if message_ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut query =
        sqlx::QueryBuilder::<sqlx::MySql>::new(concat!(columns!(), "WHERE message_id IN ("));
    let mut separated = query.separated(", ");
    for id in message_ids {
        separated.push_bind(id.to_string());
    }
    query.push(") ORDER BY created_at, id");
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(attachment)
        .collect()
}

pub(crate) async fn find(pool: &Db, id: Uuid) -> Result<Option<StoredAttachment>, AppError> {
    sqlx::query(concat!(columns!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(attachment)
        .transpose()
}

pub(crate) async fn save(tx: &mut Tx, item: &StoredAttachment) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_attachments SET mime_type = ?, filename = ?, size = ?, file_id = ?, \
         status = ?, error = ?, transcript = ?, transcript_status = ? WHERE id = ?",
    )
    .bind(&item.mime_type)
    .bind(&item.filename)
    .bind(item.size)
    .bind(item.file_id.map(|id| id.to_string()))
    .bind(&item.status)
    .bind(&item.error)
    .bind(&item.transcript)
    .bind(&item.transcript_status)
    .bind(item.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

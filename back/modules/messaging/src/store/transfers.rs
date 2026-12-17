use chrono::NaiveDateTime;
use sqlx::mysql::MySqlRow;
use sqlx::{MySqlPool, Row};
use uuid::Uuid;

use super::{optional_id, optional_uuid_column, uuid_column};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;

#[derive(Debug, Clone)]
pub(crate) struct StoredTransfer {
    pub(crate) id: Uuid,
    pub(crate) conversation_id: Uuid,
    pub(crate) from_channel_id: Uuid,
    pub(crate) to_channel_id: Uuid,
    pub(crate) previous_assignee_id: Option<Uuid>,
    pub(crate) reason: Option<String>,
    pub(crate) moved_by: Option<Uuid>,
    pub(crate) moved_at: NaiveDateTime,
}

fn transfer(row: &MySqlRow) -> Result<StoredTransfer, AppError> {
    Ok(StoredTransfer {
        id: uuid_column(row, "id")?,
        conversation_id: uuid_column(row, "conversation_id")?,
        from_channel_id: uuid_column(row, "from_channel_id")?,
        to_channel_id: uuid_column(row, "to_channel_id")?,
        previous_assignee_id: optional_uuid_column(row, "previous_assignee_id")?,
        reason: row.try_get("reason")?,
        moved_by: optional_uuid_column(row, "moved_by")?,
        moved_at: row.try_get("moved_at")?,
    })
}

pub(crate) async fn insert(tx: &mut Tx, transfer: &StoredTransfer) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO messaging_transfers (id, conversation_id, from_channel_id, to_channel_id, previous_assignee_id, reason, moved_by, moved_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(transfer.id.to_string())
    .bind(transfer.conversation_id.to_string())
    .bind(transfer.from_channel_id.to_string())
    .bind(transfer.to_channel_id.to_string())
    .bind(optional_id(transfer.previous_assignee_id))
    .bind(&transfer.reason)
    .bind(optional_id(transfer.moved_by))
    .bind(transfer.moved_at)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn latest(
    pool: &MySqlPool,
    conversation_id: Uuid,
) -> Result<Option<StoredTransfer>, AppError> {
    sqlx::query(
        "SELECT id, conversation_id, from_channel_id, to_channel_id, previous_assignee_id, reason, moved_by, moved_at \
         FROM messaging_transfers WHERE conversation_id = ? AND undone_at IS NULL ORDER BY moved_at DESC, id DESC LIMIT 1",
    )
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?
    .as_ref()
    .map(transfer)
    .transpose()
}

pub(crate) async fn mark_undone(
    tx: &mut Tx,
    id: Uuid,
    at: NaiveDateTime,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE messaging_transfers SET undone_at = ? WHERE id = ? AND undone_at IS NULL",
    )
    .bind(at)
    .bind(id.to_string())
    .execute(&mut **tx)
    .await?
    .rows_affected()
        == 1)
}

pub(crate) async fn answered_since(
    tx: &mut Tx,
    conversation_id: Uuid,
    since: NaiveDateTime,
) -> Result<bool, AppError> {
    Ok(sqlx::query_scalar::<_, i64>(
        "SELECT EXISTS(SELECT 1 FROM messaging_messages WHERE conversation_id = ? AND direction = 'out' AND created_at >= ?)",
    )
    .bind(conversation_id.to_string())
    .bind(since)
    .fetch_one(&mut **tx)
    .await?
        > 0)
}

pub(crate) async fn move_conversation(
    tx: &mut Tx,
    conversation_id: Uuid,
    channel_id: Uuid,
    assignee: Option<Uuid>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE messaging_conversations SET channel_id = ?, assignee_user_id = ? WHERE id = ?",
    )
    .bind(channel_id.to_string())
    .bind(optional_id(assignee))
    .bind(conversation_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

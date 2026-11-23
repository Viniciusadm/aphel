use chrono::{DateTime, Utc};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;

pub(crate) async fn next_number(tx: &mut Tx) -> Result<u64, AppError> {
    sqlx::query(
        "UPDATE ticket_sequence SET next_number = LAST_INSERT_ID(next_number + 1) WHERE id = 1",
    )
    .execute(&mut **tx)
    .await?;
    let next: u64 = sqlx::query_scalar("SELECT LAST_INSERT_ID()")
        .fetch_one(&mut **tx)
        .await?;
    Ok(next - 1)
}

pub(crate) async fn root_of(tx: &mut Tx, id: Uuid) -> Result<Option<Option<String>>, AppError> {
    Ok(
        sqlx::query_scalar("SELECT root_id FROM tickets WHERE id = ? AND deleted_at IS NULL")
            .bind(id.to_string())
            .fetch_optional(&mut **tx)
            .await?,
    )
}

pub(crate) enum StageMark {
    Resolved,
    Closed,
    Reopened,
}

pub(crate) async fn mark_stage(
    tx: &mut Tx,
    id: Uuid,
    mark: StageMark,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    let sql = match mark {
        StageMark::Resolved => {
            "UPDATE tickets SET resolved_at = COALESCE(resolved_at, ?), closed_at = NULL WHERE id = ?"
        }
        StageMark::Closed => "UPDATE tickets SET closed_at = COALESCE(closed_at, ?) WHERE id = ?",
        StageMark::Reopened => {
            "UPDATE tickets SET resolved_at = NULL, closed_at = NULL, \
             reopened_count = reopened_count + 1 WHERE id = ? AND ? IS NOT NULL"
        }
    };
    let query = sqlx::query(sql);
    let query = match mark {
        StageMark::Reopened => query.bind(id.to_string()).bind(at.naive_utc()),
        _ => query.bind(at.naive_utc()).bind(id.to_string()),
    };
    query.execute(&mut **tx).await?;
    Ok(())
}

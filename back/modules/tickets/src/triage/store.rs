use chrono::{DateTime, Utc};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;

use super::{STATUS_CLASSIFYING, STATUS_RESOLVING};

#[derive(Debug, Clone, serde::Serialize, utoipa::ToSchema)]
pub(crate) struct SenderRule {
    pub id: String,
    pub pattern: String,
    pub verdict: String,
    #[schema(value_type = String, format = DateTime)]
    pub created_at: DateTime<Utc>,
}

pub(crate) async fn claim(pool: &Db, id: Uuid) -> Result<bool, AppError> {
    let result = sqlx::query(
        "UPDATE ticket_inbound SET status = ? WHERE id = ? AND status = ? AND deleted_at IS NULL",
    )
    .bind(STATUS_RESOLVING)
    .bind(id.to_string())
    .bind(STATUS_CLASSIFYING)
    .execute(pool)
    .await?;
    Ok(result.rows_affected() == 1)
}

pub(crate) async fn release(pool: &Db, id: Uuid) -> Result<(), AppError> {
    sqlx::query("UPDATE ticket_inbound SET status = ? WHERE id = ? AND status = ?")
        .bind(STATUS_CLASSIFYING)
        .bind(id.to_string())
        .bind(STATUS_RESOLVING)
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn stale(pool: &Db, before: DateTime<Utc>) -> Result<Vec<Uuid>, AppError> {
    let ids: Vec<String> = sqlx::query_scalar(
        "SELECT id FROM ticket_inbound WHERE status IN (?, ?) AND deleted_at IS NULL AND updated_at < ? \
         ORDER BY created_at LIMIT 100",
    )
    .bind(STATUS_CLASSIFYING)
    .bind(STATUS_RESOLVING)
    .bind(before.naive_utc())
    .fetch_all(pool)
    .await?;
    Ok(ids
        .iter()
        .filter_map(|id| Uuid::parse_str(id).ok())
        .collect())
}

pub(crate) async fn silent(pool: &Db, conversation_id: Uuid) -> Result<bool, AppError> {
    let no_reply: Option<bool> = sqlx::query_scalar(
        "SELECT t.no_reply FROM ticket_inbound i JOIN tickets t ON t.id = i.ticket_id \
         WHERE i.conversation_id = ? AND i.deleted_at IS NULL AND t.deleted_at IS NULL \
         ORDER BY i.created_at DESC LIMIT 1",
    )
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?;
    Ok(no_reply.unwrap_or(false))
}

pub(crate) async fn last_company(
    pool: &Db,
    conversation_id: Uuid,
) -> Result<Option<String>, AppError> {
    let company: Option<Option<String>> = sqlx::query_scalar(
        "SELECT t.organization_id FROM ticket_inbound i JOIN tickets t ON t.id = i.ticket_id \
         WHERE i.conversation_id = ? AND t.deleted_at IS NULL AND t.organization_id IS NOT NULL \
         ORDER BY t.created_at DESC LIMIT 1",
    )
    .bind(conversation_id.to_string())
    .fetch_optional(pool)
    .await?;
    Ok(company.flatten())
}

pub(crate) async fn awaiting_from(
    pool: &Db,
    status: &str,
    senders: &[String],
) -> Result<Vec<Uuid>, AppError> {
    if senders.is_empty() {
        return Ok(Vec::new());
    }
    let marks = vec!["?"; senders.len()].join(", ");
    let sql = format!(
        "SELECT id FROM ticket_inbound WHERE status = ? AND deleted_at IS NULL AND LOWER(sender) IN ({marks}) LIMIT 200"
    );
    let mut query = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(sql)).bind(status);
    for sender in senders {
        query = query.bind(sender);
    }
    let ids = query.fetch_all(pool).await?;
    Ok(ids
        .iter()
        .filter_map(|id| Uuid::parse_str(id).ok())
        .collect())
}

pub(crate) async fn pending_matching(
    pool: &Db,
    statuses: &[&str],
    pattern: &str,
) -> Result<Vec<Uuid>, AppError> {
    let marks = vec!["?"; statuses.len()].join(", ");
    let sql = format!(
        "SELECT id FROM ticket_inbound WHERE status IN ({marks}) AND deleted_at IS NULL \
         AND (LOWER(sender) = ? OR (LEFT(?, 1) = '@' AND LOWER(sender) LIKE CONCAT('%', ?))) LIMIT 500"
    );
    let mut query = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(sql));
    for status in statuses {
        query = query.bind(*status);
    }
    let ids = query
        .bind(pattern)
        .bind(pattern)
        .bind(pattern)
        .fetch_all(pool)
        .await?;
    Ok(ids
        .iter()
        .filter_map(|id| Uuid::parse_str(id).ok())
        .collect())
}

pub(crate) async fn verdict(pool: &Db, patterns: &[String]) -> Result<Option<String>, AppError> {
    if patterns.is_empty() {
        return Ok(None);
    }
    let marks = vec!["?"; patterns.len()].join(", ");
    let sql = format!(
        "SELECT verdict FROM ticket_inbound_senders WHERE pattern IN ({marks}) \
         ORDER BY LENGTH(pattern) DESC LIMIT 1"
    );
    let mut query = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(sql));
    for pattern in patterns {
        query = query.bind(pattern);
    }
    Ok(query.fetch_optional(pool).await?)
}

pub(crate) async fn senders(pool: &Db) -> Result<Vec<SenderRule>, AppError> {
    let rows: Vec<(String, String, String, chrono::NaiveDateTime)> = sqlx::query_as(
        "SELECT id, pattern, verdict, created_at FROM ticket_inbound_senders ORDER BY pattern",
    )
    .fetch_all(pool)
    .await?;
    Ok(rows
        .into_iter()
        .map(|(id, pattern, verdict, created_at)| SenderRule {
            id,
            pattern,
            verdict,
            created_at: created_at.and_utc(),
        })
        .collect())
}

pub(crate) async fn save_sender(
    pool: &Db,
    pattern: &str,
    verdict: &str,
    created_by: Option<&str>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ticket_inbound_senders (id, pattern, verdict, created_by) VALUES (?, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE verdict = VALUES(verdict)",
    )
    .bind(Uuid::now_v7().to_string())
    .bind(pattern)
    .bind(verdict)
    .bind(created_by)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn delete_sender(pool: &Db, id: &str) -> Result<bool, AppError> {
    let result = sqlx::query("DELETE FROM ticket_inbound_senders WHERE id = ?")
        .bind(id)
        .execute(pool)
        .await?;
    Ok(result.rows_affected() == 1)
}

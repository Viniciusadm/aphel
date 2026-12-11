use chrono::{DateTime, NaiveDateTime, Utc};
use serde_json::Value;
use sqlx::Row;
use sqlx::types::Json;

use aphel_sdk::platform::database::{Db, Tx};
use uuid::Uuid;

use aphel_kernel::errors::AppError;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Link {
    pub(crate) id: Uuid,
    pub(crate) user_id: String,
    pub(crate) chat_id: String,
    pub(crate) chat_name: Option<String>,
    pub(crate) context_from: DateTime<Utc>,
    pub(crate) created_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Pending {
    pub(crate) id: Uuid,
    pub(crate) link_id: Uuid,
    pub(crate) tool: String,
    pub(crate) input: Value,
    pub(crate) summary: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Member {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) email: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct StoredBot {
    pub(crate) bot_id: String,
    pub(crate) username: String,
    pub(crate) name: String,
    pub(crate) connected_at: DateTime<Utc>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Line {
    pub(crate) inbound: bool,
    pub(crate) body: String,
    pub(crate) at: DateTime<Utc>,
}

pub(crate) const PENDING_OPEN: &str = "open";
pub(crate) const PENDING_DONE: &str = "done";
pub(crate) const PENDING_CANCELLED: &str = "cancelled";

fn parse_uuid(value: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(value).map_err(|error| AppError::Internal(error.to_string()))
}

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn link_from_row(row: &sqlx::mysql::MySqlRow) -> Result<Link, AppError> {
    Ok(Link {
        id: parse_uuid(row.try_get::<&str, _>("id")?)?,
        user_id: row.try_get("user_id")?,
        chat_id: row.try_get("chat_id")?,
        chat_name: row.try_get("chat_name")?,
        context_from: utc(row.try_get("context_from")?),
        created_at: utc(row.try_get("created_at")?),
    })
}

pub(crate) async fn bot(pool: &Db) -> Result<Option<StoredBot>, AppError> {
    sqlx::query("SELECT bot_id, username, name, connected_at FROM assistant_telegram WHERE id = 1")
        .fetch_optional(pool)
        .await?
        .map(|row| {
            Ok(StoredBot {
                bot_id: row.try_get("bot_id")?,
                username: row.try_get("username")?,
                name: row.try_get("name")?,
                connected_at: utc(row.try_get("connected_at")?),
            })
        })
        .transpose()
}

pub(crate) async fn save_bot(
    tx: &mut Tx,
    bot: &StoredBot,
    connected_by: &str,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO assistant_telegram (id, bot_id, username, name, connected_by, connected_at) VALUES (1, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE bot_id = VALUES(bot_id), username = VALUES(username), name = VALUES(name), connected_by = VALUES(connected_by), connected_at = VALUES(connected_at)",
    )
    .bind(&bot.bot_id)
    .bind(&bot.username)
    .bind(&bot.name)
    .bind(connected_by)
    .bind(bot.connected_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn delete_bot(tx: &mut Tx) -> Result<(), AppError> {
    sqlx::query("DELETE FROM assistant_telegram WHERE id = 1")
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn link_of_chat(pool: &Db, chat_id: &str) -> Result<Option<Link>, AppError> {
    sqlx::query(
        "SELECT id, user_id, chat_id, chat_name, context_from, created_at FROM assistant_links WHERE chat_id = ?",
    )
    .bind(chat_id)
    .fetch_optional(pool)
    .await?
    .as_ref()
    .map(link_from_row)
    .transpose()
}

pub(crate) async fn link_of_user(pool: &Db, user_id: &str) -> Result<Option<Link>, AppError> {
    sqlx::query(
        "SELECT id, user_id, chat_id, chat_name, context_from, created_at FROM assistant_links WHERE user_id = ?",
    )
    .bind(user_id)
    .fetch_optional(pool)
    .await?
    .as_ref()
    .map(link_from_row)
    .transpose()
}

pub(crate) async fn save_link(
    pool: &Db,
    user_id: &str,
    chat_id: &str,
    chat_name: Option<&str>,
    now: DateTime<Utc>,
) -> Result<Link, AppError> {
    let mut tx = pool.begin().await?;
    sqlx::query("DELETE FROM assistant_links WHERE chat_id = ? OR user_id = ?")
        .bind(chat_id)
        .bind(user_id)
        .execute(&mut *tx)
        .await?;
    let link = Link {
        id: Uuid::now_v7(),
        user_id: user_id.to_owned(),
        chat_id: chat_id.to_owned(),
        chat_name: chat_name.map(str::to_owned),
        context_from: now,
        created_at: now,
    };
    sqlx::query(
        "INSERT INTO assistant_links (id, user_id, chat_id, chat_name, context_from, created_at) VALUES (?, ?, ?, ?, ?, ?)",
    )
    .bind(link.id.to_string())
    .bind(&link.user_id)
    .bind(&link.chat_id)
    .bind(&link.chat_name)
    .bind(now.naive_utc())
    .bind(now.naive_utc())
    .execute(&mut *tx)
    .await?;
    tx.commit().await?;
    Ok(link)
}

pub(crate) async fn delete_link(pool: &Db, id: Uuid, user_id: &str) -> Result<bool, AppError> {
    Ok(
        sqlx::query("DELETE FROM assistant_links WHERE id = ? AND user_id = ?")
            .bind(id.to_string())
            .bind(user_id)
            .execute(pool)
            .await?
            .rows_affected()
            > 0,
    )
}

pub(crate) async fn restart_context(
    pool: &Db,
    id: Uuid,
    now: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query("UPDATE assistant_links SET context_from = ? WHERE id = ?")
        .bind(now.naive_utc())
        .bind(id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn add_line(
    pool: &Db,
    link_id: Uuid,
    inbound: bool,
    body: &str,
    now: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO assistant_messages (id, link_id, inbound, body, created_at) VALUES (?, ?, ?, ?, ?)",
    )
    .bind(Uuid::now_v7().to_string())
    .bind(link_id.to_string())
    .bind(inbound)
    .bind(body)
    .bind(now.naive_utc())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn recent_lines(
    pool: &Db,
    link_id: Uuid,
    since: DateTime<Utc>,
    limit: u32,
) -> Result<Vec<Line>, AppError> {
    let mut lines = sqlx::query(
        "SELECT inbound, body, created_at FROM assistant_messages WHERE link_id = ? AND created_at >= ? ORDER BY created_at DESC, id DESC LIMIT ?",
    )
    .bind(link_id.to_string())
    .bind(since.naive_utc())
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(|row| {
        Ok(Line {
            inbound: row.try_get("inbound")?,
            body: row.try_get("body")?,
            at: utc(row.try_get("created_at")?),
        })
    })
    .collect::<Result<Vec<_>, AppError>>()?;
    lines.reverse();
    Ok(lines)
}

pub(crate) async fn save_code(
    pool: &Db,
    code_hash: &str,
    user_id: &str,
    expires_at: DateTime<Utc>,
) -> Result<(), AppError> {
    let mut tx = pool.begin().await?;
    sqlx::query("DELETE FROM assistant_link_codes WHERE user_id = ? OR expires_at < ?")
        .bind(user_id)
        .bind(Utc::now().naive_utc())
        .execute(&mut *tx)
        .await?;
    sqlx::query(
        "INSERT INTO assistant_link_codes (code_hash, user_id, expires_at) VALUES (?, ?, ?)",
    )
    .bind(code_hash)
    .bind(user_id)
    .bind(expires_at.naive_utc())
    .execute(&mut *tx)
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn take_code(
    pool: &Db,
    code_hash: &str,
    now: DateTime<Utc>,
) -> Result<Option<String>, AppError> {
    let mut tx = pool.begin().await?;
    let owner = sqlx::query_scalar::<_, String>(
        "SELECT user_id FROM assistant_link_codes WHERE code_hash = ? AND expires_at > ? FOR UPDATE",
    )
    .bind(code_hash)
    .bind(now.naive_utc())
    .fetch_optional(&mut *tx)
    .await?;
    sqlx::query("DELETE FROM assistant_link_codes WHERE code_hash = ?")
        .bind(code_hash)
        .execute(&mut *tx)
        .await?;
    tx.commit().await?;
    Ok(owner)
}

pub(crate) async fn open_pending(
    pool: &Db,
    pending: &Pending,
    expires_at: DateTime<Utc>,
) -> Result<(), AppError> {
    let mut tx = pool.begin().await?;
    sqlx::query("UPDATE assistant_pending SET status = ? WHERE link_id = ? AND status = ?")
        .bind(PENDING_CANCELLED)
        .bind(pending.link_id.to_string())
        .bind(PENDING_OPEN)
        .execute(&mut *tx)
        .await?;
    sqlx::query(
        "INSERT INTO assistant_pending (id, link_id, tool, input, summary, status, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(pending.id.to_string())
    .bind(pending.link_id.to_string())
    .bind(&pending.tool)
    .bind(Json(&pending.input))
    .bind(&pending.summary)
    .bind(PENDING_OPEN)
    .bind(expires_at.naive_utc())
    .execute(&mut *tx)
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn cancel_pending(pool: &Db, link_id: Uuid) -> Result<u64, AppError> {
    Ok(
        sqlx::query("UPDATE assistant_pending SET status = ? WHERE link_id = ? AND status = ?")
            .bind(PENDING_CANCELLED)
            .bind(link_id.to_string())
            .bind(PENDING_OPEN)
            .execute(pool)
            .await?
            .rows_affected(),
    )
}

pub(crate) async fn settle_pending(
    pool: &Db,
    id: Uuid,
    link_id: Uuid,
    status: &str,
    now: DateTime<Utc>,
) -> Result<Option<Pending>, AppError> {
    let mut tx = pool.begin().await?;
    let row = sqlx::query(
        "SELECT id, link_id, tool, input, summary FROM assistant_pending WHERE id = ? AND link_id = ? AND status = ? AND expires_at > ? FOR UPDATE",
    )
    .bind(id.to_string())
    .bind(link_id.to_string())
    .bind(PENDING_OPEN)
    .bind(now.naive_utc())
    .fetch_optional(&mut *tx)
    .await?;
    let Some(row) = row else {
        tx.rollback().await?;
        return Ok(None);
    };
    let Json(input): Json<Value> = row.try_get("input")?;
    let pending = Pending {
        id: parse_uuid(row.try_get::<&str, _>("id")?)?,
        link_id: parse_uuid(row.try_get::<&str, _>("link_id")?)?,
        tool: row.try_get("tool")?,
        input,
        summary: row.try_get("summary")?,
    };
    sqlx::query("UPDATE assistant_pending SET status = ? WHERE id = ?")
        .bind(status)
        .bind(pending.id.to_string())
        .execute(&mut *tx)
        .await?;
    tx.commit().await?;
    Ok(Some(pending))
}

fn member_from_row(row: &sqlx::mysql::MySqlRow) -> Result<Member, AppError> {
    Ok(Member {
        id: row.try_get("id")?,
        name: row.try_get("display_name")?,
        email: row.try_get("email")?,
    })
}

pub(crate) async fn active_members(pool: &Db) -> Result<Vec<Member>, AppError> {
    sqlx::query(
        "SELECT id, display_name, email FROM users WHERE status = 'active' ORDER BY display_name",
    )
    .fetch_all(pool)
    .await?
    .iter()
    .map(member_from_row)
    .collect()
}

pub(crate) async fn member(pool: &Db, id: &str) -> Result<Option<Member>, AppError> {
    sqlx::query("SELECT id, display_name, email FROM users WHERE id = ?")
        .bind(id)
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(member_from_row)
        .transpose()
}

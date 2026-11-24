use chrono::{DateTime, NaiveDateTime, Utc};
use serde_json::Value;
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use uuid::Uuid;

use crate::model::{Flow, FlowDefinition, SESSION_ACTIVE, Session, SessionState, SessionStep};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn flow(row: &MySqlRow) -> Result<Flow, AppError> {
    let id: String = row.try_get("id")?;
    let Json(channel_ids): Json<Vec<String>> = row.try_get("channel_ids")?;
    let Json(definition): Json<FlowDefinition> = row.try_get("definition")?;
    Ok(Flow {
        id: parse_uuid(&id, "bot_flows.id")?,
        name: row.try_get("name")?,
        channel_ids: channel_ids
            .iter()
            .filter_map(|id| Uuid::parse_str(id).ok())
            .collect(),
        definition,
        position: row.try_get("position")?,
        enabled: row.try_get("enabled")?,
        version: row.try_get("version")?,
    })
}

const FLOWS: &str =
    "SELECT id, name, channel_ids, definition, position, enabled, version FROM bot_flows ";

pub(crate) async fn flows(pool: &Db) -> Result<Vec<Flow>, AppError> {
    sqlx::query(sqlx::AssertSqlSafe(format!(
        "{FLOWS}ORDER BY position, name"
    )))
    .fetch_all(pool)
    .await?
    .iter()
    .map(flow)
    .collect()
}

pub(crate) async fn find_flow(pool: &Db, id: Uuid) -> Result<Option<Flow>, AppError> {
    sqlx::query(sqlx::AssertSqlSafe(format!("{FLOWS}WHERE id = ?")))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(flow)
        .transpose()
}

pub(crate) async fn name_taken(
    pool: &Db,
    name: &str,
    except: Option<Uuid>,
) -> Result<bool, AppError> {
    let count: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM bot_flows WHERE name = ? AND id <> ?")
            .bind(name)
            .bind(except.map(|id| id.to_string()).unwrap_or_default())
            .fetch_one(pool)
            .await?;
    Ok(count > 0)
}

fn ids(flow: &Flow) -> Vec<String> {
    flow.channel_ids.iter().map(Uuid::to_string).collect()
}

pub(crate) async fn insert_flow(tx: &mut Tx, flow: &Flow) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO bot_flows (id, name, channel_ids, definition, position, enabled, version) VALUES (?, ?, ?, ?, ?, ?, 1)",
    )
    .bind(flow.id.to_string())
    .bind(&flow.name)
    .bind(Json(ids(flow)))
    .bind(Json(&flow.definition))
    .bind(flow.position)
    .bind(flow.enabled)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn update_flow(tx: &mut Tx, flow: &Flow) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE bot_flows SET name = ?, channel_ids = ?, definition = ?, position = ?, enabled = ?, version = version + 1 \
         WHERE id = ? AND version = ?",
    )
    .bind(&flow.name)
    .bind(Json(ids(flow)))
    .bind(Json(&flow.definition))
    .bind(flow.position)
    .bind(flow.enabled)
    .bind(flow.id.to_string())
    .bind(flow.version)
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn delete_flow(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    Ok(sqlx::query("DELETE FROM bot_flows WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?
        .rows_affected()
        > 0)
}

const SESSIONS: &str = "SELECT id, flow_id, flow_name, conversation_id, party_type, party_id, profile_key, state, status, \
     outcome_note, started_at, last_activity_at, expires_at, ended_at FROM bot_sessions ";

fn session(row: &MySqlRow) -> Result<Session, AppError> {
    let id: String = row.try_get("id")?;
    let flow_id: String = row.try_get("flow_id")?;
    let conversation_id: String = row.try_get("conversation_id")?;
    let party_id: Option<String> = row.try_get("party_id")?;
    let Json(state): Json<SessionState> = row.try_get("state")?;
    let ended_at: Option<NaiveDateTime> = row.try_get("ended_at")?;
    Ok(Session {
        id: parse_uuid(&id, "bot_sessions.id")?,
        flow_id: parse_uuid(&flow_id, "bot_sessions.flow_id")?,
        flow_name: row.try_get("flow_name")?,
        conversation_id: parse_uuid(&conversation_id, "bot_sessions.conversation_id")?,
        party_type: row.try_get("party_type")?,
        party_id: party_id
            .map(|id| parse_uuid(&id, "bot_sessions.party_id"))
            .transpose()?,
        profile_key: row.try_get("profile_key")?,
        state,
        status: row.try_get("status")?,
        outcome_note: row.try_get("outcome_note")?,
        started_at: utc(row.try_get("started_at")?),
        last_activity_at: utc(row.try_get("last_activity_at")?),
        expires_at: utc(row.try_get("expires_at")?),
        ended_at: ended_at.map(utc),
    })
}

pub(crate) async fn active_session(
    tx: &mut Tx,
    conversation_id: Uuid,
) -> Result<Option<Session>, AppError> {
    sqlx::query(sqlx::AssertSqlSafe(format!(
        "{SESSIONS}WHERE conversation_id = ? AND status = ? ORDER BY started_at DESC LIMIT 1 FOR UPDATE"
    )))
    .bind(conversation_id.to_string())
    .bind(SESSION_ACTIVE)
    .fetch_optional(&mut **tx)
    .await?
    .as_ref()
    .map(session)
    .transpose()
}

pub(crate) async fn insert_session(tx: &mut Tx, session: &Session) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO bot_sessions (id, flow_id, flow_name, conversation_id, party_type, party_id, profile_key, state, status, \
         started_at, last_activity_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(session.id.to_string())
    .bind(session.flow_id.to_string())
    .bind(&session.flow_name)
    .bind(session.conversation_id.to_string())
    .bind(&session.party_type)
    .bind(session.party_id.map(|id| id.to_string()))
    .bind(&session.profile_key)
    .bind(Json(&session.state))
    .bind(&session.status)
    .bind(session.started_at.naive_utc())
    .bind(session.last_activity_at.naive_utc())
    .bind(session.expires_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn save_session(tx: &mut Tx, session: &Session) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE bot_sessions SET state = ?, status = ?, outcome_note = ?, last_activity_at = ?, expires_at = ?, ended_at = ? WHERE id = ?",
    )
    .bind(Json(&session.state))
    .bind(&session.status)
    .bind(&session.outcome_note)
    .bind(session.last_activity_at.naive_utc())
    .bind(session.expires_at.naive_utc())
    .bind(session.ended_at.map(|at| at.naive_utc()))
    .bind(session.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn expired_sessions(
    pool: &Db,
    now: DateTime<Utc>,
    limit: u32,
) -> Result<Vec<Session>, AppError> {
    sqlx::query(sqlx::AssertSqlSafe(format!(
        "{SESSIONS}WHERE status = ? AND expires_at < ? ORDER BY expires_at LIMIT ?"
    )))
    .bind(SESSION_ACTIVE)
    .bind(now.naive_utc())
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(session)
    .collect()
}

pub(crate) async fn conversation_sessions(
    pool: &Db,
    conversation_id: Uuid,
) -> Result<Vec<Session>, AppError> {
    sqlx::query(sqlx::AssertSqlSafe(format!(
        "{SESSIONS}WHERE conversation_id = ? ORDER BY started_at DESC LIMIT 20"
    )))
    .bind(conversation_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(session)
    .collect()
}

pub(crate) async fn recent_sessions(pool: &Db, limit: u32) -> Result<Vec<Session>, AppError> {
    sqlx::query(sqlx::AssertSqlSafe(format!(
        "{SESSIONS}ORDER BY started_at DESC LIMIT ?"
    )))
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(session)
    .collect()
}

pub(crate) async fn step_exists(tx: &mut Tx, message_id: Uuid) -> Result<bool, AppError> {
    let count: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM bot_session_steps WHERE message_id = ?")
            .bind(message_id.to_string())
            .fetch_one(&mut **tx)
            .await?;
    Ok(count > 0)
}

pub(crate) async fn insert_step(
    tx: &mut Tx,
    session_id: Uuid,
    kind: &str,
    message_id: Option<Uuid>,
    input: Option<&str>,
    output: Option<&Value>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO bot_session_steps (id, session_id, position, kind, message_id, input, output) \
         SELECT ?, ?, COALESCE(MAX(position), 0) + 1, ?, ?, ?, ? FROM bot_session_steps WHERE session_id = ?",
    )
    .bind(Uuid::now_v7().to_string())
    .bind(session_id.to_string())
    .bind(kind)
    .bind(message_id.map(|id| id.to_string()))
    .bind(input)
    .bind(output.map(Json))
    .bind(session_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn steps(pool: &Db, session_id: Uuid) -> Result<Vec<SessionStep>, AppError> {
    sqlx::query(
        "SELECT position, kind, message_id, input, output, created_at FROM bot_session_steps WHERE session_id = ? ORDER BY position",
    )
    .bind(session_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(|row| {
        let message_id: Option<String> = row.try_get("message_id")?;
        let output: Option<Json<Value>> = row.try_get("output")?;
        Ok(SessionStep {
            position: row.try_get("position")?,
            kind: row.try_get("kind")?,
            message_id: message_id.and_then(|id| Uuid::parse_str(&id).ok()),
            input: row.try_get("input")?,
            output: output.map(|Json(value)| value),
            created_at: utc(row.try_get("created_at")?),
        })
    })
    .collect()
}

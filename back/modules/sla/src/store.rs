use chrono::{DateTime, NaiveDateTime, Utc};
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use uuid::Uuid;

use crate::model::{Clock, ClockState, Policy};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::{invalid_column, parse_uuid};

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn optional_uuid(row: &MySqlRow, column: &str) -> Result<Option<Uuid>, AppError> {
    let value: Option<String> = row.try_get(column)?;
    value.map(|value| parse_uuid(&value, column)).transpose()
}

fn json<T: serde::de::DeserializeOwned>(row: &MySqlRow, column: &str) -> Result<T, AppError> {
    let value: serde_json::Value = row.try_get(column)?;
    serde_json::from_value(value).map_err(|_| invalid_column(column, "invalid JSON"))
}

fn policy(row: &MySqlRow) -> Result<Policy, AppError> {
    let id: String = row.try_get("id")?;
    Ok(Policy {
        id: parse_uuid(&id, "sla_policies.id")?,
        name: row.try_get("name")?,
        record_type: row.try_get("record_type")?,
        match_rules: json(row, "match_rules")?,
        calendar_id: optional_uuid(row, "calendar_id")?,
        paused_stage_ids: json(row, "paused_stage_ids")?,
        targets: json(row, "targets")?,
        position: row.try_get("position")?,
        is_active: row.try_get("is_active")?,
        created_at: utc(row.try_get("created_at")?),
        updated_at: utc(row.try_get("updated_at")?),
    })
}

macro_rules! policies {
    () => {
        "SELECT id, name, record_type, match_rules, calendar_id, paused_stage_ids, targets, \
         position, is_active, created_at, updated_at FROM sla_policies "
    };
}

pub(crate) async fn policies(pool: &Db) -> Result<Vec<Policy>, AppError> {
    sqlx::query(concat!(policies!(), "ORDER BY record_type, position, name"))
        .fetch_all(pool)
        .await?
        .iter()
        .map(policy)
        .collect()
}

pub(crate) async fn active_policies(pool: &Db, record_type: &str) -> Result<Vec<Policy>, AppError> {
    sqlx::query(concat!(
        policies!(),
        "WHERE record_type = ? AND is_active = TRUE ORDER BY position, name"
    ))
    .bind(record_type)
    .fetch_all(pool)
    .await?
    .iter()
    .map(policy)
    .collect()
}

pub(crate) async fn find_policy(pool: &Db, id: Uuid) -> Result<Option<Policy>, AppError> {
    sqlx::query(concat!(policies!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(policy)
        .transpose()
}

pub(crate) async fn name_taken(
    pool: &Db,
    name: &str,
    except: Option<Uuid>,
) -> Result<bool, AppError> {
    let count: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM sla_policies WHERE name = ? AND id <> ?")
            .bind(name)
            .bind(except.map(|id| id.to_string()).unwrap_or_default())
            .fetch_one(pool)
            .await?;
    Ok(count > 0)
}

pub(crate) async fn count_policies(pool: &Db) -> Result<i64, AppError> {
    Ok(sqlx::query_scalar("SELECT COUNT(*) FROM sla_policies")
        .fetch_one(pool)
        .await?)
}

pub(crate) async fn save_policy(tx: &mut Tx, policy: &Policy) -> Result<(), AppError> {
    let as_json = |value: serde_json::Value| value.to_string();
    sqlx::query(
        "INSERT INTO sla_policies (id, name, record_type, match_rules, calendar_id, paused_stage_ids, \
         targets, position, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE name = VALUES(name), record_type = VALUES(record_type), \
         match_rules = VALUES(match_rules), calendar_id = VALUES(calendar_id), \
         paused_stage_ids = VALUES(paused_stage_ids), targets = VALUES(targets), \
         position = VALUES(position), is_active = VALUES(is_active), updated_at = VALUES(updated_at)",
    )
    .bind(policy.id.to_string())
    .bind(&policy.name)
    .bind(&policy.record_type)
    .bind(as_json(serde_json::json!(policy.match_rules)))
    .bind(policy.calendar_id.map(|id| id.to_string()))
    .bind(as_json(serde_json::json!(
        policy
            .paused_stage_ids
            .iter()
            .map(ToString::to_string)
            .collect::<Vec<_>>()
    )))
    .bind(as_json(serde_json::json!(policy.targets)))
    .bind(policy.position)
    .bind(policy.is_active)
    .bind(policy.created_at.naive_utc())
    .bind(policy.updated_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn delete_policy(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    Ok(sqlx::query("DELETE FROM sla_policies WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?
        .rows_affected()
        > 0)
}

fn clock(row: &MySqlRow) -> Result<Clock, AppError> {
    let id: String = row.try_get("id")?;
    let policy_id: String = row.try_get("policy_id")?;
    let record_id: String = row.try_get("record_id")?;
    let state: String = row.try_get("state")?;
    let paused_at: Option<NaiveDateTime> = row.try_get("paused_at")?;
    let completed_at: Option<NaiveDateTime> = row.try_get("completed_at")?;
    Ok(Clock {
        id: parse_uuid(&id, "sla_clocks.id")?,
        policy_id: parse_uuid(&policy_id, "sla_clocks.policy_id")?,
        record_type: row.try_get("record_type")?,
        record_id: parse_uuid(&record_id, "sla_clocks.record_id")?,
        metric: row.try_get("metric")?,
        target_minutes: row.try_get("target_minutes")?,
        warning_percent: row.try_get("warning_percent")?,
        critical_percent: row.try_get("critical_percent")?,
        calendar_id: optional_uuid(row, "calendar_id")?,
        team_id: optional_uuid(row, "team_id")?,
        started_at: utc(row.try_get("started_at")?),
        due_at: utc(row.try_get("due_at")?),
        paused_at: paused_at.map(utc),
        paused_minutes: row.try_get("paused_minutes")?,
        completed_at: completed_at.map(utc),
        state: ClockState::parse(&state)
            .ok_or_else(|| invalid_column("sla_clocks.state", &state))?,
        level: row.try_get("level")?,
        breach_announced: row.try_get("breach_announced")?,
    })
}

macro_rules! clocks {
    () => {
        "SELECT id, policy_id, record_type, record_id, metric, target_minutes, warning_percent, \
         critical_percent, calendar_id, team_id, started_at, due_at, paused_at, paused_minutes, \
         completed_at, state, level, breach_announced FROM sla_clocks "
    };
}

pub(crate) async fn clocks_of(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
) -> Result<Vec<Clock>, AppError> {
    sqlx::query(concat!(
        clocks!(),
        "WHERE record_type = ? AND record_id = ? ORDER BY metric"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(clock)
    .collect()
}

pub(crate) async fn lock_clocks(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
) -> Result<Vec<Clock>, AppError> {
    sqlx::query(concat!(
        clocks!(),
        "WHERE record_type = ? AND record_id = ? ORDER BY metric FOR UPDATE"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .fetch_all(&mut **tx)
    .await?
    .iter()
    .map(clock)
    .collect()
}

pub(crate) async fn running(pool: &Db, limit: u32) -> Result<Vec<Clock>, AppError> {
    sqlx::query(concat!(
        clocks!(),
        "WHERE state = 'running' AND level <> 'breached' ORDER BY due_at LIMIT ?"
    ))
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(clock)
    .collect()
}

pub(crate) async fn open_clocks(
    pool: &Db,
    record_type: &str,
    limit: u32,
) -> Result<Vec<Clock>, AppError> {
    sqlx::query(concat!(
        clocks!(),
        "WHERE record_type = ? AND completed_at IS NULL AND state IN ('running', 'paused', 'breached') \
         ORDER BY due_at LIMIT ?"
    ))
    .bind(record_type)
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(clock)
    .collect()
}

pub(crate) async fn save_clock(
    tx: &mut Tx,
    clock: &Clock,
    now: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO sla_clocks (id, policy_id, record_type, record_id, metric, target_minutes, \
         warning_percent, critical_percent, calendar_id, team_id, started_at, due_at, paused_at, \
         paused_minutes, completed_at, state, level, breach_announced, updated_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE due_at = VALUES(due_at), paused_at = VALUES(paused_at), \
         paused_minutes = VALUES(paused_minutes), completed_at = VALUES(completed_at), \
         state = VALUES(state), level = VALUES(level), breach_announced = VALUES(breach_announced), \
         updated_at = VALUES(updated_at)",
    )
    .bind(clock.id.to_string())
    .bind(clock.policy_id.to_string())
    .bind(&clock.record_type)
    .bind(clock.record_id.to_string())
    .bind(&clock.metric)
    .bind(clock.target_minutes)
    .bind(clock.warning_percent)
    .bind(clock.critical_percent)
    .bind(clock.calendar_id.map(|id| id.to_string()))
    .bind(clock.team_id.map(|id| id.to_string()))
    .bind(clock.started_at.naive_utc())
    .bind(clock.due_at.naive_utc())
    .bind(clock.paused_at.map(|at| at.naive_utc()))
    .bind(clock.paused_minutes)
    .bind(clock.completed_at.map(|at| at.naive_utc()))
    .bind(clock.state.as_str())
    .bind(&clock.level)
    .bind(clock.breach_announced)
    .bind(now.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn forget_record(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query("DELETE FROM sla_clocks WHERE record_type = ? AND record_id = ?")
        .bind(record_type)
        .bind(record_id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

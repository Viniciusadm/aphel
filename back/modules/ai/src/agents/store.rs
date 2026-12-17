use chrono::{DateTime, NaiveDateTime, Utc};
use serde_json::Value;
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use uuid::Uuid;

use crate::agents::model::{Agent, OUTCOME_HANDOFF, OUTCOME_WAITING_REPLY, Run, Step};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

macro_rules! agents {
    () => {
        "SELECT id, name, record_type, instructions, conditions, tools, success_conditions, requires_approval, approval_scope, max_steps, \
         tier, position, enabled, version \
         FROM ai_agents "
    };
}

fn agent(row: &MySqlRow) -> Result<Agent, AppError> {
    let id: String = row.try_get("id")?;
    let conditions: Option<Json<Value>> = row.try_get("conditions")?;
    let Json(tools): Json<Vec<String>> = row.try_get("tools")?;
    let success_conditions: Option<Json<Value>> = row.try_get("success_conditions")?;
    Ok(Agent {
        id: parse_uuid(&id, "ai_agents.id")?,
        name: row.try_get("name")?,
        record_type: row.try_get("record_type")?,
        instructions: row.try_get("instructions")?,
        conditions: conditions.map(|Json(value)| value),
        tools,
        success_conditions: success_conditions.map(|Json(value)| value),
        requires_approval: row.try_get("requires_approval")?,
        approval_scope: row.try_get("approval_scope")?,
        max_steps: u32::from(row.try_get::<u16, _>("max_steps")?),
        tier: row.try_get("tier")?,
        position: row.try_get("position")?,
        enabled: row.try_get("enabled")?,
        version: row.try_get("version")?,
    })
}

pub(crate) async fn agents(pool: &Db) -> Result<Vec<Agent>, AppError> {
    sqlx::query(concat!(agents!(), "ORDER BY record_type, position, name"))
        .fetch_all(pool)
        .await?
        .iter()
        .map(agent)
        .collect()
}

pub(crate) async fn agents_for(pool: &Db, record_type: &str) -> Result<Vec<Agent>, AppError> {
    sqlx::query(concat!(
        agents!(),
        "WHERE record_type = ? AND enabled = TRUE ORDER BY position, name"
    ))
    .bind(record_type)
    .fetch_all(pool)
    .await?
    .iter()
    .map(agent)
    .collect()
}

pub(crate) async fn find_agent(pool: &Db, id: Uuid) -> Result<Option<Agent>, AppError> {
    sqlx::query(concat!(agents!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(agent)
        .transpose()
}

pub(crate) async fn name_taken(
    pool: &Db,
    name: &str,
    except: Option<Uuid>,
) -> Result<bool, AppError> {
    let count: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM ai_agents WHERE name = ? AND id <> ?")
            .bind(name)
            .bind(except.map(|id| id.to_string()).unwrap_or_default())
            .fetch_one(pool)
            .await?;
    Ok(count > 0)
}

pub(crate) async fn insert_agent(tx: &mut Tx, agent: &Agent) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_agents (id, name, record_type, instructions, conditions, tools, success_conditions, requires_approval, \
         approval_scope, max_steps, tier, position, enabled, version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)",
    )
    .bind(agent.id.to_string())
    .bind(&agent.name)
    .bind(&agent.record_type)
    .bind(&agent.instructions)
    .bind(agent.conditions.as_ref().map(Json))
    .bind(Json(&agent.tools))
    .bind(agent.success_conditions.as_ref().map(Json))
    .bind(agent.requires_approval)
    .bind(&agent.approval_scope)
    .bind(agent.max_steps)
    .bind(&agent.tier)
    .bind(agent.position)
    .bind(agent.enabled)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn update_agent(tx: &mut Tx, agent: &Agent) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE ai_agents SET name = ?, record_type = ?, instructions = ?, conditions = ?, tools = ?, success_conditions = ?, \
         requires_approval = ?, approval_scope = ?, max_steps = ?, tier = ?, position = ?, enabled = ?, version = version + 1 \
         WHERE id = ? AND version = ?",
    )
    .bind(&agent.name)
    .bind(&agent.record_type)
    .bind(&agent.instructions)
    .bind(agent.conditions.as_ref().map(Json))
    .bind(Json(&agent.tools))
    .bind(agent.success_conditions.as_ref().map(Json))
    .bind(agent.requires_approval)
    .bind(&agent.approval_scope)
    .bind(agent.max_steps)
    .bind(&agent.tier)
    .bind(agent.position)
    .bind(agent.enabled)
    .bind(agent.id.to_string())
    .bind(agent.version)
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn delete_agent(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    Ok(sqlx::query("DELETE FROM ai_agents WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?
        .rows_affected()
        > 0)
}

macro_rules! runs {
    () => {
        "SELECT id, agent_id, agent_name, record_type, record_id, mode, status, requested_by, output, error, \
         started_at, finished_at FROM ai_agent_runs "
    };
}

fn run(row: &MySqlRow) -> Result<Run, AppError> {
    let id: String = row.try_get("id")?;
    let agent_id: String = row.try_get("agent_id")?;
    let record_id: String = row.try_get("record_id")?;
    let output: Option<Json<Value>> = row.try_get("output")?;
    let finished_at: Option<NaiveDateTime> = row.try_get("finished_at")?;
    Ok(Run {
        id: parse_uuid(&id, "ai_agent_runs.id")?,
        agent_id: parse_uuid(&agent_id, "ai_agent_runs.agent_id")?,
        agent_name: row.try_get("agent_name")?,
        record_type: row.try_get("record_type")?,
        record_id: parse_uuid(&record_id, "ai_agent_runs.record_id")?,
        mode: row.try_get("mode")?,
        status: row.try_get("status")?,
        requested_by: row.try_get("requested_by")?,
        output: output.map(|Json(value)| value),
        error: row.try_get("error")?,
        started_at: utc(row.try_get("started_at")?),
        finished_at: finished_at.map(utc),
    })
}

pub(crate) async fn insert_run(pool: &Db, run: &Run) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_agent_runs (id, agent_id, agent_name, record_type, record_id, mode, status, requested_by, started_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(run.id.to_string())
    .bind(run.agent_id.to_string())
    .bind(&run.agent_name)
    .bind(&run.record_type)
    .bind(run.record_id.to_string())
    .bind(&run.mode)
    .bind(&run.status)
    .bind(&run.requested_by)
    .bind(run.started_at.naive_utc())
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn finish_run(tx: &mut Tx, run: &Run) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE ai_agent_runs SET status = ?, output = ?, error = ?, finished_at = ? WHERE id = ?",
    )
    .bind(&run.status)
    .bind(run.output.as_ref().map(Json))
    .bind(&run.error)
    .bind(run.finished_at.map(|at| at.naive_utc()))
    .bind(run.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn find_run(pool: &Db, id: Uuid) -> Result<Option<Run>, AppError> {
    sqlx::query(concat!(runs!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(run)
        .transpose()
}

pub(crate) async fn last_run(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
) -> Result<Option<Run>, AppError> {
    sqlx::query(concat!(
        runs!(),
        "WHERE record_type = ? AND record_id = ? ORDER BY started_at DESC LIMIT 1"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .fetch_optional(pool)
    .await?
    .as_ref()
    .map(run)
    .transpose()
}

pub(crate) async fn insert_step(pool: &Db, step: &Step) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_agent_run_steps (id, run_id, position, kind, tool, input, output, status, error, model, call_id, \
         started_at, duration_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(step.id.to_string())
    .bind(step.run_id.to_string())
    .bind(i32::try_from(step.position).unwrap_or(i32::MAX))
    .bind(&step.kind)
    .bind(&step.tool)
    .bind(step.input.as_ref().map(Json))
    .bind(step.output.as_ref().map(Json))
    .bind(&step.status)
    .bind(&step.error)
    .bind(&step.model)
    .bind(&step.call_id)
    .bind(step.started_at.naive_utc())
    .bind(step.duration_ms)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn steps(pool: &Db, run_id: Uuid) -> Result<Vec<Step>, AppError> {
    sqlx::query(
        "SELECT id, run_id, position, kind, tool, input, output, status, error, model, call_id, started_at, duration_ms \
         FROM ai_agent_run_steps WHERE run_id = ? ORDER BY position",
    )
    .bind(run_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(|row| {
        let id: String = row.try_get("id")?;
        let input: Option<Json<Value>> = row.try_get("input")?;
        let output: Option<Json<Value>> = row.try_get("output")?;
        Ok(Step {
            id: parse_uuid(&id, "ai_agent_run_steps.id")?,
            run_id,
            position: u32::try_from(row.try_get::<i32, _>("position")?).unwrap_or_default(),
            kind: row.try_get("kind")?,
            tool: row.try_get("tool")?,
            input: input.map(|Json(value)| value),
            output: output.map(|Json(value)| value),
            status: row.try_get("status")?,
            error: row.try_get("error")?,
            model: row.try_get("model")?,
            call_id: row.try_get("call_id")?,
            started_at: utc(row.try_get("started_at")?),
            duration_ms: row.try_get("duration_ms")?,
        })
    })
    .collect()
}

pub(crate) async fn forget_record(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query("DELETE FROM ai_agent_runs WHERE record_type = ? AND record_id = ?")
        .bind(record_type)
        .bind(record_id.to_string())
        .execute(&mut **tx)
        .await?;
    sqlx::query(
        "DELETE FROM ai_agent_waits WHERE (record_type = ? AND record_id = ?) \
         OR (awaited_record_type = ? AND awaited_record_id = ?)",
    )
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(record_type)
    .bind(record_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) struct Awaited {
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) document_type: String,
}

pub(crate) struct Wait {
    pub(crate) agent_id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
}

pub(crate) async fn save_waits(pool: &Db, run: &Run, awaited: &[Awaited]) -> Result<(), AppError> {
    for item in awaited {
        sqlx::query(
            "INSERT INTO ai_agent_waits (id, agent_id, record_type, record_id, awaited_record_type, awaited_record_id, document_type) \
             VALUES (?, ?, ?, ?, ?, ?, ?) \
             ON DUPLICATE KEY UPDATE agent_id = VALUES(agent_id), created_at = CURRENT_TIMESTAMP(6)",
        )
        .bind(Uuid::now_v7().to_string())
        .bind(run.agent_id.to_string())
        .bind(&run.record_type)
        .bind(run.record_id.to_string())
        .bind(&item.record_type)
        .bind(item.record_id.to_string())
        .bind(&item.document_type)
        .execute(pool)
        .await?;
    }
    Ok(())
}

pub(crate) async fn clear_waits(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query("DELETE FROM ai_agent_waits WHERE record_type = ? AND record_id = ?")
        .bind(record_type)
        .bind(record_id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn take_stale_waits(
    tx: &mut Tx,
    hours: i64,
) -> Result<Vec<(Wait, Awaited)>, AppError> {
    let rows = sqlx::query(
        "SELECT id, agent_id, record_type, record_id, awaited_record_type, awaited_record_id, document_type \
         FROM ai_agent_waits WHERE created_at < NOW(6) - INTERVAL ? HOUR ORDER BY created_at LIMIT 200 FOR UPDATE",
    )
    .bind(hours)
    .fetch_all(&mut **tx)
    .await?;
    let mut waits = Vec::with_capacity(rows.len());
    for row in &rows {
        let id: String = row.try_get("id")?;
        sqlx::query("DELETE FROM ai_agent_waits WHERE id = ?")
            .bind(&id)
            .execute(&mut **tx)
            .await?;
        let agent_id: String = row.try_get("agent_id")?;
        let record_id: String = row.try_get("record_id")?;
        let awaited_id: String = row.try_get("awaited_record_id")?;
        waits.push((
            Wait {
                agent_id: parse_uuid(&agent_id, "ai_agent_waits.agent_id")?,
                record_type: row.try_get("record_type")?,
                record_id: parse_uuid(&record_id, "ai_agent_waits.record_id")?,
            },
            Awaited {
                record_type: row.try_get("awaited_record_type")?,
                record_id: parse_uuid(&awaited_id, "ai_agent_waits.awaited_record_id")?,
                document_type: row.try_get("document_type")?,
            },
        ));
    }
    Ok(waits)
}

pub(crate) async fn take_waits(
    tx: &mut Tx,
    awaited_record_type: &str,
    awaited_record_id: &str,
    document_type: &str,
) -> Result<Vec<Wait>, AppError> {
    let rows = sqlx::query(
        "SELECT id, agent_id, record_type, record_id FROM ai_agent_waits \
         WHERE awaited_record_type = ? AND awaited_record_id = ? AND document_type = ? FOR UPDATE",
    )
    .bind(awaited_record_type)
    .bind(awaited_record_id)
    .bind(document_type)
    .fetch_all(&mut **tx)
    .await?;
    let mut waits = Vec::with_capacity(rows.len());
    for row in &rows {
        let id: String = row.try_get("id")?;
        sqlx::query("DELETE FROM ai_agent_waits WHERE id = ?")
            .bind(&id)
            .execute(&mut **tx)
            .await?;
        let agent_id: String = row.try_get("agent_id")?;
        let record_id: String = row.try_get("record_id")?;
        waits.push(Wait {
            agent_id: parse_uuid(&agent_id, "ai_agent_waits.agent_id")?,
            record_type: row.try_get("record_type")?,
            record_id: parse_uuid(&record_id, "ai_agent_waits.record_id")?,
        });
    }
    Ok(waits)
}

pub(crate) async fn take_reply_wait(tx: &mut Tx, run_id: Uuid) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE ai_agent_runs SET output = JSON_SET(output, '$.outcome', ?) \
         WHERE id = ? AND JSON_UNQUOTE(JSON_EXTRACT(output, '$.outcome')) = ?",
    )
    .bind(OUTCOME_HANDOFF)
    .bind(run_id.to_string())
    .bind(OUTCOME_WAITING_REPLY)
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn runs_in_mode(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
    mode: &str,
) -> Result<i64, AppError> {
    Ok(sqlx::query_scalar(
        "SELECT COUNT(*) FROM ai_agent_runs WHERE record_type = ? AND record_id = ? AND mode = ?",
    )
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(mode)
    .fetch_one(pool)
    .await?)
}

pub(crate) async fn has_run_in_mode(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
    mode: &str,
) -> Result<bool, AppError> {
    Ok(runs_in_mode(pool, record_type, record_id, mode).await? > 0)
}

pub(crate) async fn settle_waiting_steps(
    pool: &Db,
    run_id: Uuid,
    waiting: &str,
    status: &str,
) -> Result<(), AppError> {
    sqlx::query("UPDATE ai_agent_run_steps SET status = ? WHERE run_id = ? AND status = ?")
        .bind(status)
        .bind(run_id.to_string())
        .bind(waiting)
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn hold_run(
    tx: &mut Tx,
    run_id: Uuid,
    status: &str,
    action_id: Uuid,
    action: &Value,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE ai_agent_runs SET status = ?, pending_action_id = ?, pending_action = ? WHERE id = ?",
    )
    .bind(status)
    .bind(action_id.to_string())
    .bind(Json(action))
    .bind(run_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn claim_held_run(
    tx: &mut Tx,
    action_id: Uuid,
    held_status: &str,
    running_status: &str,
) -> Result<Option<(Run, Value)>, AppError> {
    let Some(row) = sqlx::query(concat!(
        runs!(),
        "WHERE pending_action_id = ? AND status = ? FOR UPDATE"
    ))
    .bind(action_id.to_string())
    .bind(held_status)
    .fetch_optional(&mut **tx)
    .await?
    else {
        return Ok(None);
    };
    let mut held = run(&row)?;
    let Json(action): Json<Value> =
        sqlx::query_scalar("SELECT pending_action FROM ai_agent_runs WHERE id = ?")
            .bind(held.id.to_string())
            .fetch_one(&mut **tx)
            .await?;
    sqlx::query(
        "UPDATE ai_agent_runs SET status = ?, pending_action_id = NULL, pending_action = NULL WHERE id = ?",
    )
    .bind(running_status)
    .bind(held.id.to_string())
    .execute(&mut **tx)
    .await?;
    held.status = running_status.to_owned();
    Ok(Some((held, action)))
}

pub(crate) async fn last_position(pool: &Db, run_id: Uuid) -> Result<u32, AppError> {
    let position: Option<i32> =
        sqlx::query_scalar("SELECT MAX(position) FROM ai_agent_run_steps WHERE run_id = ?")
            .bind(run_id.to_string())
            .fetch_one(pool)
            .await?;
    Ok(position
        .and_then(|value| u32::try_from(value).ok())
        .unwrap_or(0))
}

pub(crate) struct Handoff {
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) agent: String,
    pub(crate) text: String,
    pub(crate) at: DateTime<Utc>,
}

pub(crate) async fn handoffs(
    pool: &Db,
    since: DateTime<Utc>,
    limit: u32,
) -> Result<Vec<Handoff>, AppError> {
    sqlx::query(
        "SELECT r.record_type, r.record_id, r.agent_name, r.output, r.started_at FROM ai_agent_runs r \
         WHERE r.started_at >= ? AND JSON_UNQUOTE(JSON_EXTRACT(r.output, '$.outcome')) = 'handoff' \
         ORDER BY r.started_at DESC LIMIT ?",
    )
    .bind(since.naive_utc())
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(|row| {
        let output = row
            .try_get::<Option<Json<Value>>, _>("output")?
            .map(|output| output.0)
            .unwrap_or_default();
        let text = ["note", "summary"]
            .iter()
            .filter_map(|key| output.get(*key).and_then(Value::as_str))
            .map(str::trim)
            .find(|text| !text.is_empty())
            .unwrap_or_default()
            .to_owned();
        Ok(Handoff {
            record_type: row.try_get("record_type")?,
            record_id: row.try_get("record_id")?,
            agent: row.try_get("agent_name")?,
            text,
            at: row.try_get::<NaiveDateTime, _>("started_at")?.and_utc(),
        })
    })
    .collect()
}

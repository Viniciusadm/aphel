use chrono::{DateTime, NaiveDateTime, Utc};
use serde_json::Value;
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use uuid::Uuid;

use crate::fields::model::{
    DECISION_SUPERSEDED, Decision, EXAMPLE_APPROVED, Example, OPEN_DECISIONS, Run, StoredRule,
};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn json_of(value: Option<&Value>) -> Option<Json<&Value>> {
    value.filter(|value| !value.is_null()).map(Json)
}

fn rule(row: &MySqlRow) -> Result<StoredRule, AppError> {
    let id: String = row.try_get("id")?;
    Ok(StoredRule {
        id: parse_uuid(&id, "ai_field_rules.id")?,
        record_type: row.try_get("record_type")?,
        field_key: row.try_get("field_key")?,
        kind: row.try_get("kind")?,
        instructions: row.try_get("instructions")?,
        threshold: row.try_get("threshold")?,
        enabled: row.try_get("enabled")?,
    })
}

pub(crate) async fn rules(
    pool: &Db,
    record_type: Option<&str>,
) -> Result<Vec<StoredRule>, AppError> {
    let mut query = sqlx::QueryBuilder::new(
        "SELECT id, record_type, field_key, kind, instructions, threshold, enabled FROM ai_field_rules",
    );
    if let Some(record_type) = record_type {
        query.push(" WHERE record_type = ").push_bind(record_type);
    }
    query.push(" ORDER BY record_type, field_key");
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(rule)
        .collect()
}

pub(crate) async fn upsert_rule(tx: &mut Tx, rule: &StoredRule) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_field_rules (id, record_type, field_key, kind, instructions, threshold, enabled) \
         VALUES (?, ?, ?, ?, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE kind = VALUES(kind), instructions = VALUES(instructions), \
         threshold = VALUES(threshold), enabled = VALUES(enabled)",
    )
    .bind(rule.id.to_string())
    .bind(&rule.record_type)
    .bind(&rule.field_key)
    .bind(&rule.kind)
    .bind(&rule.instructions)
    .bind(rule.threshold)
    .bind(rule.enabled)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn delete_rule(
    tx: &mut Tx,
    record_type: &str,
    field_key: &str,
) -> Result<bool, AppError> {
    Ok(
        sqlx::query("DELETE FROM ai_field_rules WHERE record_type = ? AND field_key = ?")
            .bind(record_type)
            .bind(field_key)
            .execute(&mut **tx)
            .await?
            .rows_affected()
            > 0,
    )
}

pub(crate) async fn insert_run(pool: &Db, run: &Run) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_field_runs (id, record_type, record_id, trigger_kind, input_text, model, status, error, requested_by) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(run.id.to_string())
    .bind(&run.record_type)
    .bind(run.record_id.to_string())
    .bind(&run.trigger)
    .bind(&run.input_text)
    .bind(&run.model)
    .bind(&run.status)
    .bind(&run.error)
    .bind(&run.requested_by)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn input_text_of(pool: &Db, run_id: Uuid) -> Result<Option<String>, AppError> {
    Ok(
        sqlx::query_scalar("SELECT input_text FROM ai_field_runs WHERE id = ?")
            .bind(run_id.to_string())
            .fetch_optional(pool)
            .await?,
    )
}

macro_rules! decisions {
    () => {
        "SELECT id, run_id, record_type, record_id, field_key, kind, value, value_label, confidence, \
         threshold, rationale, status, model, call_id, resolved_by, resolved_at, created_at \
         FROM ai_field_decisions "
    };
}

fn decision(row: &MySqlRow) -> Result<Decision, AppError> {
    let id: String = row.try_get("id")?;
    let run_id: String = row.try_get("run_id")?;
    let record_id: String = row.try_get("record_id")?;
    let value: Option<Json<Value>> = row.try_get("value")?;
    let resolved_at: Option<NaiveDateTime> = row.try_get("resolved_at")?;
    Ok(Decision {
        id: parse_uuid(&id, "ai_field_decisions.id")?,
        run_id: parse_uuid(&run_id, "ai_field_decisions.run_id")?,
        record_type: row.try_get("record_type")?,
        record_id: parse_uuid(&record_id, "ai_field_decisions.record_id")?,
        field_key: row.try_get("field_key")?,
        kind: row.try_get("kind")?,
        value: value.map(|Json(value)| value),
        value_label: row.try_get("value_label")?,
        confidence: row.try_get("confidence")?,
        threshold: row.try_get("threshold")?,
        rationale: row.try_get("rationale")?,
        status: row.try_get("status")?,
        model: row.try_get("model")?,
        call_id: row.try_get("call_id")?,
        resolved_by: row.try_get("resolved_by")?,
        resolved_at: resolved_at.map(utc),
        created_at: utc(row.try_get("created_at")?),
    })
}

pub(crate) async fn insert_decision(tx: &mut Tx, decision: &Decision) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_field_decisions (id, run_id, record_type, record_id, field_key, kind, value, value_label, \
         confidence, threshold, rationale, status, model, call_id, created_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(decision.id.to_string())
    .bind(decision.run_id.to_string())
    .bind(&decision.record_type)
    .bind(decision.record_id.to_string())
    .bind(&decision.field_key)
    .bind(&decision.kind)
    .bind(json_of(decision.value.as_ref()))
    .bind(&decision.value_label)
    .bind(decision.confidence)
    .bind(decision.threshold)
    .bind(&decision.rationale)
    .bind(&decision.status)
    .bind(&decision.model)
    .bind(&decision.call_id)
    .bind(decision.created_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn supersede_open(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
    field_key: &str,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE ai_field_decisions SET status = ? \
         WHERE record_type = ? AND record_id = ? AND field_key = ? AND status IN (?, ?)",
    )
    .bind(DECISION_SUPERSEDED)
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(field_key)
    .bind(OPEN_DECISIONS[0])
    .bind(OPEN_DECISIONS[1])
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn open_decision(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
    field_key: &str,
) -> Result<Option<Decision>, AppError> {
    sqlx::query(concat!(
        decisions!(),
        "WHERE record_type = ? AND record_id = ? AND field_key = ? AND status IN (?, ?) \
         ORDER BY created_at DESC LIMIT 1 FOR UPDATE"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(field_key)
    .bind(OPEN_DECISIONS[0])
    .bind(OPEN_DECISIONS[1])
    .fetch_optional(&mut **tx)
    .await?
    .as_ref()
    .map(decision)
    .transpose()
}

pub(crate) async fn resolve_decision(
    tx: &mut Tx,
    id: Uuid,
    from: &str,
    status: &str,
    resolved_by: Option<&str>,
    at: DateTime<Utc>,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE ai_field_decisions SET status = ?, resolved_by = ?, resolved_at = ? WHERE id = ? AND status = ?",
    )
    .bind(status)
    .bind(resolved_by)
    .bind(at.naive_utc())
    .bind(id.to_string())
    .bind(from)
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn find_decision(pool: &Db, id: Uuid) -> Result<Option<Decision>, AppError> {
    sqlx::query(concat!(decisions!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(decision)
        .transpose()
}

pub(crate) async fn record_decisions(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
) -> Result<Vec<Decision>, AppError> {
    sqlx::query(concat!(
        decisions!(),
        "WHERE record_type = ? AND record_id = ? ORDER BY created_at DESC LIMIT 200"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(decision)
    .collect()
}

pub(crate) async fn decisions_with_status(
    pool: &Db,
    status: &str,
    record_type: Option<&str>,
    offset: u64,
    limit: u64,
) -> Result<Vec<Decision>, AppError> {
    let mut query = sqlx::QueryBuilder::new(decisions!());
    query.push("WHERE status = ").push_bind(status);
    if let Some(record_type) = record_type {
        query.push(" AND record_type = ").push_bind(record_type);
    }
    query
        .push(" ORDER BY created_at DESC LIMIT ")
        .push_bind(limit)
        .push(" OFFSET ")
        .push_bind(offset);
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(decision)
        .collect()
}

pub(crate) async fn forget_record(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query("DELETE FROM ai_field_runs WHERE record_type = ? AND record_id = ?")
        .bind(record_type)
        .bind(record_id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

macro_rules! examples {
    () => {
        "SELECT id, record_type, field_key, decision_id, input_text, ai_value, ai_label, correct_value, \
         correct_label, note, status, version, created_by, reviewed_by, reviewed_at, created_at, updated_at, \
         (SELECT d.record_id FROM ai_field_decisions d WHERE d.id = ai_field_examples.decision_id) AS record_id \
         FROM ai_field_examples "
    };
}

fn example(row: &MySqlRow) -> Result<Example, AppError> {
    let id: String = row.try_get("id")?;
    let decision_id: Option<String> = row.try_get("decision_id")?;
    let ai_value: Option<Json<Value>> = row.try_get("ai_value")?;
    let correct_value: Option<Json<Value>> = row.try_get("correct_value")?;
    let reviewed_at: Option<NaiveDateTime> = row.try_get("reviewed_at")?;
    Ok(Example {
        id: parse_uuid(&id, "ai_field_examples.id")?,
        record_type: row.try_get("record_type")?,
        field_key: row.try_get("field_key")?,
        record_id: row.try_get("record_id")?,
        decision_id: decision_id
            .map(|id| parse_uuid(&id, "ai_field_examples.decision_id"))
            .transpose()?,
        input_text: row.try_get("input_text")?,
        ai_value: ai_value.map(|Json(value)| value),
        ai_label: row.try_get("ai_label")?,
        correct_value: correct_value.map(|Json(value)| value),
        correct_label: row.try_get("correct_label")?,
        note: row.try_get("note")?,
        status: row.try_get("status")?,
        version: row.try_get("version")?,
        created_by: row.try_get("created_by")?,
        reviewed_by: row.try_get("reviewed_by")?,
        reviewed_at: reviewed_at.map(utc),
        created_at: utc(row.try_get("created_at")?),
        updated_at: utc(row.try_get("updated_at")?),
    })
}

pub(crate) async fn insert_example(tx: &mut Tx, example: &Example) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_field_examples (id, record_type, field_key, decision_id, input_text, ai_value, ai_label, \
         correct_value, correct_label, note, status, version, created_by) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(example.id.to_string())
    .bind(&example.record_type)
    .bind(&example.field_key)
    .bind(example.decision_id.map(|id| id.to_string()))
    .bind(&example.input_text)
    .bind(json_of(example.ai_value.as_ref()))
    .bind(&example.ai_label)
    .bind(json_of(example.correct_value.as_ref()))
    .bind(&example.correct_label)
    .bind(&example.note)
    .bind(&example.status)
    .bind(example.version)
    .bind(&example.created_by)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn find_example(pool: &Db, id: Uuid) -> Result<Option<Example>, AppError> {
    sqlx::query(concat!(examples!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(example)
        .transpose()
}

pub(crate) async fn save_example(tx: &mut Tx, example: &Example) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE ai_field_examples SET correct_value = ?, correct_label = ?, note = ?, status = ?, \
         reviewed_by = ?, reviewed_at = ?, version = version + 1 WHERE id = ? AND version = ?",
    )
    .bind(json_of(example.correct_value.as_ref()))
    .bind(&example.correct_label)
    .bind(&example.note)
    .bind(&example.status)
    .bind(&example.reviewed_by)
    .bind(example.reviewed_at.map(|at| at.naive_utc()))
    .bind(example.id.to_string())
    .bind(example.version)
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn examples(
    pool: &Db,
    status: &str,
    offset: u64,
    limit: u64,
) -> Result<(Vec<Example>, u64), AppError> {
    let total: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM ai_field_examples WHERE status = ?")
        .bind(status)
        .fetch_one(pool)
        .await?;
    let items = sqlx::query(concat!(
        examples!(),
        "WHERE status = ? ORDER BY updated_at DESC LIMIT ? OFFSET ?"
    ))
    .bind(status)
    .bind(limit)
    .bind(offset)
    .fetch_all(pool)
    .await?
    .iter()
    .map(example)
    .collect::<Result<Vec<_>, _>>()?;
    Ok((items, u64::try_from(total).unwrap_or_default()))
}

pub(crate) async fn approved_examples(
    pool: &Db,
    record_type: &str,
    field_key: &str,
    limit: u64,
) -> Result<Vec<Example>, AppError> {
    sqlx::query(concat!(
        examples!(),
        "WHERE record_type = ? AND field_key = ? AND status = ? ORDER BY updated_at DESC LIMIT ?"
    ))
    .bind(record_type)
    .bind(field_key)
    .bind(EXAMPLE_APPROVED)
    .bind(limit)
    .fetch_all(pool)
    .await?
    .iter()
    .map(example)
    .collect()
}

use std::collections::BTreeMap;

use chrono::{DateTime, NaiveDateTime, Utc};
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use uuid::Uuid;

use crate::knowledge::model::{Change, Rule, Snapshot, Use};
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_knowledge::KnowledgeUse;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

const RULE_COLUMNS: &str = "id, body, scope_kind, scope_id, package_key, source_record_type, source_record_id, created_by, \
     updated_by, used_count, last_used_at, created_at, updated_at, removed_at IS NOT NULL AS removed";
const CHANGE_COLUMNS: &str =
    "id, rule_id, action, before_value, after_value, changed_by, created_at";

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn rule(row: &MySqlRow) -> Result<Rule, AppError> {
    let id: String = row.try_get("id")?;
    Ok(Rule {
        id: parse_uuid(&id, "ai_knowledge_rules.id")?,
        text: row.try_get("body")?,
        scope_kind: row.try_get("scope_kind")?,
        scope_id: row.try_get("scope_id")?,
        package_key: row.try_get("package_key")?,
        source_record_type: row.try_get("source_record_type")?,
        source_record_id: row.try_get("source_record_id")?,
        created_by: row.try_get("created_by")?,
        updated_by: row.try_get("updated_by")?,
        used_count: row.try_get("used_count")?,
        last_used_at: row
            .try_get::<Option<NaiveDateTime>, _>("last_used_at")?
            .map(utc),
        created_at: utc(row.try_get("created_at")?),
        updated_at: utc(row.try_get("updated_at")?),
        removed: row.try_get::<i64, _>("removed")? != 0,
    })
}

fn change(row: &MySqlRow) -> Result<Change, AppError> {
    let id: String = row.try_get("id")?;
    let rule_id: String = row.try_get("rule_id")?;
    Ok(Change {
        id: parse_uuid(&id, "ai_knowledge_changes.id")?,
        rule_id: parse_uuid(&rule_id, "ai_knowledge_changes.rule_id")?,
        action: row.try_get("action")?,
        before: row
            .try_get::<Option<Json<Snapshot>>, _>("before_value")?
            .map(|value| value.0),
        after: row
            .try_get::<Option<Json<Snapshot>>, _>("after_value")?
            .map(|value| value.0),
        changed_by: row.try_get("changed_by")?,
        created_at: utc(row.try_get("created_at")?),
    })
}

pub(crate) async fn active(pool: &Db) -> Result<Vec<Rule>, AppError> {
    let mut query = sqlx::QueryBuilder::new("SELECT ");
    query
        .push(RULE_COLUMNS)
        .push(" FROM ai_knowledge_rules WHERE removed_at IS NULL ORDER BY created_at, id");
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(rule)
        .collect()
}

pub(crate) async fn packaged(pool: &Db) -> Result<Vec<Rule>, AppError> {
    let mut query = sqlx::QueryBuilder::new("SELECT ");
    query
        .push(RULE_COLUMNS)
        .push(" FROM ai_knowledge_rules WHERE package_key IS NOT NULL");
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(rule)
        .collect()
}

pub(crate) async fn find(pool: &Db, id: Uuid) -> Result<Option<Rule>, AppError> {
    let mut query = sqlx::QueryBuilder::new("SELECT ");
    query
        .push(RULE_COLUMNS)
        .push(" FROM ai_knowledge_rules WHERE id = ")
        .push_bind(id.to_string());
    query
        .build()
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(rule)
        .transpose()
}

pub(crate) async fn insert(tx: &mut Tx, rule: &Rule) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_knowledge_rules (id, body, scope_kind, scope_id, package_key, source_record_type, source_record_id, \
         created_by, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(rule.id.to_string())
    .bind(&rule.text)
    .bind(&rule.scope_kind)
    .bind(&rule.scope_id)
    .bind(&rule.package_key)
    .bind(&rule.source_record_type)
    .bind(&rule.source_record_id)
    .bind(&rule.created_by)
    .bind(&rule.updated_by)
    .bind(rule.created_at.naive_utc())
    .bind(rule.updated_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn write(
    tx: &mut Tx,
    id: Uuid,
    value: &Snapshot,
    by: Option<&str>,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE ai_knowledge_rules SET body = ?, scope_kind = ?, scope_id = ?, updated_by = ?, updated_at = ?, removed_at = NULL WHERE id = ?",
    )
    .bind(&value.text)
    .bind(&value.scope_kind)
    .bind(&value.scope_id)
    .bind(by)
    .bind(at.naive_utc())
    .bind(id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn remove(
    tx: &mut Tx,
    id: Uuid,
    by: Option<&str>,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE ai_knowledge_rules SET removed_at = ?, updated_by = ?, updated_at = ? WHERE id = ?",
    )
    .bind(at.naive_utc())
    .bind(by)
    .bind(at.naive_utc())
    .bind(id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn insert_change(tx: &mut Tx, change: &Change) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_knowledge_changes (id, rule_id, action, before_value, after_value, changed_by, created_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(change.id.to_string())
    .bind(change.rule_id.to_string())
    .bind(&change.action)
    .bind(change.before.as_ref().map(Json))
    .bind(change.after.as_ref().map(Json))
    .bind(&change.changed_by)
    .bind(change.created_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn changes(
    pool: &Db,
    rule_id: Option<Uuid>,
    limit: u32,
) -> Result<Vec<Change>, AppError> {
    let mut query = sqlx::QueryBuilder::new("SELECT ");
    query
        .push(CHANGE_COLUMNS)
        .push(" FROM ai_knowledge_changes");
    if let Some(rule_id) = rule_id {
        query
            .push(" WHERE rule_id = ")
            .push_bind(rule_id.to_string());
    }
    query
        .push(" ORDER BY created_at DESC, id DESC LIMIT ")
        .push_bind(limit);
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(change)
        .collect()
}

pub(crate) async fn find_change(pool: &Db, id: Uuid) -> Result<Option<Change>, AppError> {
    let mut query = sqlx::QueryBuilder::new("SELECT ");
    query
        .push(CHANGE_COLUMNS)
        .push(" FROM ai_knowledge_changes WHERE id = ")
        .push_bind(id.to_string());
    query
        .build()
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(change)
        .transpose()
}

pub(crate) async fn latest_change(pool: &Db, rule_id: Uuid) -> Result<Option<String>, AppError> {
    Ok(sqlx::query_scalar(
        "SELECT id FROM ai_knowledge_changes WHERE rule_id = ? ORDER BY created_at DESC, id DESC LIMIT 1",
    )
    .bind(rule_id.to_string())
    .fetch_optional(pool)
    .await?)
}

pub(crate) async fn mark_used(pool: &Db, ids: &[Uuid]) -> Result<(), AppError> {
    if ids.is_empty() {
        return Ok(());
    }
    let mut query = sqlx::QueryBuilder::new(
        "UPDATE ai_knowledge_rules SET used_count = used_count + 1, last_used_at = UTC_TIMESTAMP(6), updated_at = updated_at WHERE id IN (",
    );
    let mut list = query.separated(", ");
    for id in ids {
        list.push_bind(id.to_string());
    }
    query.push(")");
    query.build().execute(pool).await?;
    Ok(())
}

pub(crate) async fn record_uses(
    pool: &Db,
    record_type: &str,
    record_id: &str,
    task: &str,
    uses: &[KnowledgeUse],
) -> Result<(), AppError> {
    if uses.is_empty() {
        return Ok(());
    }
    let mut query = sqlx::QueryBuilder::new(
        "INSERT INTO ai_knowledge_uses (record_type, record_id, kind, item_id, title, task) ",
    );
    query.push_values(uses, |mut row, item| {
        row.push_bind(record_type)
            .push_bind(record_id)
            .push_bind(item.kind)
            .push_bind(&item.id)
            .push_bind(aphel_sdk::ai::truncate(&item.title, 290))
            .push_bind(task);
    });
    query.push(
        " ON DUPLICATE KEY UPDATE times = times + 1, title = VALUES(title), task = VALUES(task), last_used_at = UTC_TIMESTAMP(6)",
    );
    query.build().execute(pool).await?;
    Ok(())
}

pub(crate) async fn uses(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
) -> Result<Vec<Use>, AppError> {
    sqlx::query(
        "SELECT kind, item_id, title, task, times, last_used_at FROM ai_knowledge_uses WHERE record_type = ? AND record_id = ? \
         ORDER BY kind, last_used_at DESC LIMIT 200",
    )
    .bind(record_type)
    .bind(record_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(|row| {
        Ok(Use {
            kind: row.try_get("kind")?,
            item_id: row.try_get("item_id")?,
            title: row.try_get("title")?,
            task: row.try_get("task")?,
            times: row.try_get("times")?,
            last_used_at: utc(row.try_get("last_used_at")?),
        })
    })
    .collect()
}

pub(crate) async fn forget_record(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query("DELETE FROM ai_knowledge_uses WHERE record_type = ? AND record_id = ?")
        .bind(record_type)
        .bind(record_id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn administrators(tx: &mut Tx) -> Result<Vec<String>, AppError> {
    Ok(sqlx::query_scalar(
        "SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id \
         WHERE u.status = 'active' AND r.is_system = TRUE AND r.`key` = 'admin'",
    )
    .fetch_all(&mut **tx)
    .await?)
}

pub(crate) async fn user_names(
    pool: &Db,
    ids: &[String],
) -> Result<BTreeMap<String, String>, AppError> {
    if ids.is_empty() {
        return Ok(BTreeMap::new());
    }
    let mut query = sqlx::QueryBuilder::new("SELECT id, display_name FROM users WHERE id IN (");
    let mut list = query.separated(", ");
    for id in ids {
        list.push_bind(id);
    }
    query.push(")");
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(|row| Ok((row.try_get("id")?, row.try_get("display_name")?)))
        .collect()
}

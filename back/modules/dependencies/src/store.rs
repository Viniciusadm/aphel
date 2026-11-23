use chrono::{DateTime, NaiveDateTime, Utc};
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

#[derive(Debug, Clone)]
pub(crate) struct Dependency {
    pub(crate) id: Uuid,
    pub(crate) record: RecordRef,
    pub(crate) depends_on: RecordRef,
    pub(crate) created_by: Option<String>,
    pub(crate) created_at: DateTime<Utc>,
}

macro_rules! columns {
    () => {
        "SELECT id, record_type, record_id, depends_on_type, depends_on_id, created_by, created_at FROM record_dependencies "
    };
}

fn reference(row: &MySqlRow, type_column: &str, id_column: &str) -> Result<RecordRef, AppError> {
    let record_type: String = row.try_get(type_column)?;
    let id: String = row.try_get(id_column)?;
    Ok(RecordRef::new(
        RecordType::parse(record_type)?,
        parse_uuid(&id, id_column)?,
    ))
}

fn dependency(row: &MySqlRow) -> Result<Dependency, AppError> {
    let id: String = row.try_get("id")?;
    let created_at: NaiveDateTime = row.try_get("created_at")?;
    Ok(Dependency {
        id: parse_uuid(&id, "record_dependencies.id")?,
        record: reference(row, "record_type", "record_id")?,
        depends_on: reference(row, "depends_on_type", "depends_on_id")?,
        created_by: row.try_get("created_by")?,
        created_at: created_at.and_utc(),
    })
}

pub(crate) async fn insert(tx: &mut Tx, dependency: &Dependency) -> Result<bool, AppError> {
    let result = sqlx::query(
        "INSERT IGNORE INTO record_dependencies \
         (id, record_type, record_id, depends_on_type, depends_on_id, created_by, created_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(dependency.id.to_string())
    .bind(dependency.record.record_type.as_str())
    .bind(dependency.record.record_id.to_string())
    .bind(dependency.depends_on.record_type.as_str())
    .bind(dependency.depends_on.record_id.to_string())
    .bind(dependency.created_by.as_deref())
    .bind(dependency.created_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(result.rows_affected() > 0)
}

pub(crate) async fn find(pool: &Db, id: Uuid) -> Result<Option<Dependency>, AppError> {
    sqlx::query(concat!(columns!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(dependency)
        .transpose()
}

pub(crate) async fn delete(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    let result = sqlx::query("DELETE FROM record_dependencies WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(result.rows_affected() > 0)
}

pub(crate) async fn depends_on(pool: &Db, record: &RecordRef) -> Result<Vec<Dependency>, AppError> {
    sqlx::query(concat!(
        columns!(),
        "WHERE record_type = ? AND record_id = ? ORDER BY created_at, id"
    ))
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(dependency)
    .collect()
}

pub(crate) async fn dependents(pool: &Db, record: &RecordRef) -> Result<Vec<Dependency>, AppError> {
    sqlx::query(concat!(
        columns!(),
        "WHERE depends_on_type = ? AND depends_on_id = ? ORDER BY created_at, id"
    ))
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(dependency)
    .collect()
}

pub(crate) async fn count_for(tx: &mut Tx, record: &RecordRef) -> Result<i64, AppError> {
    Ok(sqlx::query_scalar(
        "SELECT COUNT(*) FROM record_dependencies WHERE record_type = ? AND record_id = ?",
    )
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .fetch_one(&mut **tx)
    .await?)
}

pub(crate) async fn targets_of(
    tx: &mut Tx,
    records: &[RecordRef],
) -> Result<Vec<RecordRef>, AppError> {
    if records.is_empty() {
        return Ok(Vec::new());
    }
    let mut query = sqlx::QueryBuilder::<sqlx::MySql>::new(
        "SELECT depends_on_type, depends_on_id FROM record_dependencies WHERE (record_type, record_id) IN (",
    );
    let mut separated = query.separated(", ");
    for record in records {
        separated.push("(");
        separated.push_bind_unseparated(record.record_type.as_str().to_owned());
        separated.push_unseparated(", ");
        separated.push_bind_unseparated(record.record_id.to_string());
        separated.push_unseparated(")");
    }
    query.push(")");
    query
        .build()
        .fetch_all(&mut **tx)
        .await?
        .iter()
        .map(|row| reference(row, "depends_on_type", "depends_on_id"))
        .collect()
}

pub(crate) async fn purge_record(tx: &mut Tx, record: &RecordRef) -> Result<(), AppError> {
    sqlx::query(
        "DELETE FROM record_dependencies \
         WHERE (record_type = ? AND record_id = ?) OR (depends_on_type = ? AND depends_on_id = ?)",
    )
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .bind(record.record_type.as_str())
    .bind(record.record_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

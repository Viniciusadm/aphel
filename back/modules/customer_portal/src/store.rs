use chrono::{DateTime, NaiveDateTime, Utc};
use sqlx::mysql::MySqlRow;
use sqlx::{MySqlPool, Row};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct AccessRow {
    pub(crate) id: Uuid,
    pub(crate) person_id: Uuid,
    pub(crate) company_id: Uuid,
    pub(crate) role: String,
    pub(crate) invited_at: Option<DateTime<Utc>>,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

const COLUMNS: &str = "id, person_id, company_id, role, invited_at, created_at, updated_at";

fn uuid(row: &MySqlRow, column: &str) -> Result<Uuid, AppError> {
    let raw: String = row.try_get(column)?;
    Uuid::parse_str(&raw).map_err(|error| AppError::Internal(error.to_string()))
}

fn access(row: &MySqlRow) -> Result<AccessRow, AppError> {
    Ok(AccessRow {
        id: uuid(row, "id")?,
        person_id: uuid(row, "person_id")?,
        company_id: uuid(row, "company_id")?,
        role: row.try_get("role")?,
        invited_at: row
            .try_get::<Option<NaiveDateTime>, _>("invited_at")?
            .map(|value| value.and_utc()),
        created_at: row.try_get::<NaiveDateTime, _>("created_at")?.and_utc(),
        updated_at: row.try_get::<NaiveDateTime, _>("updated_at")?.and_utc(),
    })
}

pub(crate) async fn find(pool: &MySqlPool, id: Uuid) -> Result<Option<AccessRow>, AppError> {
    let sql = format!("SELECT {COLUMNS} FROM customer_portal_access WHERE id = ?");
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(access)
        .transpose()
}

pub(crate) async fn find_pair(
    pool: &MySqlPool,
    person_id: Uuid,
    company_id: Uuid,
) -> Result<Option<AccessRow>, AppError> {
    let sql = format!(
        "SELECT {COLUMNS} FROM customer_portal_access WHERE person_id = ? AND company_id = ?"
    );
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(person_id.to_string())
        .bind(company_id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(access)
        .transpose()
}

pub(crate) async fn of_company(
    pool: &MySqlPool,
    company_id: Uuid,
) -> Result<Vec<AccessRow>, AppError> {
    let sql = format!(
        "SELECT {COLUMNS} FROM customer_portal_access WHERE company_id = ? ORDER BY created_at LIMIT 200"
    );
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(company_id.to_string())
        .fetch_all(pool)
        .await?
        .iter()
        .map(access)
        .collect()
}

pub(crate) async fn of_person(
    pool: &MySqlPool,
    person_id: Uuid,
) -> Result<Vec<AccessRow>, AppError> {
    let sql = format!(
        "SELECT {COLUMNS} FROM customer_portal_access WHERE person_id = ? ORDER BY created_at LIMIT 200"
    );
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(person_id.to_string())
        .fetch_all(pool)
        .await?
        .iter()
        .map(access)
        .collect()
}

pub(crate) async fn persons_of_companies(
    pool: &MySqlPool,
    company_ids: &[String],
) -> Result<Vec<String>, AppError> {
    if company_ids.is_empty() {
        return Ok(Vec::new());
    }
    let marks = vec!["?"; company_ids.len()].join(", ");
    let sql = format!(
        "SELECT DISTINCT person_id FROM customer_portal_access WHERE company_id IN ({marks}) LIMIT 500"
    );
    let mut query = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(sql));
    for company_id in company_ids {
        query = query.bind(company_id);
    }
    Ok(query.fetch_all(pool).await?)
}

pub(crate) async fn insert(
    tx: &mut Tx,
    row: &AccessRow,
    created_by: Option<Uuid>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO customer_portal_access (id, person_id, company_id, role, invited_at, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(row.id.to_string())
    .bind(row.person_id.to_string())
    .bind(row.company_id.to_string())
    .bind(&row.role)
    .bind(row.invited_at.map(|value| value.naive_utc()))
    .bind(created_by.map(|id| id.to_string()))
    .bind(row.created_at.naive_utc())
    .bind(row.updated_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn set_role(
    tx: &mut Tx,
    id: Uuid,
    role: &str,
    now: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query("UPDATE customer_portal_access SET role = ?, updated_at = ? WHERE id = ?")
        .bind(role)
        .bind(now.naive_utc())
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn mark_invited(
    pool: &MySqlPool,
    id: Uuid,
    now: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query("UPDATE customer_portal_access SET invited_at = ? WHERE id = ?")
        .bind(now.naive_utc())
        .bind(id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn delete(tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
    sqlx::query("DELETE FROM customer_portal_access WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn delete_person(tx: &mut Tx, person_id: &str) -> Result<(), AppError> {
    sqlx::query("DELETE FROM customer_portal_access WHERE person_id = ?")
        .bind(person_id)
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn delete_company(tx: &mut Tx, company_id: &str) -> Result<(), AppError> {
    sqlx::query("DELETE FROM customer_portal_access WHERE company_id = ?")
        .bind(company_id)
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn purge(tx: &mut Tx) -> Result<(), AppError> {
    sqlx::query("DELETE FROM customer_portal_access")
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn count(pool: &MySqlPool) -> Result<i64, AppError> {
    Ok(
        sqlx::query_scalar("SELECT COUNT(*) FROM customer_portal_access")
            .fetch_one(pool)
            .await?,
    )
}

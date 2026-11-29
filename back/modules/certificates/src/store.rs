use chrono::{DateTime, NaiveDate, NaiveDateTime, Utc};
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use sqlx::{MySqlPool, Row};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct CertificateRow {
    pub(crate) id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) kind: String,
    pub(crate) holder_name: String,
    pub(crate) holder_document: Option<String>,
    pub(crate) responsible_name: Option<String>,
    pub(crate) responsible_document: Option<String>,
    pub(crate) responsible_birth: Option<NaiveDate>,
    pub(crate) issuer: String,
    pub(crate) serial: String,
    pub(crate) fingerprint: String,
    pub(crate) not_before: DateTime<Utc>,
    pub(crate) not_after: DateTime<Utc>,
    pub(crate) chain: Vec<String>,
    pub(crate) notified_days: Option<i32>,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

const COLUMNS: &str = "id, record_type, record_id, kind, holder_name, holder_document, responsible_name, responsible_document, responsible_birth, issuer, serial, fingerprint, not_before, not_after, chain, notified_days, created_at, updated_at";

fn uuid(row: &MySqlRow, column: &str) -> Result<Uuid, AppError> {
    let raw: String = row.try_get(column)?;
    Uuid::parse_str(&raw).map_err(|error| AppError::Internal(error.to_string()))
}

fn utc(row: &MySqlRow, column: &str) -> Result<DateTime<Utc>, AppError> {
    Ok(row.try_get::<NaiveDateTime, _>(column)?.and_utc())
}

fn certificate(row: &MySqlRow) -> Result<CertificateRow, AppError> {
    let Json(chain): Json<Vec<String>> = row.try_get("chain")?;
    Ok(CertificateRow {
        id: uuid(row, "id")?,
        record_type: row.try_get("record_type")?,
        record_id: uuid(row, "record_id")?,
        kind: row.try_get("kind")?,
        holder_name: row.try_get("holder_name")?,
        holder_document: row.try_get("holder_document")?,
        responsible_name: row.try_get("responsible_name")?,
        responsible_document: row.try_get("responsible_document")?,
        responsible_birth: row.try_get("responsible_birth")?,
        issuer: row.try_get("issuer")?,
        serial: row.try_get("serial")?,
        fingerprint: row.try_get("fingerprint")?,
        not_before: utc(row, "not_before")?,
        not_after: utc(row, "not_after")?,
        chain,
        notified_days: row.try_get("notified_days")?,
        created_at: utc(row, "created_at")?,
        updated_at: utc(row, "updated_at")?,
    })
}

pub(crate) async fn of_record(
    pool: &MySqlPool,
    record_type: &str,
    record_id: Uuid,
) -> Result<Option<CertificateRow>, AppError> {
    let sql = format!("SELECT {COLUMNS} FROM certificates WHERE record_type = ? AND record_id = ?");
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(record_type)
        .bind(record_id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(certificate)
        .transpose()
}

pub(crate) async fn list(pool: &MySqlPool, limit: u32) -> Result<Vec<CertificateRow>, AppError> {
    let sql = format!("SELECT {COLUMNS} FROM certificates ORDER BY not_after, holder_name LIMIT ?");
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(limit)
        .fetch_all(pool)
        .await?
        .iter()
        .map(certificate)
        .collect()
}

pub(crate) async fn expiring(
    pool: &MySqlPool,
    until: DateTime<Utc>,
) -> Result<Vec<CertificateRow>, AppError> {
    let sql = format!(
        "SELECT {COLUMNS} FROM certificates WHERE not_after <= ? ORDER BY not_after LIMIT 500"
    );
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(until.naive_utc())
        .fetch_all(pool)
        .await?
        .iter()
        .map(certificate)
        .collect()
}

pub(crate) async fn upsert(
    tx: &mut Tx,
    row: &CertificateRow,
    created_by: Option<Uuid>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO certificates (id, record_type, record_id, kind, holder_name, holder_document, responsible_name, responsible_document, responsible_birth, issuer, serial, fingerprint, not_before, not_after, chain, notified_days, created_by, created_at, updated_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE kind = VALUES(kind), holder_name = VALUES(holder_name), holder_document = VALUES(holder_document), \
         responsible_name = VALUES(responsible_name), responsible_document = VALUES(responsible_document), responsible_birth = VALUES(responsible_birth), \
         issuer = VALUES(issuer), serial = VALUES(serial), fingerprint = VALUES(fingerprint), not_before = VALUES(not_before), not_after = VALUES(not_after), \
         chain = VALUES(chain), notified_days = NULL, updated_at = VALUES(updated_at)",
    )
    .bind(row.id.to_string())
    .bind(&row.record_type)
    .bind(row.record_id.to_string())
    .bind(&row.kind)
    .bind(&row.holder_name)
    .bind(&row.holder_document)
    .bind(&row.responsible_name)
    .bind(&row.responsible_document)
    .bind(row.responsible_birth)
    .bind(&row.issuer)
    .bind(&row.serial)
    .bind(&row.fingerprint)
    .bind(row.not_before.naive_utc())
    .bind(row.not_after.naive_utc())
    .bind(Json(&row.chain))
    .bind(created_by.map(|id| id.to_string()))
    .bind(row.created_at.naive_utc())
    .bind(row.updated_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn delete(tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
    sqlx::query("DELETE FROM certificates WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn delete_record(
    tx: &mut Tx,
    record_type: &str,
    record_id: &str,
) -> Result<Option<String>, AppError> {
    let id: Option<String> =
        sqlx::query_scalar("SELECT id FROM certificates WHERE record_type = ? AND record_id = ?")
            .bind(record_type)
            .bind(record_id)
            .fetch_optional(&mut **tx)
            .await?;
    if id.is_some() {
        sqlx::query("DELETE FROM certificates WHERE record_type = ? AND record_id = ?")
            .bind(record_type)
            .bind(record_id)
            .execute(&mut **tx)
            .await?;
    }
    Ok(id)
}

pub(crate) async fn mark_notified(pool: &MySqlPool, id: Uuid, days: i32) -> Result<(), AppError> {
    sqlx::query("UPDATE certificates SET notified_days = ? WHERE id = ?")
        .bind(days)
        .bind(id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn record_ids(
    pool: &MySqlPool,
    record_type: &str,
) -> Result<Vec<String>, AppError> {
    Ok(
        sqlx::query_scalar("SELECT record_id FROM certificates WHERE record_type = ?")
            .bind(record_type)
            .fetch_all(pool)
            .await?,
    )
}

pub(crate) async fn all_ids(pool: &MySqlPool) -> Result<Vec<String>, AppError> {
    Ok(sqlx::query_scalar("SELECT id FROM certificates")
        .fetch_all(pool)
        .await?)
}

pub(crate) async fn purge(tx: &mut Tx) -> Result<(), AppError> {
    sqlx::query("DELETE FROM certificates")
        .execute(&mut **tx)
        .await?;
    Ok(())
}

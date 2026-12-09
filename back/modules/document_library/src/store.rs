use chrono::{DateTime, NaiveDate, NaiveDateTime, Utc};
use serde_json::Value;
use sqlx::Row;
use sqlx::mysql::MySqlRow;
use sqlx::types::Json;
use uuid::Uuid;

use crate::model::{
    Document, DocumentType, Download, DownloadFilter, Extraction, INBOX_OPEN, InboxItem, OwnerRule,
    Rule, STATUS_EXPIRED, STATUS_REPLACED, STATUS_VALID,
};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;

fn utc(value: NaiveDateTime) -> DateTime<Utc> {
    value.and_utc()
}

fn optional_uuid(value: Option<String>, column: &str) -> Result<Option<Uuid>, AppError> {
    value.map(|value| parse_uuid(&value, column)).transpose()
}

macro_rules! types {
    () => {
        "SELECT id, `key`, name, group_name, record_types, name_pattern, validity, validity_days, versioning, \
         owner_by_root, rules, extraction, position, is_active, is_expected, warn_days, portal_roles, \
         request_assignee_field, request_service, tracking_field FROM document_types "
    };
}

fn document_type(row: &MySqlRow) -> Result<DocumentType, AppError> {
    let id: String = row.try_get("id")?;
    let record_types: Json<Vec<String>> = row.try_get("record_types")?;
    let rules: Json<Vec<Rule>> = row.try_get("rules")?;
    let extraction: Json<Extraction> = row.try_get("extraction")?;
    let validity_days: Option<u32> = row.try_get("validity_days")?;
    Ok(DocumentType {
        id: parse_uuid(&id, "document_types.id")?,
        key: row.try_get("key")?,
        name: row.try_get("name")?,
        group_name: row.try_get("group_name")?,
        record_types: record_types.0,
        name_pattern: row.try_get("name_pattern")?,
        validity: row.try_get("validity")?,
        validity_days,
        versioning: row.try_get("versioning")?,
        owner_by_root: row.try_get("owner_by_root")?,
        rules: rules.0,
        extraction: extraction.0,
        position: row.try_get("position")?,
        is_active: row.try_get("is_active")?,
        is_expected: row.try_get("is_expected")?,
        warn_days: row.try_get("warn_days")?,
        portal_roles: row.try_get::<Json<Vec<String>>, _>("portal_roles")?.0,
        request_assignee_field: row.try_get("request_assignee_field")?,
        request_service: row.try_get("request_service")?,
        tracking_field: row.try_get("tracking_field")?,
    })
}

pub(crate) async fn types(pool: &Db) -> Result<Vec<DocumentType>, AppError> {
    sqlx::query(concat!(types!(), "ORDER BY position, name"))
        .fetch_all(pool)
        .await?
        .iter()
        .map(document_type)
        .collect()
}

pub(crate) async fn find_type(pool: &Db, id: Uuid) -> Result<Option<DocumentType>, AppError> {
    sqlx::query(concat!(types!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(document_type)
        .transpose()
}

pub(crate) async fn type_key_taken(
    pool: &Db,
    key: &str,
    except: Option<Uuid>,
) -> Result<bool, AppError> {
    let found: Option<String> = sqlx::query_scalar("SELECT id FROM document_types WHERE `key` = ?")
        .bind(key)
        .fetch_optional(pool)
        .await?;
    Ok(found.is_some_and(|id| except.is_none_or(|except| except.to_string() != id)))
}

pub(crate) async fn save_type(tx: &mut Tx, kind: &DocumentType) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO document_types (id, `key`, name, group_name, record_types, name_pattern, validity, validity_days, \
         versioning, owner_by_root, rules, extraction, position, is_active, is_expected, warn_days, portal_roles, \
         request_assignee_field, request_service, tracking_field) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE `key` = VALUES(`key`), name = VALUES(name), group_name = VALUES(group_name), \
         record_types = VALUES(record_types), name_pattern = VALUES(name_pattern), validity = VALUES(validity), \
         validity_days = VALUES(validity_days), versioning = VALUES(versioning), owner_by_root = VALUES(owner_by_root), \
         rules = VALUES(rules), extraction = VALUES(extraction), position = VALUES(position), \
         is_active = VALUES(is_active), is_expected = VALUES(is_expected), warn_days = VALUES(warn_days), \
         portal_roles = VALUES(portal_roles), request_assignee_field = VALUES(request_assignee_field), \
         request_service = VALUES(request_service), tracking_field = VALUES(tracking_field), updated_at = CURRENT_TIMESTAMP(6)",
    )
    .bind(kind.id.to_string())
    .bind(&kind.key)
    .bind(&kind.name)
    .bind(&kind.group_name)
    .bind(Json(&kind.record_types))
    .bind(&kind.name_pattern)
    .bind(&kind.validity)
    .bind(kind.validity_days)
    .bind(&kind.versioning)
    .bind(kind.owner_by_root)
    .bind(Json(&kind.rules))
    .bind(Json(&kind.extraction))
    .bind(kind.position)
    .bind(kind.is_active)
    .bind(kind.is_expected)
    .bind(kind.warn_days)
    .bind(Json(&kind.portal_roles))
    .bind(&kind.request_assignee_field)
    .bind(&kind.request_service)
    .bind(&kind.tracking_field)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn type_in_use(pool: &Db, id: Uuid) -> Result<bool, AppError> {
    let used: Option<i64> =
        sqlx::query_scalar("SELECT 1 FROM library_documents WHERE document_type_id = ? LIMIT 1")
            .bind(id.to_string())
            .fetch_optional(pool)
            .await?;
    Ok(used.is_some())
}

pub(crate) async fn delete_type(tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
    sqlx::query("DELETE FROM document_types WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

macro_rules! documents {
    () => {
        "SELECT id, name, document_type_id, record_type, record_id, period, identifier, issued_on, expires_on, status, \
         file_id, checksum, size, source, source_detail, replaced_by, notes, created_by, created_at FROM library_documents "
    };
}

fn document(row: &MySqlRow) -> Result<Document, AppError> {
    let id: String = row.try_get("id")?;
    let type_id: String = row.try_get("document_type_id")?;
    let record_id: String = row.try_get("record_id")?;
    let file_id: String = row.try_get("file_id")?;
    Ok(Document {
        id: parse_uuid(&id, "library_documents.id")?,
        name: row.try_get("name")?,
        document_type_id: parse_uuid(&type_id, "library_documents.document_type_id")?,
        record_type: row.try_get("record_type")?,
        record_id: parse_uuid(&record_id, "library_documents.record_id")?,
        period: row.try_get("period")?,
        identifier: row.try_get("identifier")?,
        issued_on: row.try_get("issued_on")?,
        expires_on: row.try_get("expires_on")?,
        status: row.try_get("status")?,
        file_id: parse_uuid(&file_id, "library_documents.file_id")?,
        checksum: row.try_get("checksum")?,
        size: row.try_get("size")?,
        source: row.try_get("source")?,
        source_detail: row.try_get("source_detail")?,
        replaced_by: optional_uuid(row.try_get("replaced_by")?, "library_documents.replaced_by")?,
        notes: row.try_get("notes")?,
        created_by: row.try_get("created_by")?,
        created_at: utc(row.try_get("created_at")?),
    })
}

pub(crate) async fn find_document(pool: &Db, id: Uuid) -> Result<Option<Document>, AppError> {
    sqlx::query(concat!(documents!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(document)
        .transpose()
}

pub(crate) async fn owner_documents(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
) -> Result<Vec<Document>, AppError> {
    sqlx::query(concat!(
        documents!(),
        "WHERE record_type = ? AND record_id = ? ORDER BY created_at DESC, id DESC LIMIT 2000"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .fetch_all(pool)
    .await?
    .iter()
    .map(document)
    .collect()
}

pub(crate) async fn current_documents(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
    type_id: Uuid,
) -> Result<Vec<Document>, AppError> {
    sqlx::query(concat!(
        documents!(),
        "WHERE record_type = ? AND record_id = ? AND document_type_id = ? AND status <> ? \
         ORDER BY created_at DESC FOR UPDATE"
    ))
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(type_id.to_string())
    .bind(STATUS_REPLACED)
    .fetch_all(&mut **tx)
    .await?
    .iter()
    .map(document)
    .collect()
}

pub(crate) async fn insert_document(tx: &mut Tx, document: &Document) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO library_documents (id, name, document_type_id, record_type, record_id, period, identifier, \
         issued_on, expires_on, status, file_id, checksum, size, source, source_detail, notes, created_by) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(document.id.to_string())
    .bind(&document.name)
    .bind(document.document_type_id.to_string())
    .bind(&document.record_type)
    .bind(document.record_id.to_string())
    .bind(document.period)
    .bind(&document.identifier)
    .bind(document.issued_on)
    .bind(document.expires_on)
    .bind(&document.status)
    .bind(document.file_id.to_string())
    .bind(&document.checksum)
    .bind(document.size)
    .bind(&document.source)
    .bind(&document.source_detail)
    .bind(&document.notes)
    .bind(&document.created_by)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn mark_replaced(tx: &mut Tx, ids: &[Uuid], by: Uuid) -> Result<(), AppError> {
    for id in ids {
        sqlx::query(
            "UPDATE library_documents SET status = ?, replaced_by = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?",
        )
        .bind(STATUS_REPLACED)
        .bind(by.to_string())
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?;
    }
    Ok(())
}

pub(crate) async fn due_to_expire(pool: &Db, today: NaiveDate) -> Result<Vec<Document>, AppError> {
    sqlx::query(concat!(
        documents!(),
        "WHERE status = ? AND expires_on IS NOT NULL AND expires_on < ? ORDER BY expires_on LIMIT 5000"
    ))
    .bind(STATUS_VALID)
    .bind(today)
    .fetch_all(pool)
    .await?
    .iter()
    .map(document)
    .collect()
}

pub(crate) async fn mark_expired(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    let done = sqlx::query(
        "UPDATE library_documents SET status = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND status = ?",
    )
    .bind(STATUS_EXPIRED)
    .bind(id.to_string())
    .bind(STATUS_VALID)
    .execute(&mut **tx)
    .await?;
    Ok(done.rows_affected() > 0)
}

pub(crate) async fn current_for_records(
    pool: &Db,
    record_type: &str,
    ids: &[Uuid],
) -> Result<Vec<Document>, AppError> {
    if ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut query = sqlx::QueryBuilder::new(documents!());
    query.push("WHERE record_type = ");
    query.push_bind(record_type.to_owned());
    query.push(" AND status IN (");
    query.push_bind(STATUS_VALID);
    query.push(", ");
    query.push_bind(STATUS_EXPIRED);
    query.push(") AND record_id IN (");
    let mut list = query.separated(", ");
    for id in ids {
        list.push_bind(id.to_string());
    }
    query.push(")");
    query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(document)
        .collect()
}

pub(crate) async fn due_to_warn(pool: &Db, today: NaiveDate) -> Result<Vec<Document>, AppError> {
    sqlx::query(concat!(
        documents!(),
        "WHERE status = ? AND warned_at IS NULL AND expires_on >= ? AND expires_on <= \
         DATE_ADD(?, INTERVAL (SELECT warn_days FROM document_types t WHERE t.id = library_documents.document_type_id) DAY) \
         ORDER BY expires_on LIMIT 5000"
    ))
    .bind(STATUS_VALID)
    .bind(today)
    .bind(today)
    .fetch_all(pool)
    .await?
    .iter()
    .map(document)
    .collect()
}

pub(crate) async fn mark_warned(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    let done = sqlx::query(
        "UPDATE library_documents SET warned_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND warned_at IS NULL",
    )
    .bind(id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(done.rows_affected() > 0)
}

pub(crate) async fn gaps(pool: &Db, record_type: &str) -> Result<Vec<(Uuid, Uuid)>, AppError> {
    let rows =
        sqlx::query("SELECT record_id, document_type_id FROM library_gaps WHERE record_type = ?")
            .bind(record_type)
            .fetch_all(pool)
            .await?;
    rows.iter()
        .map(|row| {
            let record: String = row.try_get("record_id")?;
            let kind: String = row.try_get("document_type_id")?;
            Ok((
                parse_uuid(&record, "library_gaps.record_id")?,
                parse_uuid(&kind, "library_gaps.document_type_id")?,
            ))
        })
        .collect()
}

pub(crate) async fn insert_gap(
    tx: &mut Tx,
    record_type: &str,
    record_id: Uuid,
    type_id: Uuid,
) -> Result<bool, AppError> {
    let done = sqlx::query(
        "INSERT IGNORE INTO library_gaps (record_type, record_id, document_type_id) VALUES (?, ?, ?)",
    )
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(type_id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(done.rows_affected() > 0)
}

pub(crate) async fn delete_gap(
    pool: &Db,
    record_type: &str,
    record_id: Uuid,
    type_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query(
        "DELETE FROM library_gaps WHERE record_type = ? AND record_id = ? AND document_type_id = ?",
    )
    .bind(record_type)
    .bind(record_id.to_string())
    .bind(type_id.to_string())
    .execute(pool)
    .await?;
    Ok(())
}

macro_rules! inbox {
    () => {
        "SELECT id, file_id, file_name, checksum, source, source_detail, reason, detail, document_type_id, record_type, \
         record_id, found_identifier, detected, existing_document_id, status, resolved_document_id, created_at \
         FROM document_inbox "
    };
}

fn inbox_item(row: &MySqlRow) -> Result<InboxItem, AppError> {
    let id: String = row.try_get("id")?;
    let file_id: String = row.try_get("file_id")?;
    let detected: Option<Json<Value>> = row.try_get("detected")?;
    Ok(InboxItem {
        id: parse_uuid(&id, "document_inbox.id")?,
        file_id: parse_uuid(&file_id, "document_inbox.file_id")?,
        file_name: row.try_get("file_name")?,
        checksum: row.try_get("checksum")?,
        source: row.try_get("source")?,
        source_detail: row.try_get("source_detail")?,
        reason: row.try_get("reason")?,
        detail: row.try_get("detail")?,
        document_type_id: optional_uuid(
            row.try_get("document_type_id")?,
            "document_inbox.document_type_id",
        )?,
        record_type: row.try_get("record_type")?,
        record_id: optional_uuid(row.try_get("record_id")?, "document_inbox.record_id")?,
        found_identifier: row.try_get("found_identifier")?,
        detected: detected.map(|Json(value)| value).unwrap_or(Value::Null),
        existing_document_id: optional_uuid(
            row.try_get("existing_document_id")?,
            "document_inbox.existing_document_id",
        )?,
        status: row.try_get("status")?,
        resolved_document_id: optional_uuid(
            row.try_get("resolved_document_id")?,
            "document_inbox.resolved_document_id",
        )?,
        created_at: utc(row.try_get("created_at")?),
    })
}

pub(crate) async fn open_inbox(pool: &Db) -> Result<Vec<InboxItem>, AppError> {
    sqlx::query(concat!(
        inbox!(),
        "WHERE status = ? ORDER BY created_at DESC LIMIT 500"
    ))
    .bind(INBOX_OPEN)
    .fetch_all(pool)
    .await?
    .iter()
    .map(inbox_item)
    .collect()
}

pub(crate) async fn count_open_inbox(pool: &Db) -> Result<i64, AppError> {
    Ok(
        sqlx::query_scalar("SELECT COUNT(*) FROM document_inbox WHERE status = ?")
            .bind(INBOX_OPEN)
            .fetch_one(pool)
            .await?,
    )
}

pub(crate) async fn find_inbox(pool: &Db, id: Uuid) -> Result<Option<InboxItem>, AppError> {
    sqlx::query(concat!(inbox!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(inbox_item)
        .transpose()
}

pub(crate) async fn open_inbox_by_checksum(
    pool: &Db,
    checksum: &str,
) -> Result<Option<InboxItem>, AppError> {
    sqlx::query(concat!(
        inbox!(),
        "WHERE checksum = ? AND status = ? LIMIT 1"
    ))
    .bind(checksum)
    .bind(INBOX_OPEN)
    .fetch_optional(pool)
    .await?
    .as_ref()
    .map(inbox_item)
    .transpose()
}

pub(crate) async fn insert_inbox(tx: &mut Tx, item: &InboxItem) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO document_inbox (id, file_id, file_name, checksum, source, source_detail, reason, detail, \
         document_type_id, record_type, record_id, found_identifier, detected, existing_document_id, status) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(item.id.to_string())
    .bind(item.file_id.to_string())
    .bind(&item.file_name)
    .bind(&item.checksum)
    .bind(&item.source)
    .bind(&item.source_detail)
    .bind(&item.reason)
    .bind(&item.detail)
    .bind(item.document_type_id.map(|id| id.to_string()))
    .bind(&item.record_type)
    .bind(item.record_id.map(|id| id.to_string()))
    .bind(&item.found_identifier)
    .bind(Json(&item.detected))
    .bind(item.existing_document_id.map(|id| id.to_string()))
    .bind(&item.status)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn suggest_inbox(pool: &Db, item: &InboxItem) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE document_inbox SET reason = ?, detail = ?, document_type_id = ?, record_type = ?, record_id = ?, \
         found_identifier = ?, detected = ? WHERE id = ? AND status = ?",
    )
    .bind(&item.reason)
    .bind(&item.detail)
    .bind(item.document_type_id.map(|id| id.to_string()))
    .bind(&item.record_type)
    .bind(item.record_id.map(|id| id.to_string()))
    .bind(&item.found_identifier)
    .bind(Json(&item.detected))
    .bind(item.id.to_string())
    .bind(INBOX_OPEN)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn close_inbox(
    tx: &mut Tx,
    id: Uuid,
    status: &str,
    document_id: Option<Uuid>,
    user_id: Option<&str>,
) -> Result<bool, AppError> {
    let done = sqlx::query(
        "UPDATE document_inbox SET status = ?, resolved_document_id = ?, resolved_by = ?, \
         resolved_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND status = ?",
    )
    .bind(status)
    .bind(document_id.map(|id| id.to_string()))
    .bind(user_id)
    .bind(id.to_string())
    .bind(INBOX_OPEN)
    .execute(&mut **tx)
    .await?;
    Ok(done.rows_affected() > 0)
}

pub(crate) async fn owner_rules(pool: &Db) -> Result<Vec<OwnerRule>, AppError> {
    sqlx::query("SELECT id, pattern, record_type, field, position FROM document_owner_rules ORDER BY position")
        .fetch_all(pool)
        .await?
        .iter()
        .map(|row| {
            let id: String = row.try_get("id")?;
            Ok(OwnerRule {
                id: parse_uuid(&id, "document_owner_rules.id")?,
                pattern: row.try_get("pattern")?,
                record_type: row.try_get("record_type")?,
                field: row.try_get("field")?,
                position: row.try_get("position")?,
            })
        })
        .collect()
}

pub(crate) async fn replace_owner_rules(tx: &mut Tx, rules: &[OwnerRule]) -> Result<(), AppError> {
    sqlx::query("DELETE FROM document_owner_rules")
        .execute(&mut **tx)
        .await?;
    for rule in rules {
        sqlx::query("INSERT INTO document_owner_rules (id, pattern, record_type, field, position) VALUES (?, ?, ?, ?, ?)")
            .bind(rule.id.to_string())
            .bind(&rule.pattern)
            .bind(&rule.record_type)
            .bind(&rule.field)
            .bind(rule.position)
            .execute(&mut **tx)
            .await?;
    }
    Ok(())
}

pub(crate) async fn insert_download(tx: &mut Tx, download: &Download) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO library_downloads (id, document_id, record_type, record_id, file_name, user_id, customer_name, ip, downloaded_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(download.id.to_string())
    .bind(download.document_id.to_string())
    .bind(&download.record_type)
    .bind(download.record_id.to_string())
    .bind(&download.file_name)
    .bind(&download.user_id)
    .bind(&download.customer_name)
    .bind(&download.ip)
    .bind(download.downloaded_at.naive_utc())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

fn download_filter(query: &mut sqlx::QueryBuilder<sqlx::MySql>, filter: &DownloadFilter) {
    query.push(" WHERE 1 = 1");
    if let Some(record_id) = filter.record_id {
        query.push(" AND record_id = ");
        query.push_bind(record_id.to_string());
    }
    if let Some(user_id) = &filter.user_id {
        query.push(" AND user_id = ");
        query.push_bind(user_id.clone());
    }
    if filter.customers_only {
        query.push(" AND customer_name IS NOT NULL");
    }
    if let Some(from) = filter.from {
        query.push(" AND downloaded_at >= ");
        query.push_bind(from.naive_utc());
    }
    if let Some(until) = filter.until {
        query.push(" AND downloaded_at < ");
        query.push_bind(until.naive_utc());
    }
}

pub(crate) async fn downloads(
    pool: &Db,
    filter: &DownloadFilter,
    offset: u64,
    limit: u32,
) -> Result<(Vec<Download>, u64), AppError> {
    let mut query = sqlx::QueryBuilder::new(
        "SELECT id, document_id, record_type, record_id, file_name, user_id, customer_name, ip, downloaded_at FROM library_downloads",
    );
    download_filter(&mut query, filter);
    query.push(" ORDER BY downloaded_at DESC, id DESC LIMIT ");
    query.push_bind(limit);
    query.push(" OFFSET ");
    query.push_bind(offset);
    let items = query
        .build()
        .fetch_all(pool)
        .await?
        .iter()
        .map(|row| {
            let id: String = row.try_get("id")?;
            let document_id: String = row.try_get("document_id")?;
            let record_id: String = row.try_get("record_id")?;
            Ok(Download {
                id: parse_uuid(&id, "library_downloads.id")?,
                document_id: parse_uuid(&document_id, "library_downloads.document_id")?,
                record_type: row.try_get("record_type")?,
                record_id: parse_uuid(&record_id, "library_downloads.record_id")?,
                file_name: row.try_get("file_name")?,
                user_id: row.try_get("user_id")?,
                customer_name: row.try_get("customer_name")?,
                ip: row.try_get("ip")?,
                downloaded_at: utc(row.try_get("downloaded_at")?),
            })
        })
        .collect::<Result<Vec<_>, AppError>>()?;
    let mut count = sqlx::QueryBuilder::new("SELECT COUNT(*) FROM library_downloads");
    download_filter(&mut count, filter);
    let total: i64 = count.build_query_scalar().fetch_one(pool).await?;
    Ok((items, u64::try_from(total).unwrap_or(0)))
}

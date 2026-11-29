use chrono::NaiveDate;
use sqlx::Row;
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;

#[derive(Debug, Clone)]
pub(crate) struct EntryRow {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) direction: String,
    pub(crate) company_id: Option<String>,
    pub(crate) person_id: Option<String>,
    pub(crate) amount: f64,
    pub(crate) paid_amount: f64,
    pub(crate) due_on: NaiveDate,
    pub(crate) status: String,
}

fn entry(row: &sqlx::mysql::MySqlRow) -> Result<EntryRow, AppError> {
    let id: String = row.try_get("id")?;
    Ok(EntryRow {
        id: Uuid::parse_str(&id).map_err(|error| AppError::Internal(error.to_string()))?,
        name: row.try_get("name")?,
        direction: row.try_get("direction")?,
        company_id: row.try_get("company_id")?,
        person_id: row.try_get("person_id")?,
        amount: row.try_get::<f64, _>("amount")?,
        paid_amount: row.try_get::<f64, _>("paid_amount")?,
        due_on: row.try_get("due_on")?,
        status: row.try_get("status")?,
    })
}

const ENTRY_COLUMNS: &str = "id, name, direction, company_id, person_id, CAST(amount AS DOUBLE) AS amount, CAST(paid_amount AS DOUBLE) AS paid_amount, due_on, status";

pub(crate) async fn entry_for_update(tx: &mut Tx, id: Uuid) -> Result<Option<EntryRow>, AppError> {
    let sql = format!("SELECT {ENTRY_COLUMNS} FROM finance_entries WHERE id = ? FOR UPDATE");
    sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(id.to_string())
        .fetch_optional(&mut **tx)
        .await?
        .as_ref()
        .map(entry)
        .transpose()
}

pub(crate) async fn entry_by_charge(
    pool: &Db,
    provider: &str,
    reference: &str,
) -> Result<Option<Uuid>, AppError> {
    let id: Option<String> = sqlx::query_scalar(
        "SELECT id FROM finance_entries WHERE charge_provider = ? AND charge_reference = ?",
    )
    .bind(provider)
    .bind(reference)
    .fetch_optional(pool)
    .await?;
    Ok(id.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) struct NewPayment<'a> {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) entry_id: Uuid,
    pub(crate) amount: f64,
    pub(crate) paid_on: NaiveDate,
    pub(crate) account_id: Option<&'a str>,
    pub(crate) method: &'a str,
    pub(crate) external_id: Option<&'a str>,
    pub(crate) notes: Option<&'a str>,
    pub(crate) created_by: Option<String>,
}

pub(crate) async fn payment_exists(
    tx: &mut Tx,
    entry_id: Uuid,
    external_id: &str,
) -> Result<bool, AppError> {
    let found: Option<String> = sqlx::query_scalar(
        "SELECT id FROM finance_payments WHERE entry_id = ? AND external_id = ?",
    )
    .bind(entry_id.to_string())
    .bind(external_id)
    .fetch_optional(&mut **tx)
    .await?;
    Ok(found.is_some())
}

pub(crate) async fn insert_payment(tx: &mut Tx, payment: &NewPayment<'_>) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO finance_payments (id, name, entry_id, amount, paid_on, account_id, method, external_id, notes, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(payment.id.to_string())
    .bind(&payment.name)
    .bind(payment.entry_id.to_string())
    .bind(payment.amount)
    .bind(payment.paid_on)
    .bind(payment.account_id)
    .bind(payment.method)
    .bind(payment.external_id)
    .bind(payment.notes)
    .bind(&payment.created_by)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn delete_payment(tx: &mut Tx, id: Uuid) -> Result<Option<Uuid>, AppError> {
    let entry: Option<String> =
        sqlx::query_scalar("SELECT entry_id FROM finance_payments WHERE id = ? FOR UPDATE")
            .bind(id.to_string())
            .fetch_optional(&mut **tx)
            .await?;
    if entry.is_some() {
        sqlx::query("DELETE FROM finance_payments WHERE id = ?")
            .bind(id.to_string())
            .execute(&mut **tx)
            .await?;
    }
    Ok(entry.and_then(|entry| Uuid::parse_str(&entry).ok()))
}

pub(crate) async fn paid_total(
    tx: &mut Tx,
    entry_id: Uuid,
) -> Result<(f64, Option<NaiveDate>), AppError> {
    let row = sqlx::query("SELECT CAST(COALESCE(SUM(amount), 0) AS DOUBLE) AS total, MAX(paid_on) AS last FROM finance_payments WHERE entry_id = ?")
        .bind(entry_id.to_string())
        .fetch_one(&mut **tx)
        .await?;
    Ok((row.try_get("total")?, row.try_get("last")?))
}

pub(crate) async fn set_paid(
    tx: &mut Tx,
    entry_id: Uuid,
    paid: f64,
    status: &str,
    paid_on: Option<NaiveDate>,
    overdue: bool,
) -> Result<(), AppError> {
    sqlx::query("UPDATE finance_entries SET paid_amount = ?, status = ?, paid_on = ?, overdue = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?")
        .bind(paid)
        .bind(status)
        .bind(paid_on)
        .bind(overdue)
        .bind(entry_id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn set_status(tx: &mut Tx, entry_id: Uuid, status: &str) -> Result<(), AppError> {
    sqlx::query("UPDATE finance_entries SET status = ?, overdue = 0, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?")
        .bind(status)
        .bind(entry_id.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

pub(crate) async fn set_charge(
    pool: &Db,
    entry_id: Uuid,
    provider: &str,
    reference: &str,
    url: Option<&str>,
    code: Option<&str>,
) -> Result<(), AppError> {
    sqlx::query("UPDATE finance_entries SET charge_provider = ?, charge_reference = ?, charge_url = ?, charge_code = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?")
        .bind(provider)
        .bind(reference)
        .bind(url)
        .bind(code)
        .bind(entry_id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

pub(crate) async fn newly_overdue(
    tx: &mut Tx,
    today: NaiveDate,
) -> Result<Vec<EntryRow>, AppError> {
    let sql = format!(
        "SELECT {ENTRY_COLUMNS} FROM finance_entries WHERE status IN ('open', 'partial') AND overdue = 0 AND due_on < ? ORDER BY due_on LIMIT 1000 FOR UPDATE"
    );
    let rows = sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(today)
        .fetch_all(&mut **tx)
        .await?;
    rows.iter().map(entry).collect()
}

pub(crate) async fn mark_overdue(tx: &mut Tx, ids: &[Uuid]) -> Result<(), AppError> {
    for id in ids {
        sqlx::query("UPDATE finance_entries SET overdue = 1 WHERE id = ?")
            .bind(id.to_string())
            .execute(&mut **tx)
            .await?;
    }
    Ok(())
}

pub(crate) struct Plan {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) category_id: Option<String>,
    pub(crate) account_id: Option<String>,
    pub(crate) amount_field: String,
    pub(crate) day_field: Option<String>,
    pub(crate) default_day: i64,
    pub(crate) days_ahead: i64,
}

pub(crate) async fn active_plans(pool: &Db) -> Result<Vec<Plan>, AppError> {
    let rows = sqlx::query("SELECT id, name, category_id, account_id, amount_field, day_field, default_day, days_ahead FROM finance_plans WHERE is_active = 1")
        .fetch_all(pool)
        .await?;
    rows.iter()
        .map(|row| {
            Ok(Plan {
                id: row.try_get("id")?,
                name: row.try_get("name")?,
                category_id: row.try_get("category_id")?,
                account_id: row.try_get("account_id")?,
                amount_field: row.try_get("amount_field")?,
                day_field: row.try_get("day_field")?,
                default_day: i64::from(row.try_get::<i32, _>("default_day")?),
                days_ahead: i64::from(row.try_get::<i32, _>("days_ahead")?),
            })
        })
        .collect()
}

pub(crate) async fn upsert_plan(tx: &mut Tx, plan: &Plan) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO finance_plans (id, name, category_id, account_id, amount_field, day_field, default_day, days_ahead) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE amount_field = VALUES(amount_field), \
         day_field = VALUES(day_field), default_day = VALUES(default_day), days_ahead = VALUES(days_ahead)",
    )
    .bind(&plan.id)
    .bind(&plan.name)
    .bind(&plan.category_id)
    .bind(&plan.account_id)
    .bind(&plan.amount_field)
    .bind(&plan.day_field)
    .bind(plan.default_day)
    .bind(plan.days_ahead)
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn plan_entry_exists(
    pool: &Db,
    plan_id: &str,
    company_id: &str,
    competence: NaiveDate,
) -> Result<bool, AppError> {
    let found: Option<String> = sqlx::query_scalar(
        "SELECT id FROM finance_entries WHERE plan_id = ? AND company_id = ? AND competence = ?",
    )
    .bind(plan_id)
    .bind(company_id)
    .bind(competence)
    .fetch_optional(pool)
    .await?;
    Ok(found.is_some())
}

pub(crate) struct MonthTotals {
    pub(crate) month: String,
    pub(crate) direction: String,
    pub(crate) expected: f64,
    pub(crate) settled: f64,
    pub(crate) overdue: f64,
}

pub(crate) async fn totals(
    pool: &Db,
    from: NaiveDate,
    to: NaiveDate,
    company_id: Option<&str>,
) -> Result<Vec<MonthTotals>, AppError> {
    let rows = sqlx::query(
        "SELECT DATE_FORMAT(due_on, '%Y-%m') AS month, direction, \
         CAST(SUM(amount) AS DOUBLE) AS expected, CAST(SUM(paid_amount) AS DOUBLE) AS settled, \
         CAST(SUM(CASE WHEN overdue = 1 THEN amount - paid_amount ELSE 0 END) AS DOUBLE) AS overdue \
         FROM finance_entries WHERE status <> 'cancelled' AND due_on BETWEEN ? AND ? AND (? IS NULL OR company_id = ?) \
         GROUP BY month, direction ORDER BY month, direction",
    )
    .bind(from)
    .bind(to)
    .bind(company_id)
    .bind(company_id)
    .fetch_all(pool)
    .await?;
    rows.iter()
        .map(|row| {
            Ok(MonthTotals {
                month: row.try_get("month")?,
                direction: row.try_get("direction")?,
                expected: row.try_get::<Option<f64>, _>("expected")?.unwrap_or(0.0),
                settled: row.try_get::<Option<f64>, _>("settled")?.unwrap_or(0.0),
                overdue: row.try_get::<Option<f64>, _>("overdue")?.unwrap_or(0.0),
            })
        })
        .collect()
}

pub(crate) struct CustomerEntry {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) amount: f64,
    pub(crate) paid_amount: f64,
    pub(crate) due_on: NaiveDate,
    pub(crate) status: String,
    pub(crate) overdue: bool,
    pub(crate) charge_url: Option<String>,
    pub(crate) charge_code: Option<String>,
}

pub(crate) async fn customer_entries(
    pool: &Db,
    company_id: &str,
    since: NaiveDate,
) -> Result<Vec<CustomerEntry>, AppError> {
    let rows = sqlx::query(
        "SELECT id, name, CAST(amount AS DOUBLE) AS amount, CAST(paid_amount AS DOUBLE) AS paid_amount, due_on, status, overdue, charge_url, charge_code \
         FROM finance_entries WHERE company_id = ? AND direction = 'in' AND status <> 'cancelled' AND (status IN ('open', 'partial') OR due_on >= ?) \
         ORDER BY due_on DESC LIMIT 60",
    )
    .bind(company_id)
    .bind(since)
    .fetch_all(pool)
    .await?;
    rows.iter()
        .map(|row| {
            Ok(CustomerEntry {
                id: row.try_get("id")?,
                name: row.try_get("name")?,
                amount: row.try_get("amount")?,
                paid_amount: row.try_get("paid_amount")?,
                due_on: row.try_get("due_on")?,
                status: row.try_get("status")?,
                overdue: row.try_get::<bool, _>("overdue")?,
                charge_url: row.try_get("charge_url")?,
                charge_code: row.try_get("charge_code")?,
            })
        })
        .collect()
}

pub(crate) async fn purge(tx: &mut Tx) -> Result<(), AppError> {
    for table in [
        "finance_payments",
        "finance_entries",
        "finance_plans",
        "finance_categories",
        "finance_accounts",
    ] {
        sqlx::query(sqlx::AssertSqlSafe(format!("DELETE FROM {table}")))
            .execute(&mut **tx)
            .await?;
    }
    Ok(())
}

use chrono::{Datelike, NaiveDate};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store::{self, EntryRow, NewPayment};
use crate::{ENTRY, MANAGE};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{ArchivedFilter, RecordQuery};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const ENTRY_NOT_FOUND: &str = "finance_entry_not_found";
pub(crate) const ENTRY_CLOSED: &str = "finance_entry_closed";
pub(crate) const INVALID_PAYMENT: &str = "finance_invalid_payment";
pub(crate) const NO_PROVIDER: &str = "finance_no_payment_provider";
pub(crate) const PROVIDER_FAILED: &str = "finance_payment_provider_failed";
pub(crate) const PROVIDER_POINT: &str = "finance.payment_provider";
pub(crate) const METHODS: [&str; 6] = ["pix", "boleto", "transfer", "cash", "card", "other"];

fn round(value: f64) -> f64 {
    (value * 100.0).round() / 100.0
}

fn not_found() -> AppError {
    AppError::not_found_code(ENTRY_NOT_FOUND, "lançamento não encontrado")
}

fn actor(scope: &AccessScope) -> Option<String> {
    (!scope.is_system()).then(|| scope.user_id().as_str().to_owned())
}

fn record(id: Uuid) -> Result<RecordRef, AppError> {
    Ok(RecordRef::new(RecordType::parse(ENTRY)?, id))
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    id: Uuid,
    event_type: &'static str,
    payload: Value,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: record(id)?,
            event_type,
            payload,
            changes: Vec::new(),
            ip: None,
        },
    )
    .await
}

fn summary(entry: &EntryRow) -> Value {
    json!({
        "entry_id": entry.id, "name": entry.name, "direction": entry.direction, "company_id": entry.company_id,
        "person_id": entry.person_id, "amount": entry.amount, "due_on": entry.due_on.to_string(),
        "record_type": if entry.company_id.is_some() { Some(aphel_sdk::organizations::RECORD_TYPE) } else if entry.person_id.is_some() { Some(aphel_sdk::people::RECORD_TYPE) } else { None },
        "record_id": entry.company_id.clone().or_else(|| entry.person_id.clone()),
    })
}

async fn refresh(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    entry: &EntryRow,
) -> Result<(f64, &'static str), AppError> {
    let (paid, last) = store::paid_total(tx, entry.id).await?;
    let paid = round(paid);
    let today = ctx.now().date_naive();
    let (status, paid_on) = if paid + 0.004 >= entry.amount {
        ("paid", last)
    } else if paid > 0.0 {
        ("partial", None)
    } else {
        ("open", None)
    };
    let overdue = status != "paid" && entry.due_on < today;
    store::set_paid(tx, entry.id, paid, status, paid_on, overdue).await?;
    Ok((paid, status))
}

pub(crate) struct PaymentInput {
    pub(crate) amount: f64,
    pub(crate) paid_on: Option<NaiveDate>,
    pub(crate) account_id: Option<String>,
    pub(crate) method: String,
    pub(crate) notes: Option<String>,
    pub(crate) external_id: Option<String>,
}

pub(crate) async fn record_payment(
    ctx: &Ctx<'_>,
    entry_id: Uuid,
    input: PaymentInput,
) -> Result<Value, AppError> {
    ctx.scope.require(&MANAGE)?;
    if !input.amount.is_finite() || input.amount <= 0.0 || !METHODS.contains(&input.method.as_str())
    {
        return Err(AppError::validation_code(
            INVALID_PAYMENT,
            "informe um valor maior que zero e a forma de pagamento",
        ));
    }
    let mut tx = ctx.begin().await?;
    let entry = store::entry_for_update(&mut tx, entry_id)
        .await?
        .ok_or_else(not_found)?;
    if matches!(entry.status.as_str(), "paid" | "cancelled") {
        return Err(AppError::conflict_code(
            ENTRY_CLOSED,
            "este lançamento já está pago ou cancelado",
        ));
    }
    if let Some(external) = input.external_id.as_deref()
        && store::payment_exists(&mut tx, entry_id, external).await?
    {
        tx.commit().await?;
        return Ok(json!({ "entry_id": entry_id, "duplicate": true }));
    }
    let amount = round(input.amount);
    if amount > round(entry.amount - entry.paid_amount) + 0.004 {
        return Err(AppError::validation_code(
            INVALID_PAYMENT,
            format!(
                "o valor passa do saldo em aberto ({:.2})",
                entry.amount - entry.paid_amount
            ),
        ));
    }
    let paid_on = input.paid_on.unwrap_or_else(|| ctx.now().date_naive());
    store::insert_payment(
        &mut tx,
        &NewPayment {
            id: Uuid::now_v7(),
            name: format!("{} · {amount:.2}", entry.name)
                .chars()
                .take(255)
                .collect(),
            entry_id,
            amount,
            paid_on,
            account_id: input.account_id.as_deref(),
            method: &input.method,
            external_id: input.external_id.as_deref(),
            notes: input.notes.as_deref(),
            created_by: actor(ctx.scope),
        },
    )
    .await?;
    let (paid, status) = refresh(ctx, &mut tx, &entry).await?;
    let mut payload = summary(&entry);
    payload["payment"] =
        json!({ "amount": amount, "paid_on": paid_on.to_string(), "method": input.method });
    payload["paid_amount"] = json!(paid);
    payload["status"] = json!(status);
    publish(
        ctx,
        &mut tx,
        entry_id,
        "finance_entry.payment_received",
        payload.clone(),
    )
    .await?;
    if status == "paid" {
        publish(ctx, &mut tx, entry_id, "finance_entry.paid", payload).await?;
    }
    tx.commit().await?;
    Ok(json!({ "entry_id": entry_id, "paid_amount": paid, "status": status }))
}

pub(crate) async fn undo_payment(ctx: &Ctx<'_>, payment_id: Uuid) -> Result<Value, AppError> {
    ctx.scope.require(&MANAGE)?;
    let mut tx = ctx.begin().await?;
    let entry_id = store::delete_payment(&mut tx, payment_id)
        .await?
        .ok_or_else(|| {
            AppError::not_found_code("finance_payment_not_found", "pagamento não encontrado")
        })?;
    let entry = store::entry_for_update(&mut tx, entry_id)
        .await?
        .ok_or_else(not_found)?;
    let (paid, status) = refresh(ctx, &mut tx, &entry).await?;
    let mut payload = summary(&entry);
    payload["payment_id"] = json!(payment_id);
    payload["paid_amount"] = json!(paid);
    publish(
        ctx,
        &mut tx,
        entry_id,
        "finance_entry.payment_reverted",
        payload,
    )
    .await?;
    tx.commit().await?;
    Ok(json!({ "entry_id": entry_id, "paid_amount": paid, "status": status }))
}

pub(crate) async fn cancel(ctx: &Ctx<'_>, entry_id: Uuid) -> Result<Value, AppError> {
    ctx.scope.require(&MANAGE)?;
    let mut tx = ctx.begin().await?;
    let entry = store::entry_for_update(&mut tx, entry_id)
        .await?
        .ok_or_else(not_found)?;
    if entry.status == "cancelled" || entry.paid_amount > 0.0 {
        return Err(AppError::conflict_code(
            ENTRY_CLOSED,
            "só é possível cancelar lançamentos sem pagamento; estorne os pagamentos antes",
        ));
    }
    store::set_status(&mut tx, entry_id, "cancelled").await?;
    publish(
        ctx,
        &mut tx,
        entry_id,
        "finance_entry.cancelled",
        summary(&entry),
    )
    .await?;
    tx.commit().await?;
    Ok(json!({ "entry_id": entry_id, "status": "cancelled" }))
}

pub(crate) async fn flag_overdue(ctx: &Ctx<'_>) -> Result<usize, AppError> {
    let today = ctx.now().date_naive();
    let mut tx = ctx.begin().await?;
    let entries = store::newly_overdue(&mut tx, today).await?;
    store::mark_overdue(
        &mut tx,
        &entries.iter().map(|entry| entry.id).collect::<Vec<_>>(),
    )
    .await?;
    for entry in &entries {
        let mut payload = summary(entry);
        payload["open_amount"] = json!(round(entry.amount - entry.paid_amount));
        payload["days_late"] = json!((today - entry.due_on).num_days());
        publish(ctx, &mut tx, entry.id, "finance_entry.overdue", payload).await?;
    }
    tx.commit().await?;
    Ok(entries.len())
}

fn due_date(year: i32, month: u32, day: i64) -> Option<NaiveDate> {
    let last = NaiveDate::from_ymd_opt(
        if month == 12 { year + 1 } else { year },
        if month == 12 { 1 } else { month + 1 },
        1,
    )?
    .pred_opt()?
    .day();
    NaiveDate::from_ymd_opt(year, month, (day.clamp(1, 31) as u32).min(last))
}

fn number(value: Option<&Value>) -> Option<f64> {
    match value? {
        Value::Number(number) => number.as_f64(),
        Value::String(text) => text.replace(',', ".").trim().parse().ok(),
        _ => None,
    }
}

pub(crate) async fn generate_recurring(ctx: &Ctx<'_>) -> Result<usize, AppError> {
    let plans = store::active_plans(ctx.pool()).await?;
    if plans.is_empty() {
        return Ok(0);
    }
    let today = ctx.now().date_naive();
    let mut companies = Vec::new();
    let mut offset = 0;
    loop {
        let page = ctx
            .list_records(
                aphel_sdk::organizations::RECORD_TYPE,
                RecordQuery {
                    archived: ArchivedFilter::Exclude,
                    window: ListWindow { offset, limit: 200 },
                    ..RecordQuery::default()
                },
            )
            .await?;
        let count = page.items.len();
        companies.extend(page.items);
        if count < 200 || companies.len() >= 20_000 {
            break;
        }
        offset += 200;
    }
    let mut created = 0;
    for plan in &plans {
        for company in &companies {
            let Some(company_id) = company.get("id").and_then(Value::as_str) else {
                continue;
            };
            let custom = company.get("custom_fields");
            let Some(amount) = number(custom.and_then(|fields| fields.get(&plan.amount_field)))
                .filter(|amount| *amount > 0.0)
            else {
                continue;
            };
            let day = plan
                .day_field
                .as_deref()
                .and_then(|field| number(custom.and_then(|fields| fields.get(field))))
                .map_or(plan.default_day, |day| day.round() as i64);
            for offset_months in 0..2 {
                let (year, month) = {
                    let month0 = today.month0() + offset_months;
                    (today.year() + (month0 / 12) as i32, month0 % 12 + 1)
                };
                let Some(due_on) = due_date(year, month, day) else {
                    continue;
                };
                if due_on < today || (due_on - today).num_days() > plan.days_ahead {
                    continue;
                }
                let competence = NaiveDate::from_ymd_opt(year, month, 1).unwrap_or(due_on);
                if store::plan_entry_exists(ctx.pool(), &plan.id, company_id, competence).await? {
                    continue;
                }
                let name = format!(
                    "{} {:02}/{} · {}",
                    plan.name,
                    month,
                    year,
                    company
                        .get("name")
                        .and_then(Value::as_str)
                        .unwrap_or_default()
                );
                ctx.create_record(
                    ENTRY,
                    json!({
                        "name": name.chars().take(255).collect::<String>(), "direction": "in", "company_id": company_id,
                        "category_id": plan.category_id, "account_id": plan.account_id, "amount": round(amount),
                        "due_on": due_on.to_string(), "competence": competence.to_string(), "plan_id": plan.id,
                    }),
                )
                .await?;
                created += 1;
            }
        }
    }
    Ok(created)
}

pub(crate) async fn request_charge(
    ctx: &Ctx<'_>,
    entry_id: Uuid,
    provider: Option<&str>,
) -> Result<Value, AppError> {
    ctx.scope.require(&MANAGE)?;
    let entry = ctx
        .load_record(ENTRY, entry_id)
        .await?
        .ok_or_else(not_found)?;
    if entry.get("direction").and_then(Value::as_str) != Some("in")
        || matches!(
            entry.get("status").and_then(Value::as_str),
            Some("paid" | "cancelled")
        )
    {
        return Err(AppError::conflict_code(
            ENTRY_CLOSED,
            "só é possível cobrar lançamentos a receber em aberto",
        ));
    }
    let contributions = ctx.app().runtime_contributions(PROVIDER_POINT);
    let contribution = contributions
        .into_iter()
        .find(|contribution| provider.is_none_or(|key| contribution.name == key))
        .ok_or_else(|| {
            AppError::unavailable_code(
                NO_PROVIDER,
                "nenhum plugin de cobrança (boleto ou Pix) instalado",
            )
        })?;
    let payer = match entry.get("company_id").and_then(Value::as_str).and_then(|id| Uuid::parse_str(id).ok()) {
        Some(id) => ctx.load_record(aphel_sdk::organizations::RECORD_TYPE, id).await?.map(|company| json!({ "name": company.get("name"), "tax_id": company.get("tax_id"), "email": company.get("email") })),
        None => None,
    };
    let output = contribution
        .call(ctx, json!({ "op": "create_charge", "entry_id": entry_id, "description": entry.get("name"), "amount": entry.get("amount"), "paid_amount": entry.get("paid_amount"), "due_on": entry.get("due_on"), "payer": payer }))
        .await
        .map_err(|error| AppError::unavailable_code(PROVIDER_FAILED, format!("o plugin de cobrança falhou: {error}")))?;
    if let Some(error) = output.get("error") {
        return Err(AppError::unavailable_code(
            PROVIDER_FAILED,
            error
                .get("message")
                .and_then(Value::as_str)
                .unwrap_or("o plugin de cobrança recusou")
                .to_owned(),
        ));
    }
    let reference = output
        .get("reference")
        .and_then(Value::as_str)
        .filter(|value| !value.is_empty() && value.len() <= 128)
        .ok_or_else(|| {
            AppError::unavailable_code(PROVIDER_FAILED, "resposta inesperada do plugin de cobrança")
        })?;
    let url = output
        .get("url")
        .and_then(Value::as_str)
        .filter(|url| url.starts_with("https://") && url.len() <= 1000);
    let code = output
        .get("code")
        .and_then(Value::as_str)
        .filter(|code| code.len() <= 2000);
    store::set_charge(
        ctx.pool(),
        entry_id,
        contribution.name,
        reference,
        url,
        code,
    )
    .await?;
    Ok(
        json!({ "entry_id": entry_id, "provider": contribution.name, "reference": reference, "url": url, "code": code }),
    )
}

pub(crate) async fn charge_paid(
    ctx: &Ctx<'_>,
    provider: &str,
    input: &Value,
) -> Result<Value, AppError> {
    let reference = input
        .get("reference")
        .and_then(Value::as_str)
        .ok_or_else(|| AppError::Validation("reference is required".to_owned()))?;
    let entry_id = store::entry_by_charge(ctx.pool(), provider, reference)
        .await?
        .ok_or_else(not_found)?;
    let amount = number(input.get("amount"))
        .ok_or_else(|| AppError::Validation("amount is required".to_owned()))?;
    let paid_on = input
        .get("paid_on")
        .and_then(Value::as_str)
        .and_then(|text| NaiveDate::parse_from_str(text.get(0..10)?, "%Y-%m-%d").ok());
    let scope = AccessScope::system().acting_as("plugin", provider);
    let system = ctx.with_scope(&scope);
    let method = input
        .get("method")
        .and_then(Value::as_str)
        .filter(|method| METHODS.contains(method))
        .unwrap_or("other");
    let external = input
        .get("event_id")
        .and_then(Value::as_str)
        .unwrap_or(reference)
        .chars()
        .take(128)
        .collect::<String>();
    record_payment(
        &system,
        entry_id,
        PaymentInput {
            amount,
            paid_on,
            account_id: None,
            method: method.to_owned(),
            notes: Some(format!("Pago via {provider}")),
            external_id: Some(external),
        },
    )
    .await
}

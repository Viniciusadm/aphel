use axum::Json;
use axum::extract::{Path, Query, State};
use chrono::NaiveDate;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use utoipa::{IntoParams, ToSchema};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::service::{self, PaymentInput};
use crate::{READ, TAG, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(add_payment))
        .routes(routes!(remove_payment))
        .routes(routes!(cancel_entry))
        .routes(routes!(charge_entry))
        .routes(routes!(summary))
        .routes(routes!(providers))
}

fn id(raw: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(raw.trim())
        .map_err(|_| AppError::not_found_code(service::ENTRY_NOT_FOUND, "não encontrado"))
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct PaymentRequest {
    pub(crate) amount: f64,
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) paid_on: Option<NaiveDate>,
    pub(crate) account_id: Option<String>,
    #[schema(example = "pix")]
    pub(crate) method: String,
    pub(crate) notes: Option<String>,
}

#[utoipa::path(post, path = "/finance/entries/{entry_id}/payments", tag = TAG, operation_id = "finance_add_payment",
    security(("session_cookie" = [])),
    description = "Registers a full or partial payment of an entry (`finance.manage`). The entry becomes `partial` or `paid` and `finance_entry.payment_received` (and `finance_entry.paid` when settled) is published. Fails with `finance_entry_closed` on a paid or cancelled entry and `finance_invalid_payment` when the amount is not positive, passes the open balance or the method is unknown (`pix`, `boleto`, `transfer`, `cash`, `card`, `other`).",
    params(("entry_id" = String, Path)),
    request_body = PaymentRequest,
    responses(
        (status = 200, description = "Updated entry status", body = Data<Value>),
        (status = 404, description = "Entry not found (`finance_entry_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Entry paid or cancelled (`finance_entry_closed`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid payment (`finance_invalid_payment`)", body = ErrorEnvelope),
    ))]
async fn add_payment(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(entry_id): Path<String>,
    JsonBody(request): JsonBody<PaymentRequest>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let result = service::record_payment(
        &ctx,
        id(&entry_id)?,
        PaymentInput {
            amount: request.amount,
            paid_on: request.paid_on,
            account_id: request.account_id.filter(|value| !value.trim().is_empty()),
            method: request.method,
            notes: request.notes.map(|notes| notes.chars().take(500).collect()),
            external_id: None,
        },
    )
    .await?;
    Ok(Json(Data::new(result)))
}

#[utoipa::path(delete, path = "/finance/payments/{payment_id}", tag = TAG, operation_id = "finance_remove_payment",
    security(("session_cookie" = [])),
    description = "Reverses a payment (`finance.manage`) and recalculates its entry (`finance_entry.payment_reverted`).",
    params(("payment_id" = String, Path)),
    responses(
        (status = 200, description = "Updated entry status", body = Data<Value>),
        (status = 404, description = "Payment not found (`finance_payment_not_found`)", body = ErrorEnvelope),
    ))]
async fn remove_payment(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(payment_id): Path<String>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(
        service::undo_payment(&ctx, id(&payment_id)?).await?,
    )))
}

#[utoipa::path(post, path = "/finance/entries/{entry_id}/cancel", tag = TAG, operation_id = "finance_cancel_entry",
    security(("session_cookie" = [])),
    description = "Cancels an entry without payments (`finance.manage`, `finance_entry.cancelled`).",
    params(("entry_id" = String, Path)),
    responses(
        (status = 200, description = "Cancelled", body = Data<Value>),
        (status = 409, description = "Entry with payments or already cancelled (`finance_entry_closed`)", body = ErrorEnvelope),
    ))]
async fn cancel_entry(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(entry_id): Path<String>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(
        service::cancel(&ctx, id(&entry_id)?).await?,
    )))
}

#[derive(Debug, Default, Deserialize, ToSchema)]
pub(crate) struct ChargeRequest {
    pub(crate) provider: Option<String>,
}

#[utoipa::path(post, path = "/finance/entries/{entry_id}/charge", tag = TAG, operation_id = "finance_charge_entry",
    security(("session_cookie" = [])),
    description = "Asks a billing plugin (contributing to `finance.payment_provider`) to create a bank slip or Pix charge for an open receivable (`finance.manage`); the link and the code are kept on the entry and shown to the client in the customer area. The plugin reports the payment with the `finance.charge_paid` operation.",
    params(("entry_id" = String, Path)),
    request_body = ChargeRequest,
    responses(
        (status = 200, description = "Charge", body = Data<Value>),
        (status = 503, description = "No billing plugin (`finance_no_payment_provider`) or it failed (`finance_payment_provider_failed`)", body = ErrorEnvelope),
    ))]
async fn charge_entry(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(entry_id): Path<String>,
    JsonBody(request): JsonBody<ChargeRequest>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(
        service::request_charge(&ctx, id(&entry_id)?, request.provider.as_deref()).await?,
    )))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct SummaryQuery {
    #[param(example = "2026-01")]
    pub(crate) from: Option<String>,
    #[param(example = "2026-12")]
    pub(crate) to: Option<String>,
    pub(crate) company_id: Option<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct MonthSummary {
    pub(crate) month: String,
    pub(crate) receivable: f64,
    pub(crate) received: f64,
    pub(crate) receivable_overdue: f64,
    pub(crate) payable: f64,
    pub(crate) paid: f64,
    pub(crate) payable_overdue: f64,
}

fn month_start(raw: Option<&str>, fallback: NaiveDate) -> NaiveDate {
    raw.and_then(|value| {
        NaiveDate::parse_from_str(&format!("{}-01", value.get(0..7)?), "%Y-%m-%d").ok()
    })
    .unwrap_or(fallback)
}

#[utoipa::path(get, path = "/finance/summary", tag = TAG, operation_id = "finance_summary",
    security(("session_cookie" = [])),
    description = "Totals per month by due date, cancelled entries left out: expected, settled and overdue receivables and payables (`finance.read`). Defaults to the current year.",
    params(SummaryQuery),
    responses((status = 200, description = "Months", body = Data<Vec<MonthSummary>>)))]
async fn summary(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<SummaryQuery>,
) -> Result<Json<Data<Vec<MonthSummary>>>, ApiError> {
    tenant.scope.require(&READ)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let today = ctx.now().date_naive();
    let year_start = NaiveDate::from_ymd_opt(chrono::Datelike::year(&today), 1, 1).unwrap_or(today);
    let from = month_start(query.from.as_deref(), year_start);
    let to = month_start(
        query.to.as_deref(),
        chrono::Datelike::with_month0(&year_start, 11).unwrap_or(year_start),
    );
    let to = to
        .checked_add_months(chrono::Months::new(1))
        .and_then(|date| date.pred_opt())
        .unwrap_or(to);
    let rows = store::totals(
        ctx.pool(),
        from,
        to,
        query
            .company_id
            .as_deref()
            .filter(|value| !value.is_empty()),
    )
    .await?;
    let mut months: Vec<MonthSummary> = Vec::new();
    for row in rows {
        let index = match months.iter().position(|month| month.month == row.month) {
            Some(index) => index,
            None => {
                months.push(MonthSummary {
                    month: row.month.clone(),
                    receivable: 0.0,
                    received: 0.0,
                    receivable_overdue: 0.0,
                    payable: 0.0,
                    paid: 0.0,
                    payable_overdue: 0.0,
                });
                months.len() - 1
            }
        };
        let month = &mut months[index];
        if row.direction == "in" {
            month.receivable = row.expected;
            month.received = row.settled;
            month.receivable_overdue = row.overdue;
        } else {
            month.payable = row.expected;
            month.paid = row.settled;
            month.payable_overdue = row.overdue;
        }
    }
    Ok(Json(Data::new(months)))
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct ProviderView {
    pub(crate) key: String,
    pub(crate) label: String,
}

#[utoipa::path(get, path = "/finance/providers", tag = TAG, operation_id = "finance_providers",
    security(("session_cookie" = [])),
    description = "Billing plugins installed (`finance.read`).",
    responses((status = 200, description = "Providers", body = Data<Vec<ProviderView>>)))]
async fn providers(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<ProviderView>>>, ApiError> {
    tenant.scope.require(&READ)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let items = ctx
        .app()
        .runtime_contributions(service::PROVIDER_POINT)
        .into_iter()
        .map(|contribution| ProviderView {
            key: contribution.name.to_owned(),
            label: contribution
                .title
                .clone()
                .unwrap_or_else(|| contribution.name.to_owned()),
        })
        .collect();
    Ok(Json(Data::new(items)))
}

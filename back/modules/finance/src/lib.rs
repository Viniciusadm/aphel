mod http;
mod portal;
mod section;
mod service;
mod store;
mod triggers;

use std::sync::Arc;

use async_trait::async_trait;
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_contract_automation::AutomationBuilder;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, HookCtx, Manifest, Migration, Module, ModuleCtx, OperationFuture,
    OperationSpec, WorkerParts, operation_input, operation_output,
};
use aphel_kernel::records::{RecordSaving, SavingRecord};
use aphel_sdk::platform::application::fields::builtin::{
    field, record_field, timestamps, with_fields,
};
use aphel_sdk::platform::application::fields::{
    EntityDefinition, EntityTraits, LocalizedLabels, WriteMode,
};
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::public_events::{
    PublicEventDefinition, PublicResource, event,
};
use aphel_sdk::platform::application::shared::{
    ExecutionContext, JobContext, JobHandler, RecordType,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{AccessScope, Permission, PermissionDefinition};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::records::GenericRecordHandler;
use aphel_sdk::{OperationKey, operation};

pub(crate) const KEY: &str = "finance";
pub(crate) const TAG: &str = "finance";
pub(crate) const READ: Permission = Permission::from_static("finance.read");
pub(crate) const MANAGE: Permission = Permission::from_static("finance.manage");
pub(crate) const ENTRY: &str = "finance.entry";
const ACCOUNT: &str = "finance.account";
const CATEGORY: &str = "finance.category";
const PLAN: &str = "finance.plan";
const PAYMENT: &str = "finance.payment";
const DAILY_JOB: &str = "finance.daily";
const DAILY_CRON: &str = "0 30 6 * * *";
const DESCRIPTION: &str = "Receivables and payables of any company or person, with full or partial payments, recurring billing from company fields (the monthly fee and due day), overdue notices to automations, totals per month, bank slip and Pix charges through billing plugins, and the company's charges in the customer area";

const ENTRY_RESOURCE: PublicResource = PublicResource::payload("finance.entry");
const PUBLIC_EVENTS: &[PublicEventDefinition] = &[
    event(
        "finance_entry.payment_received",
        ENTRY_RESOURCE,
        "A full or partial payment was registered on a finance entry",
    ),
    event(
        "finance_entry.paid",
        ENTRY_RESOURCE,
        "A finance entry was fully paid",
    ),
    event(
        "finance_entry.overdue",
        ENTRY_RESOURCE,
        "A finance entry passed its due date unpaid",
    ),
    event(
        "finance_entry.cancelled",
        ENTRY_RESOURCE,
        "A finance entry was cancelled",
    ),
    event(
        "finance_entry.payment_reverted",
        ENTRY_RESOURCE,
        "A payment of a finance entry was reversed",
    ),
];

pub(crate) fn labels(key: &str) -> LocalizedLabels {
    LocalizedLabels::from_catalog(include_str!("../locales/labels.json"), key)
}

fn definition(
    record_type: &'static str,
    table: &'static str,
    plural: &str,
    singular: &str,
) -> EntityDefinition {
    EntityDefinition::new(RecordType::from_static(record_type), table, READ)
        .capabilities(
            EntityTraits::default()
                .localized_labels(labels(plural))
                .singular_labels(labels(singular)),
        )
        .generic_mutations(MANAGE, MANAGE)
        .update_permission(MANAGE)
        .title_field("name")
}

fn account_definition() -> Result<EntityDefinition, AppError> {
    let definition = definition(ACCOUNT, "finance_accounts", "Accounts", "Account")
        .system_field(
            field("name", labels("Name"), FieldType::Text)?
                .required()
                .searchable(),
        )
        .system_field(
            field("kind", labels("Kind"), FieldType::Select)?
                .with_option("bank", labels("Bank"), None)
                .with_option("cash", labels("Cash"), None)
                .with_option("other", labels("Other"), None),
        )
        .system_field(field("details", labels("Details"), FieldType::Text)?)
        .system_field(field(
            "opening_balance",
            labels("Opening balance"),
            FieldType::Currency,
        )?)
        .system_field(field("is_active", labels("Active"), FieldType::Checkbox)?);
    Ok(
        with_fields(definition, timestamps()?).handler(Arc::new(GenericRecordHandler::new(
            RecordType::from_static(ACCOUNT),
        ))),
    )
}

fn direction_field() -> Result<aphel_sdk::platform::application::fields::SystemField, AppError> {
    Ok(field("direction", labels("Direction"), FieldType::Select)?
        .required()
        .with_option("in", labels("Receivable"), Some("#1a7f37"))
        .with_option("out", labels("Payable"), Some("#cf222e")))
}

fn category_definition() -> Result<EntityDefinition, AppError> {
    let definition = definition(CATEGORY, "finance_categories", "Categories", "Category")
        .system_field(
            field("name", labels("Name"), FieldType::Text)?
                .required()
                .searchable(),
        )
        .system_field(direction_field()?)
        .system_field(field("is_active", labels("Active"), FieldType::Checkbox)?);
    Ok(
        with_fields(definition, timestamps()?).handler(Arc::new(GenericRecordHandler::new(
            RecordType::from_static(CATEGORY),
        ))),
    )
}

fn plan_definition() -> Result<EntityDefinition, AppError> {
    let definition = definition(PLAN, "finance_plans", "Plans", "Plan")
        .system_field(field("name", labels("Name"), FieldType::Text)?.required())
        .system_field(record_field("category_id", labels("Category"), CATEGORY)?)
        .system_field(record_field("account_id", labels("Account"), ACCOUNT)?)
        .system_field(field("amount_field", labels("Amount field"), FieldType::Text)?.required())
        .system_field(field("day_field", labels("Day field"), FieldType::Text)?)
        .system_field(field(
            "default_day",
            labels("Default day"),
            FieldType::Number,
        )?)
        .system_field(field(
            "days_ahead",
            labels("Days ahead"),
            FieldType::Number,
        )?)
        .system_field(field("is_active", labels("Active"), FieldType::Checkbox)?);
    Ok(
        with_fields(definition, timestamps()?).handler(Arc::new(GenericRecordHandler::new(
            RecordType::from_static(PLAN),
        ))),
    )
}

fn entry_definition() -> Result<EntityDefinition, AppError> {
    let definition = EntityDefinition::new(RecordType::from_static(ENTRY), "finance_entries", READ)
        .events("finance_entry")
        .capabilities(
            EntityTraits::default()
                .primary_type()
                .localized_labels(labels("Entries"))
                .singular_labels(labels("Entry"))
                .free_text_fields(&["notes"]),
        )
        .generic_mutations(MANAGE, MANAGE)
        .update_permission(MANAGE)
        .title_field("name")
        .system_field(
            field("name", labels("Description"), FieldType::Text)?
                .required()
                .searchable(),
        )
        .system_field(direction_field()?)
        .system_field(record_field(
            "company_id",
            labels("Company"),
            aphel_sdk::organizations::RECORD_TYPE,
        )?)
        .system_field(record_field(
            "person_id",
            labels("Person"),
            aphel_sdk::people::RECORD_TYPE,
        )?)
        .system_field(field("counterparty", labels("Counterparty"), FieldType::Text)?.searchable())
        .system_field(record_field("category_id", labels("Category"), CATEGORY)?)
        .system_field(record_field("account_id", labels("Account"), ACCOUNT)?)
        .system_field(field("amount", labels("Amount"), FieldType::Currency)?.required())
        .system_field(field("paid_amount", labels("Paid amount"), FieldType::Currency)?.read_only())
        .system_field(field("due_on", labels("Due on"), FieldType::Date)?.required())
        .system_field(field("competence", labels("Competence"), FieldType::Date)?)
        .system_field(
            field("status", labels("Status"), FieldType::Select)?
                .read_only()
                .with_option("open", labels("Open"), Some("#1f6feb"))
                .with_option("partial", labels("Partial"), Some("#bf8700"))
                .with_option("paid", labels("Paid"), Some("#1a7f37"))
                .with_option("cancelled", labels("Cancelled"), Some("#6e7781")),
        )
        .system_field(field("overdue", labels("Overdue"), FieldType::Checkbox)?.read_only())
        .system_field(field("paid_on", labels("Paid on"), FieldType::Date)?.read_only())
        .system_field(field(
            "document_number",
            labels("Document number"),
            FieldType::Text,
        )?)
        .system_field(record_field("plan_id", labels("Recurring billing"), PLAN)?)
        .system_field(field("charge_url", labels("Charge link"), FieldType::Url)?.read_only())
        .system_field(field("charge_code", labels("Charge code"), FieldType::LongText)?.read_only())
        .system_field(field("notes", labels("Notes"), FieldType::LongText)?);
    Ok(
        with_fields(definition, timestamps()?).handler(Arc::new(GenericRecordHandler::new(
            RecordType::from_static(ENTRY),
        ))),
    )
}

fn payment_definition() -> Result<EntityDefinition, AppError> {
    let definition =
        EntityDefinition::new(RecordType::from_static(PAYMENT), "finance_payments", READ)
            .capabilities(
                EntityTraits::default()
                    .localized_labels(labels("Payments"))
                    .singular_labels(labels("Payment")),
            )
            .title_field("name")
            .system_field(field("name", labels("Description"), FieldType::Text)?.read_only())
            .system_field(record_field("entry_id", labels("Entry"), ENTRY)?.read_only())
            .system_field(field("amount", labels("Amount"), FieldType::Currency)?.read_only())
            .system_field(field("paid_on", labels("Paid on"), FieldType::Date)?.read_only())
            .system_field(record_field("account_id", labels("Account"), ACCOUNT)?.read_only())
            .system_field(
                field("method", labels("Method"), FieldType::Select)?
                    .read_only()
                    .with_option("pix", labels("Pix"), None)
                    .with_option("boleto", labels("Boleto"), None)
                    .with_option("transfer", labels("Transfer"), None)
                    .with_option("cash", labels("Cash"), None)
                    .with_option("card", labels("Card"), None)
                    .with_option("other", labels("Other"), None),
            )
            .system_field(field("notes", labels("Notes"), FieldType::Text)?.read_only());
    Ok(
        with_fields(definition, timestamps()?).handler(Arc::new(GenericRecordHandler::new(
            RecordType::from_static(PAYMENT),
        ))),
    )
}

async fn check_entry(
    _ctx: &mut HookCtx<'_>,
    mut saving: SavingRecord,
) -> Result<SavingRecord, AppError> {
    if saving.record_type.as_str() != ENTRY {
        return Ok(saving);
    }
    let values = &mut saving.draft.values;
    if let Some(amount) = values.get("amount").filter(|value| !value.is_null()) {
        let amount = amount
            .as_f64()
            .or_else(|| amount.as_str().and_then(|text| text.parse().ok()))
            .unwrap_or(0.0);
        if amount <= 0.0 {
            return Err(AppError::validation_code(
                "finance_invalid_entry",
                "o valor precisa ser maior que zero",
            ));
        }
    }
    if saving.draft.mode == WriteMode::Create {
        let counterparty = ["company_id", "person_id", "counterparty"]
            .iter()
            .any(|key| {
                values
                    .get(*key)
                    .is_some_and(|value| value.as_str().is_some_and(|text| !text.trim().is_empty()))
            });
        if !counterparty {
            return Err(AppError::validation_code(
                "finance_invalid_entry",
                "informe a empresa, a pessoa ou o fornecedor",
            ));
        }
        values.insert("status".to_owned(), json!("open"));
        values.insert("paid_amount".to_owned(), json!(0));
    }
    Ok(saving)
}

struct DailyHandler;

#[async_trait]
impl JobHandler for DailyHandler {
    fn kind(&self) -> &str {
        DAILY_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let runtime = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = runtime.ctx(&scope).await?;
        let created = service::generate_recurring(&ctx).await?;
        let overdue = service::flag_overdue(&ctx).await?;
        if created > 0 || overdue > 0 {
            tracing::info!(created, overdue, "finance daily run");
        }
        Ok(())
    }
}

const OP_PAYMENT: OperationKey<Value, Value> = operation!("finance.record_payment");
const OP_CHARGE_PAID: OperationKey<Value, Value> = operation!("finance.charge_paid");

#[derive(Deserialize)]
struct PaymentOp {
    entry_id: String,
    amount: f64,
    #[serde(default)]
    paid_on: Option<chrono::NaiveDate>,
    #[serde(default = "default_method")]
    method: String,
    #[serde(default)]
    notes: Option<String>,
}

fn default_method() -> String {
    "other".to_owned()
}

fn record_payment<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: PaymentOp = operation_input(input)?;
        let id = Uuid::parse_str(input.entry_id.trim()).map_err(|_| {
            AppError::not_found_code(service::ENTRY_NOT_FOUND, "lançamento não encontrado")
        })?;
        let result = service::record_payment(
            ctx,
            id,
            service::PaymentInput {
                amount: input.amount,
                paid_on: input.paid_on,
                account_id: None,
                method: input.method,
                notes: input.notes,
                external_id: None,
            },
        )
        .await?;
        operation_output(result)
    })
}

fn charge_paid<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let denied = || {
            AppError::forbidden_code(
                "finance_charge_not_allowed",
                "only the plugin of a billing provider can report its payments",
            )
        };
        let caller = ExecutionContext::current()
            .filter(|execution| execution.executor_kind == ExecutionContext::PLUGIN_EXECUTOR)
            .map(|execution| execution.executor)
            .ok_or_else(denied)?;
        let provider = ctx
            .app()
            .runtime_contributions(service::PROVIDER_POINT)
            .into_iter()
            .find(|contribution| contribution.source.as_deref() == Some(caller.as_str()))
            .ok_or_else(denied)?;
        operation_output(service::charge_paid(ctx, provider.name, &input).await?)
    })
}

pub struct FinanceModule;

#[async_trait]
impl Module for FinanceModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Finance", APHEL_VERSION)
            .description(DESCRIPTION)
            .owned_tables(&[
                "finance_accounts",
                "finance_categories",
                "finance_plans",
                "finance_entries",
                "finance_payments",
            ])
            .migration(Migration::new(
                1,
                "create finance",
                include_str!("../migrations/0001_create_finance.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.permission(PermissionDefinition::administrative(READ))
            .grant_to(["admin", "manager"]);
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin"]);
        app.entity(account_definition()?);
        app.entity(category_definition()?);
        app.entity(plan_definition()?);
        app.entity(entry_definition()?);
        app.entity(payment_definition()?);
        app.filter(RecordSaving, DEFAULT_PRIORITY, |ctx, saving| {
            Box::pin(check_entry(ctx, saving))
        });
        app.operation(
            OP_PAYMENT,
            OperationSpec::write("Register a full or partial payment of a finance entry (finance.manage): { entry_id, amount, paid_on?, method?: pix|boleto|transfer|cash|card|other, notes? } -> { entry_id, paid_amount, status }"),
            record_payment,
        );
        app.operation(
            OP_CHARGE_PAID,
            OperationSpec::write("Report that a charge created by a billing plugin was paid; only the plugin that contributes the provider may call it, idempotent by event_id: { reference, amount, paid_on?, method?, event_id? } -> { entry_id, paid_amount, status }"),
            charge_paid,
        );
        app.contribute(Arc::new(
            aphel_sdk::configuration::ConfigSectionFactory::new(80, |pool, _| {
                Arc::new(section::PlansSection::new(pool.clone()))
            }),
        ));
        app.openapi_tag(TAG, "Receivables, payables and payments")
            .routes(|_| http::router())
            .triggers(triggers::finance_triggers())
            .worker(|_| {
                WorkerParts::default()
                    .handler(Arc::new(DailyHandler))
                    .schedule(
                        ScheduledJobDefinition::new(DAILY_JOB, DAILY_CRON)
                            .expect("the finance daily cron expression is valid")
                            .with_max_attempts(1),
                    )
            });
        app.contribute::<dyn aphel_sdk::customer_portal::PortalSection>(Arc::new(
            portal::ReceivablesSection,
        ));
        app.contribute::<dyn aphel_contract_site::SiteContentSource>(Arc::new(
            aphel_contract_site::CoreIslands {
                owner: KEY,
                islands: portal::ISLANDS,
            },
        ));
        for definition in PUBLIC_EVENTS {
            app.public_event(*definition);
        }
        Ok(())
    }

    async fn export_data(&self, _ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        Ok(json!({ "records": "exported through the generic record export" }))
    }

    async fn purge_data(&self, _ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        store::purge(tx).await
    }
}

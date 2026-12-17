use std::sync::Arc;

use async_trait::async_trait;
use serde_json::{Map, Value};

use aphel_kernel::Ctx;
use aphel_kernel::domain::UserId;
use aphel_kernel::errors::AppError;
use aphel_sdk::assignment::AssignedRecord;
use aphel_sdk::module::module_settings;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer, RecordRef, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::tickets::{KEY, TICKET};

pub(crate) const SETTING_ASSIGNMENT_RULE: &str = "assignment_rule_id";

const TICKET_CREATED: &str = "ticket.created";
const TICKET_UPDATED: &str = "ticket.updated";
const OWNER: &str = "owner_id";
const TEAM: &str = "team_id";
const SOURCE: &str = "setting";
const CUSTOM_FIELDS: &str = "custom_fields";

pub(crate) struct Distribution {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Distribution {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

fn changed(payload: &Value, field: &str) -> bool {
    payload
        .get("changes")
        .and_then(Value::as_array)
        .is_some_and(|changes| {
            changes
                .iter()
                .any(|change| change.get("field").and_then(Value::as_str) == Some(field))
        })
}

fn text<'a>(record: &'a Value, key: &str) -> Option<&'a str> {
    record
        .get(key)
        .and_then(Value::as_str)
        .filter(|value| !value.trim().is_empty())
}

fn values_of(record: &Value) -> Map<String, Value> {
    let mut values = record.as_object().cloned().unwrap_or_default();
    if let Some(Value::Object(custom)) = values.remove(CUSTOM_FIELDS) {
        for (key, value) in custom {
            values.entry(key).or_insert(value);
        }
    }
    values
}

pub(crate) async fn rule_of(ctx: &Ctx<'_>) -> Result<Option<String>, AppError> {
    Ok(module_settings(ctx.pool(), KEY)
        .await?
        .get(SETTING_ASSIGNMENT_RULE)
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|rule| !rule.is_empty())
        .map(str::to_owned))
}

async fn distribute(
    ctx: &Ctx<'_>,
    event: &DomainEvent,
    record: &RecordRef,
) -> Result<(), AppError> {
    let created = event.event_type == TICKET_CREATED;
    if !created && (!changed(&event.payload, TEAM) || changed(&event.payload, OWNER)) {
        return Ok(());
    }
    let Some(rule) = rule_of(ctx).await? else {
        return Ok(());
    };
    let Some(selector) = aphel_sdk::assignment::selector(ctx)? else {
        return Ok(());
    };
    let Some(ticket) = ctx.load_record(TICKET, record.record_id).await? else {
        return Ok(());
    };
    if text(&ticket, "resolved_at").is_some() || text(&ticket, "closed_at").is_some() {
        return Ok(());
    }
    let current = text(&ticket, OWNER).and_then(|owner| UserId::new(owner.to_owned()).ok());
    if created && current.is_some() {
        return Ok(());
    }
    let values = values_of(&ticket);
    selector
        .assign_record(
            ctx,
            AssignedRecord {
                rule: &rule,
                record: record.clone(),
                values: &values,
                owner_field: OWNER,
                source: SOURCE,
                idempotency_key: format!("tickets:{}:{}", record.record_id, event.id),
                keep: current.as_ref(),
            },
        )
        .await?;
    Ok(())
}

#[async_trait]
impl EventConsumer for Distribution {
    fn name(&self) -> &str {
        "tickets.distribution"
    }

    fn accepts(&self, event_type: &str) -> bool {
        matches!(event_type, TICKET_CREATED | TICKET_UPDATED)
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let Some(record) = event.record.as_ref() else {
            return Ok(());
        };
        if record.record_type.as_str() != TICKET {
            return Ok(());
        }
        let scope = AccessScope::system();
        let ctx = Ctx::from_parts(
            &scope,
            self.pool.clone(),
            self.catalog.registry().await?,
            Arc::new(MySqlEventPublisher::new()),
            Arc::new(MySqlAuditLog::new()),
        );
        distribute(
            &ctx,
            event,
            &RecordRef::new(RecordType::from_static(TICKET), record.record_id),
        )
        .await
    }
}

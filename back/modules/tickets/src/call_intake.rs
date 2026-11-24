use std::sync::Arc;

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_contract_crm::CrmRecordTypes;
use aphel_contract_telephony::{CALL_LOGGED, CALL_TRANSCRIBED};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::module::module_settings;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::tickets::{KEY, TICKET};
use aphel_sdk::{OperationKey, operation};

pub(crate) const SETTING_CREATE_FROM_CALLS: &str = "create_from_calls";
const OP_FILL: OperationKey<Value, Value> = operation!("ai_fields.fill");
const SUBJECT_CHARS: usize = 120;

pub(crate) struct CallIntake {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl CallIntake {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

fn text<'a>(payload: &'a Value, key: &str) -> Option<&'a str> {
    payload
        .get(key)
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
}

fn id(payload: &Value, key: &str) -> Option<Uuid> {
    text(payload, key).and_then(|value| Uuid::parse_str(value).ok())
}

async fn default_subject(ctx: &Ctx<'_>) -> Result<&'static str, AppError> {
    Ok(if ctx.organization_locale().await?.starts_with("en") {
        "Incoming call"
    } else {
        "Ligação recebida"
    })
}

fn first_line(text: &str) -> Option<String> {
    let line = text.lines().map(str::trim).find(|line| !line.is_empty())?;
    let mut subject: String = line.chars().take(SUBJECT_CHARS).collect();
    if line.chars().count() > SUBJECT_CHARS {
        subject.push('…');
    }
    Some(subject)
}

impl CallIntake {
    async fn logged(&self, ctx: &Ctx<'_>, payload: &Value) -> Result<(), AppError> {
        if text(payload, "direction") != Some("inbound") {
            return Ok(());
        }
        let Some(activity_id) = id(payload, "activity_id") else {
            return Ok(());
        };
        let related = text(payload, "record_type").zip(id(payload, "record_id"));
        let (requester, organization) = match related {
            None => (None, None),
            Some((record_type, record_id)) if record_type == RecordType::CONTACT.as_str() => {
                (Some(record_id), None)
            }
            Some((record_type, record_id)) if record_type == RecordType::COMPANY.as_str() => {
                (None, Some(record_id))
            }
            Some(_) => return Ok(()),
        };
        if !module_settings(ctx.pool(), KEY)
            .await?
            .get(SETTING_CREATE_FROM_CALLS)
            .and_then(Value::as_bool)
            .unwrap_or(true)
        {
            return Ok(());
        }
        let created = ctx
            .create_record(
                TICKET,
                json!({
                    "subject": default_subject(ctx).await?,
                    "channel": "phone",
                    "requester_id": requester.map(|id| id.to_string()),
                    "organization_id": organization.map(|id| id.to_string()),
                }),
            )
            .await?;
        let Some(ticket) = id(&created, "id") else {
            return Ok(());
        };
        ctx.update_record(
            RecordType::ACTIVITY.as_str(),
            activity_id,
            json!({ "record_type": TICKET, "record_id": ticket.to_string() }),
        )
        .await?;
        Ok(())
    }

    async fn transcribed(&self, ctx: &Ctx<'_>, payload: &Value) -> Result<(), AppError> {
        if text(payload, "record_type") != Some(TICKET) {
            return Ok(());
        }
        let (Some(ticket), Some(transcript)) =
            (id(payload, "record_id"), text(payload, "transcript"))
        else {
            return Ok(());
        };
        let Some(current) = ctx.load_record(TICKET, ticket).await? else {
            return Ok(());
        };
        let mut changes = serde_json::Map::new();
        if text(&current, "description").is_none() {
            changes.insert("description".to_owned(), json!(transcript));
        }
        if text(&current, "subject") == Some(default_subject(ctx).await?)
            && let Some(subject) = first_line(transcript)
        {
            changes.insert("subject".to_owned(), json!(subject));
        }
        if !changes.is_empty() {
            ctx.update_record(TICKET, ticket, Value::Object(changes))
                .await?;
        }
        if ctx.has_operation(OP_FILL) {
            ctx.call(
                OP_FILL,
                json!({
                    "record_type": TICKET,
                    "record_id": ticket.to_string(),
                    "text": transcript,
                }),
            )
            .await?;
        }
        Ok(())
    }
}

#[async_trait]
impl EventConsumer for CallIntake {
    fn name(&self) -> &str {
        "tickets.call_intake"
    }

    fn accepts(&self, event_type: &str) -> bool {
        matches!(event_type, CALL_LOGGED | CALL_TRANSCRIBED)
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let scope = AccessScope::system();
        let ctx = Ctx::from_parts(
            &scope,
            self.pool.clone(),
            self.catalog.registry().await?,
            Arc::new(MySqlEventPublisher::new()),
            Arc::new(MySqlAuditLog::new()),
        );
        match event.event_type.as_str() {
            CALL_LOGGED => self.logged(&ctx, &event.payload).await,
            CALL_TRANSCRIBED => self.transcribed(&ctx, &event.payload).await,
            _ => Ok(()),
        }
    }
}

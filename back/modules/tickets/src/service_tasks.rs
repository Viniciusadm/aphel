use std::sync::Arc;

use async_trait::async_trait;
use chrono::{Duration, SecondsFormat};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store;
use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::tickets::TICKET;

const TICKET_CREATED: &str = "ticket.created";
const TICKET_UPDATED: &str = "ticket.updated";
const STATUS_OPEN: &str = "open";
const STATUS_CANCELED: &str = "canceled";

pub(crate) struct ServiceTasks {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl ServiceTasks {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

fn uuid_of(values: &Value, key: &str) -> Option<Uuid> {
    values
        .get(key)
        .and_then(Value::as_str)
        .and_then(|text| Uuid::parse_str(text).ok())
}

fn text_of<'a>(values: &'a Value, key: &str) -> Option<&'a str> {
    values.get(key).and_then(Value::as_str)
}

pub(crate) fn task_record() -> RecordType {
    RecordType::ACTIVITY
}

async fn create_tasks(
    ctx: &Ctx<'_>,
    ticket_id: Uuid,
    service_id: Uuid,
    owner: Option<&str>,
) -> Result<(), AppError> {
    let Some(catalog) = aphel_sdk::service_catalog::catalog(ctx) else {
        return Ok(());
    };
    let Some(service) = catalog.find(ctx.pool(), service_id).await? else {
        return Ok(());
    };
    let templates = service.task_templates();
    if templates.is_empty() {
        return Ok(());
    }
    let Some(writer) = ctx.services().get::<dyn aphel_sdk::tasks::TaskWriter>() else {
        return Ok(());
    };
    for template in templates {
        if !store::reserve_service_task(
            ctx.pool(),
            ticket_id,
            service_id,
            &template.key,
            template.ai_can_complete,
        )
        .await?
        {
            continue;
        }
        let created = writer
            .create(
                ctx,
                aphel_sdk::tasks::CreateActivityCommand {
                    title: template.title.clone(),
                    due_at: template.due_in_days.map(|days| {
                        (ctx.now() + Duration::days(i64::from(days)))
                            .to_rfc3339_opts(SecondsFormat::Secs, true)
                    }),
                    owner_id: owner.map(str::to_owned),
                    record_type: Some(TICKET.to_owned()),
                    record_id: Some(ticket_id.to_string()),
                    ..aphel_sdk::tasks::CreateActivityCommand::default()
                },
            )
            .await;
        match created {
            Ok(task_id) => {
                store::attach_service_task(
                    ctx.pool(),
                    ticket_id,
                    service_id,
                    &template.key,
                    Some(task_id),
                )
                .await?
            }
            Err(error) => {
                store::attach_service_task(ctx.pool(), ticket_id, service_id, &template.key, None)
                    .await?;
                return Err(error);
            }
        }
    }
    Ok(())
}

async fn open_task(ctx: &Ctx<'_>, task_id: Uuid) -> Result<Option<Value>, AppError> {
    Ok(ctx
        .load_record(task_record().as_str(), task_id)
        .await?
        .filter(|task| text_of(task, "status") == Some(STATUS_OPEN)))
}

async fn reconcile(ctx: &Ctx<'_>, ticket_id: Uuid) -> Result<(), AppError> {
    let Some(ticket) = ctx.load_record(TICKET, ticket_id).await? else {
        return Ok(());
    };
    let canceled = match aphel_sdk::workflow::WorkflowReader::of(ctx) {
        Ok(workflow) => workflow
            .record_stage(TICKET, ticket_id)
            .await?
            .is_some_and(|stage| stage.kind == aphel_sdk::workflow::StageKind::Canceled),
        Err(_) => false,
    };
    let service = uuid_of(&ticket, "service_id").filter(|_| !canceled);
    let owner = text_of(&ticket, "owner_id").filter(|owner| !owner.is_empty());
    for link in store::service_task_links(ctx.pool(), ticket_id).await? {
        let Some(task_id) = link.task_id else {
            continue;
        };
        let Some(task) = open_task(ctx, task_id).await? else {
            continue;
        };
        if Some(link.service_id) != service {
            ctx.update_record(
                task_record().as_str(),
                task_id,
                json!({ "status": STATUS_CANCELED }),
            )
            .await?;
        } else if let Some(owner) = owner
            && text_of(&task, "owner_id").is_none_or(str::is_empty)
        {
            ctx.update_record(
                task_record().as_str(),
                task_id,
                json!({ "owner_id": owner }),
            )
            .await?;
        }
    }
    if let Some(service) = service {
        create_tasks(ctx, ticket_id, service, owner).await?;
    }
    Ok(())
}

#[async_trait]
impl EventConsumer for ServiceTasks {
    fn name(&self) -> &str {
        "tickets.service_tasks"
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
        reconcile(&ctx, record.record_id).await
    }
}

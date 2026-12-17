use std::sync::Arc;

use async_trait::async_trait;
use chrono::Duration;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store;
use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{
    FAMILY_TELEGRAM, FAMILY_WHATSAPP, MESSAGE_RECEIVED, MESSAGE_SENT, channel_provider,
    conversation_links,
};
use aphel_sdk::module::module_settings;
use aphel_sdk::party::ContactPointKind;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer, RecordRef, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::sla::METRIC_FIRST_RESPONSE;
use aphel_sdk::tickets::{KEY, KIND_REQUEST, TICKET};
use aphel_sdk::workflow::{StageKind, WorkflowReader};

pub(crate) const SETTING_CREATE: &str = "create_from_messages";
pub(crate) const SETTING_REOPEN_DAYS: &str = "reopen_days";
const DEFAULT_REOPEN_DAYS: i64 = 7;
const SUBJECT_CHARS: usize = 120;

pub(crate) struct Intake {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Intake {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

fn links(payload: &Value) -> Vec<RecordRef> {
    payload
        .get("links")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|link| {
            Some(RecordRef::new(
                RecordType::parse(link.get("record_type")?.as_str()?).ok()?,
                Uuid::parse_str(link.get("record_id")?.as_str()?).ok()?,
            ))
        })
        .collect()
}

fn text(payload: &Value, key: &str) -> Option<String> {
    payload
        .get(key)
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
}

fn ticket_number(subject: &str) -> Option<u64> {
    let start = subject.find('#')?;
    let digits: String = subject[start + 1..]
        .chars()
        .take_while(char::is_ascii_digit)
        .collect();
    digits.parse().ok().filter(|number| *number > 0)
}

pub(crate) fn channel_of(kind: &str) -> &'static str {
    match channel_provider(kind) {
        Ok(provider) if provider.family().as_deref() == Some(FAMILY_WHATSAPP) => "whatsapp",
        Ok(provider) if provider.family().as_deref() == Some(FAMILY_TELEGRAM) => "telegram",
        Ok(provider) if provider.contact_kind() == ContactPointKind::Email => "email",
        Ok(provider) if provider.contact_kind() == ContactPointKind::Web => "web",
        _ => "other",
    }
}

fn first_line(text: &str) -> String {
    let line = text
        .lines()
        .find(|line| !line.trim().is_empty())
        .unwrap_or_default()
        .trim();
    let mut subject: String = line.chars().take(SUBJECT_CHARS).collect();
    if line.chars().count() > SUBJECT_CHARS {
        subject.push('…');
    }
    subject
}

pub(crate) async fn company_of(
    ctx: &Ctx<'_>,
    requester: Option<&str>,
) -> Result<Option<String>, AppError> {
    let Some(id) = requester.and_then(|id| Uuid::parse_str(id).ok()) else {
        return Ok(None);
    };
    Ok(
        match aphel_sdk::party::companies_of(ctx, id).await?.as_slice() {
            [only] => Some(only.to_string()),
            _ => None,
        },
    )
}

pub(crate) struct NewTicket<'a> {
    pub conversation_id: Option<Uuid>,
    pub subject: &'a str,
    pub description: &'a str,
    pub channel: &'a str,
    pub requester: Option<String>,
    pub service: Option<Uuid>,
    pub no_reply: bool,
    pub kind: &'a str,
    pub organization: Option<String>,
    pub undecided: bool,
    pub sender: Option<String>,
}

pub(crate) async fn open_ticket(
    ctx: &Ctx<'_>,
    ticket: NewTicket<'_>,
) -> Result<Option<Uuid>, AppError> {
    let NewTicket {
        conversation_id,
        subject,
        description,
        channel,
        requester,
        service,
        no_reply,
        kind,
        organization,
        undecided,
        sender,
    } = ticket;
    let organization = match organization {
        Some(organization) => Some(organization),
        None if undecided => None,
        None => company_of(ctx, requester.as_deref()).await?,
    };
    let created = ctx
        .create_record(
            TICKET,
            json!({
                "subject": subject,
                "description": description,
                "channel": channel,
                "requester_id": requester,
                "organization_id": organization,
                "service_id": service.map(|id| id.to_string()),
                "no_reply": no_reply,
                "kind": kind,
                "sender": sender,
            }),
        )
        .await?;
    let Some(id) = created
        .get("id")
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok())
    else {
        return Ok(None);
    };
    if let (Some(conversation_id), Some(links)) =
        (conversation_id, conversation_links(ctx.services()))
    {
        links
            .link(
                ctx,
                conversation_id,
                &RecordRef::new(RecordType::from_static(TICKET), id),
            )
            .await?;
    }
    Ok(Some(id))
}

impl Intake {
    async fn kind_of(
        &self,
        workflow: &WorkflowReader,
        id: Uuid,
    ) -> Result<Option<StageKind>, AppError> {
        Ok(workflow
            .record_stage(TICKET, id)
            .await?
            .map(|stage| stage.kind))
    }

    async fn reopen(
        &self,
        ctx: &Ctx<'_>,
        workflow: &WorkflowReader,
        id: Uuid,
    ) -> Result<(), AppError> {
        let Some(location) = workflow.record_location(TICKET, id).await? else {
            return Ok(());
        };
        let stages = workflow.list_stages(location.pipeline_id).await?;
        let Some(open) = stages
            .iter()
            .find(|stage| stage.is_active && stage.kind == StageKind::Open)
        else {
            return Ok(());
        };
        ctx.update_record(TICKET, id, json!({ "stage_id": open.id.to_string() }))
            .await?;
        Ok(())
    }

    async fn received(&self, ctx: &Ctx<'_>, event: &DomainEvent) -> Result<(), AppError> {
        let payload = &event.payload;
        if payload.get("automatic").and_then(Value::as_bool) == Some(true)
            || payload
                .get(aphel_sdk::messaging::HANDLER_KEY)
                .is_some_and(|handler| !handler.is_null())
        {
            return Ok(());
        }
        let linked = links(payload);
        if event.record.is_some() && event.record.as_ref() != linked.first() {
            return Ok(());
        }
        let settings = module_settings(ctx.pool(), KEY).await?;
        if !settings
            .get(SETTING_CREATE)
            .and_then(Value::as_bool)
            .unwrap_or(true)
        {
            return Ok(());
        }
        let Some(conversation_id) =
            text(payload, "conversation_id").and_then(|id| Uuid::parse_str(&id).ok())
        else {
            return Ok(());
        };
        let workflow = WorkflowReader::of(ctx)?;
        let reopen_days = settings
            .get(SETTING_REOPEN_DAYS)
            .and_then(Value::as_i64)
            .unwrap_or(DEFAULT_REOPEN_DAYS);
        let mut tickets: Vec<Uuid> = linked
            .iter()
            .filter(|record| record.record_type.as_str() == TICKET)
            .map(|record| record.record_id)
            .collect();
        tickets.sort_unstable_by(|left, right| right.cmp(left));
        for id in &tickets {
            if self.kind_of(&workflow, *id).await? == Some(StageKind::Open) {
                return Ok(());
            }
        }
        if let Some(latest) = tickets.first()
            && self.kind_of(&workflow, *latest).await? == Some(StageKind::Done)
            && store::resolved_at(ctx.pool(), *latest)
                .await?
                .is_some_and(|at| at + Duration::days(reopen_days) >= ctx.now())
        {
            return self.reopen(ctx, &workflow, *latest).await;
        }
        let links_service = conversation_links(ctx.services())
            .ok_or_else(|| AppError::Configuration("messaging is unavailable".to_owned()))?;
        if let Some(number) = text(payload, "subject").as_deref().and_then(ticket_number)
            && let Some(id) = store::find_by_number(ctx.pool(), number).await?
        {
            links_service
                .link(
                    ctx,
                    conversation_id,
                    &RecordRef::new(RecordType::from_static(TICKET), id),
                )
                .await?;
            if self.kind_of(&workflow, id).await? == Some(StageKind::Done) {
                self.reopen(ctx, &workflow, id).await?;
            }
            return Ok(());
        }
        let excerpt = text(payload, "excerpt").unwrap_or_default();
        let subject = text(payload, "subject")
            .map(|subject| first_line(&subject))
            .filter(|subject| !subject.is_empty())
            .or_else(|| Some(first_line(&excerpt)).filter(|line| !line.is_empty()))
            .or_else(|| text(payload, "peer_name"))
            .or_else(|| text(payload, "peer"))
            .unwrap_or_else(|| "Atendimento".to_owned());
        let requester = linked
            .iter()
            .find(|record| record.record_type == RecordType::CONTACT)
            .map(|record| record.record_id.to_string());
        let channel = text(payload, "channel_kind")
            .map(|kind| channel_of(&kind))
            .unwrap_or("other");
        if crate::triage::enabled(&settings) {
            if crate::triage::open_item(ctx, &linked).await? {
                return Ok(());
            }
            return crate::triage::receive(
                ctx,
                crate::triage::Received {
                    conversation_id,
                    subject,
                    excerpt,
                    channel,
                    requester,
                    sender: text(payload, "peer"),
                    sender_name: text(payload, "peer_name"),
                    message_type: text(payload, "message_type"),
                    automatic: crate::triage::automatic_prefixes(&settings),
                    reply_to_unknown: payload
                        .get("reply_to_unknown")
                        .and_then(Value::as_bool)
                        .unwrap_or(false),
                },
            )
            .await;
        }
        open_ticket(
            ctx,
            NewTicket {
                conversation_id: Some(conversation_id),
                subject: &subject,
                description: &excerpt,
                channel,
                requester,
                service: None,
                no_reply: false,
                kind: KIND_REQUEST,
                organization: None,
                undecided: false,
                sender: None,
            },
        )
        .await?;
        Ok(())
    }

    async fn sent(&self, ctx: &Ctx<'_>, event: &DomainEvent) -> Result<(), AppError> {
        if event
            .payload
            .get("sent_by_user_id")
            .is_none_or(Value::is_null)
        {
            return Ok(());
        }
        let Some(record) = event
            .record
            .as_ref()
            .filter(|record| record.record_type.as_str() == TICKET)
        else {
            return Ok(());
        };
        let mut tx = ctx.begin().await?;
        if store::mark_first_response(&mut tx, record.record_id, event.occurred_at).await?
            && let Some(milestones) = aphel_sdk::sla::milestones(ctx.services())
        {
            milestones
                .reach(ctx, &mut tx, record, METRIC_FIRST_RESPONSE)
                .await?;
        }
        tx.commit().await?;
        Ok(())
    }
}

#[async_trait]
impl EventConsumer for Intake {
    fn name(&self) -> &str {
        "tickets.intake"
    }

    fn accepts(&self, event_type: &str) -> bool {
        matches!(event_type, MESSAGE_RECEIVED | MESSAGE_SENT)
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
            MESSAGE_RECEIVED => self.received(&ctx, event).await,
            MESSAGE_SENT => self.sent(&ctx, event).await,
            _ => Ok(()),
        }
    }
}

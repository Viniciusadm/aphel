pub(crate) mod digest;
pub(crate) mod http;
pub(crate) mod mentioned;
pub(crate) mod split;
pub(crate) mod store;

use std::sync::Arc;

use async_trait::async_trait;
use chrono::Duration;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_fields::{
    AiFieldDefault, AiFieldKind, AiFieldsTask, DECIDED_EVENT, FILL_BLANK_ONLY, OWN_REVIEW,
    TRUSTED_CORRECTIONS,
};
use aphel_sdk::messaging::{BULK_MESSAGE_TYPE, conversation_links};
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::fields::builtin::{
    field, record_field, timestamps, with_fields,
};
use aphel_sdk::platform::application::fields::{EntityDefinition, EntityTraits};
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::shared::{
    DomainEvent, EventConsumer, ExecutionContext, JobContext, JobHandler, RecordRef, RecordType,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::{AccessScope, Permission};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::records::GenericRecordHandler;
use aphel_sdk::tickets::{INBOUND, KIND_INTERNAL, KIND_REQUEST, TRIAGE};

use crate::intake::NewTicket;
use crate::labels;

pub(crate) const TABLE: &str = "ticket_inbound";
pub(crate) const SETTING_TRIAGE: &str = "triage_messages";

pub(crate) const CATEGORY_REQUEST: &str = "request";
pub(crate) const CATEGORY_SPAM: &str = "spam";
pub(crate) const CATEGORY_PROMOTION: &str = "promotion";
pub(crate) const CATEGORY_UNRELATED: &str = "unrelated";
pub(crate) const CATEGORY_NOTICE: &str = "notice";
pub(crate) const CATEGORY_INTERNAL: &str = "internal";
pub(crate) const CATEGORIES: [&str; 6] = [
    CATEGORY_REQUEST,
    CATEGORY_INTERNAL,
    CATEGORY_NOTICE,
    CATEGORY_SPAM,
    CATEGORY_PROMOTION,
    CATEGORY_UNRELATED,
];

pub(crate) const STATUS_CLASSIFYING: &str = "classifying";
pub(crate) const STATUS_RESOLVING: &str = "resolving";
pub(crate) const STATUS_AWAITING_CONTACT: &str = "awaiting_contact";
pub(crate) const STATUS_NOT_TICKET: &str = "not_ticket";
pub(crate) const STATUS_CONVERTED: &str = "converted";
pub(crate) const STATUS_DISMISSED: &str = "dismissed";

pub(crate) const VERDICT_ALLOW: &str = "allow";
pub(crate) const VERDICT_BLOCK: &str = "block";

const REASON_BLOCKED: &str = "blocked_sender";
const REASON_ALLOWED: &str = "allowed_sender";
const REASON_BULK: &str = "bulk_mail";
const REASON_AUTOMATIC: &str = "automatic_sender";
const REASON_AI: &str = "ai";
const REASON_NO_AI: &str = "no_ai";
const REASON_TIMEOUT: &str = "timeout";
const REASON_UNKNOWN_REPLY: &str = "unknown_reply";
pub(crate) const REASON_MANUAL: &str = "manual";

const CONTACT_CREATED: &str = "contact.created";
const CONTACT_UPDATED: &str = "contact.updated";
const SWEEP_JOB: &str = "tickets.triage_sweep";
const SWEEP_CRON: &str = "0 */5 * * * *";
const STALE_MINUTES: i64 = 10;
pub(crate) const SETTING_OWN_COMPANY: &str = "own_company_id";
pub(crate) const SETTING_OFFICE_ADDRESSES: &str = "office_addresses";
pub(crate) const SETTING_AUTOMATIC: &str = "automatic_senders";
pub(crate) const DEFAULT_AUTOMATIC: &str = "noreply
no-reply
no_reply
donotreply
do-not-reply
newsletter
marketing
mailer
naoresponda
nao-responda
nao.responda
nao_responda
naoresponder";

fn select(
    key: &str,
    label: &str,
    options: &[(&str, &str)],
) -> Result<aphel_sdk::platform::application::fields::SystemField, AppError> {
    let mut select = field(key, labels(label), FieldType::Select)?;
    for (value, label) in options {
        select = select.with_option(*value, labels(label), None);
    }
    Ok(select)
}

fn conversation_field() -> Result<aphel_sdk::platform::application::fields::SystemField, AppError> {
    let mut conversation =
        field("conversation_id", labels("Conversation"), FieldType::Text)?.owner_managed();
    conversation.writers = vec![aphel_sdk::tickets::KEY.to_owned()];
    Ok(conversation)
}

pub(crate) fn definition() -> Result<EntityDefinition, AppError> {
    let record_type = RecordType::from_static(INBOUND);
    let permission = Permission::from_static(TRIAGE);
    let definition = EntityDefinition::new(record_type.clone(), TABLE, permission.clone())
        .events("ticket_inbound")
        .capabilities(
            EntityTraits::default()
                .with_trait(TRUSTED_CORRECTIONS)
                .with_trait(FILL_BLANK_ONLY)
                .with_trait(OWN_REVIEW)
                .team_access()
                .localized_labels(labels("Received messages"))
                .singular_labels(labels("Received message"))
                .related_record("contact_id", RecordType::CONTACT)
                .free_text_fields(&["sender_name", "sender", "excerpt"]),
        )
        .update_permission(permission.clone())
        .title_field("subject")
        .soft_delete_column("deleted_at")
        .system_field(
            field("subject", labels("Subject"), FieldType::Text)?
                .required()
                .searchable(),
        )
        .system_field(field("excerpt", labels("Excerpt"), FieldType::LongText)?.searchable())
        .system_field(field("sender", labels("Sender"), FieldType::Text)?.searchable())
        .system_field(field("sender_name", labels("Sender name"), FieldType::Text)?.searchable())
        .system_field(select(
            "channel",
            "Channel",
            &[
                ("whatsapp", "WhatsApp"),
                ("telegram", "Telegram"),
                ("email", "Email"),
                ("phone", "Phone"),
                ("web", "Web"),
                ("internal", "Internal"),
                ("other", "Other"),
            ],
        )?)
        .system_field(conversation_field()?)
        .system_field(record_field(
            "contact_id",
            labels("Contact"),
            RecordType::CONTACT.as_str(),
        )?)
        .system_field(select(
            "category",
            "Category",
            &[
                (CATEGORY_REQUEST, "Request"),
                (CATEGORY_INTERNAL, "Notice to the company"),
                (CATEGORY_NOTICE, "Notice about a customer"),
                (CATEGORY_SPAM, "Spam"),
                (CATEGORY_PROMOTION, "Promotion"),
                (CATEGORY_UNRELATED, "Unrelated"),
            ],
        )?)
        .system_field(select(
            "status",
            "Triage status",
            &[
                (STATUS_CLASSIFYING, "Classifying"),
                (STATUS_RESOLVING, "Classifying"),
                (STATUS_AWAITING_CONTACT, "Awaiting contact"),
                (STATUS_NOT_TICKET, "Not a ticket"),
                (STATUS_CONVERTED, "Converted"),
                (STATUS_DISMISSED, "Dismissed"),
            ],
        )?)
        .system_field(field("reason", labels("Reason"), FieldType::Text)?)
        .system_field(record_field(
            "ticket_id",
            labels("Ticket"),
            aphel_sdk::tickets::TICKET,
        )?);
    Ok(with_fields(definition, timestamps()?)
        .generic_mutations(permission.clone(), permission)
        .handler(Arc::new(GenericRecordHandler::new(record_type))))
}

pub(crate) const AI_TASK: &str = "tickets.triage_classify";
pub(crate) const TRIAGE_AI_TASK: aphel_sdk::ai::AiTask = aphel_sdk::ai::AiTask::new(
    AI_TASK,
    aphel_sdk::ai::AiTier::Fast,
    "Triagem das mensagens recebidas",
    "Received message triage",
);
pub(crate) const TRIAGE_FIELDS_TASK: AiFieldsTask = AiFieldsTask::new(INBOUND, AI_TASK);

pub(crate) fn ai_rule() -> AiFieldDefault {
    AiFieldDefault::new(
        INBOUND,
        "category",
        AiFieldKind::Classify,
        80,
        "Whether the message asks the team for something. request: someone asks for a service, a document, information or help, reports a problem, or answers about an ongoing matter. internal: nobody expects an answer, but it is about the company that received it and the team has to know or do something: invoices and payment reminders from suppliers it uses, its subscriptions, plans or prices about to change or be renewed, security alerts and account messages, its certificates expiring, changes in the hours or terms of a supplier, announcements. notice: nobody expects an answer either, but it is about one of the customers: results and progress of a customer's filing, a notice from a public body about a customer, a document issued or cancelled for a customer. Automatic messages and no-reply addresses are internal or notice when they are about something the company or its customers have or use. spam: unsolicited or fraudulent messages, phishing, scams. promotion: offers, advertising, newsletters, invitations to events and webinars, sales pitches. unrelated: anything else that needs no action and informs nothing, such as thanks with nothing to do or messages for someone else. When unsure between request and something else, answer request; when unsure between internal and notice, answer notice if a customer is named, otherwise internal; when unsure between these and promotion, answer internal, unless it only sells something.",
    )
}

pub(crate) fn enabled(settings: &Value) -> bool {
    settings
        .get(SETTING_TRIAGE)
        .and_then(Value::as_bool)
        .unwrap_or(true)
}

pub(crate) fn system_ctx<'a>(
    scope: &'a AccessScope,
    pool: &Db,
    registry: Arc<aphel_sdk::platform::application::fields::RecordTypeRegistry>,
) -> Ctx<'a> {
    Ctx::from_parts(
        scope,
        pool.clone(),
        registry,
        Arc::new(MySqlEventPublisher::new()),
        Arc::new(MySqlAuditLog::new()),
    )
}

fn domain(sender: &str) -> Option<&str> {
    sender.rsplit_once('@').map(|(_, domain)| domain)
}

fn patterns(sender: &str) -> Vec<String> {
    let sender = sender.trim().to_lowercase();
    let mut out = vec![sender.clone()];
    if let Some(domain) = domain(&sender) {
        out.push(format!("@{domain}"));
    }
    out
}

pub(crate) fn automatic_prefixes(settings: &Value) -> Vec<String> {
    settings
        .get(SETTING_AUTOMATIC)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .split(['\n', ','])
        .map(|prefix| prefix.trim().trim_end_matches('@').to_lowercase())
        .filter(|prefix| !prefix.is_empty())
        .collect()
}

async fn from_the_office(ctx: &Ctx<'_>, sender: Option<&str>) -> Result<bool, AppError> {
    let Some(sender) = sender else {
        return Ok(false);
    };
    let settings = aphel_sdk::module::module_settings(ctx.pool(), crate::KEY).await?;
    Ok(settings
        .get(SETTING_OFFICE_ADDRESSES)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .split(['\n', ',', ';'])
        .any(|address| {
            let address = address.trim();
            !address.is_empty() && address.eq_ignore_ascii_case(sender)
        }))
}

fn automatic_sender(sender: &str, prefixes: &[String]) -> bool {
    let local = sender.split('@').next().unwrap_or_default().to_lowercase();
    sender.contains('@')
        && prefixes
            .iter()
            .any(|prefix| local.starts_with(prefix.as_str()))
}

async fn prefilter(
    ctx: &Ctx<'_>,
    sender: Option<&str>,
) -> Result<Option<(&'static str, &'static str)>, AppError> {
    if let Some(sender) = sender {
        match store::verdict(ctx.pool(), &patterns(sender))
            .await?
            .as_deref()
        {
            Some(VERDICT_BLOCK) => return Ok(Some((CATEGORY_SPAM, REASON_BLOCKED))),
            Some(VERDICT_ALLOW) => return Ok(Some((CATEGORY_REQUEST, REASON_ALLOWED))),
            _ => {}
        }
    }
    Ok(None)
}

fn machine_sent(
    sender: Option<&str>,
    message_type: Option<&str>,
    automatic: &[String],
) -> Option<&'static str> {
    if message_type == Some(BULK_MESSAGE_TYPE) {
        return Some(REASON_BULK);
    }
    sender
        .is_some_and(|sender| automatic_sender(sender, automatic))
        .then_some(REASON_AUTOMATIC)
}

pub(crate) fn expects_no_reply(ticket: &Value) -> bool {
    ticket.get("no_reply").is_some_and(|value| {
        value.as_bool().unwrap_or(false) || value.as_i64().is_some_and(|value| value != 0)
    })
}

pub(crate) struct Notices;

#[async_trait]
impl aphel_sdk::messaging::SilentConversations for Notices {
    async fn silent(&self, ctx: &Ctx<'_>, conversation_id: Uuid) -> Result<bool, AppError> {
        store::silent(ctx.pool(), conversation_id).await
    }
}

impl aphel_sdk::sla::SlaExemption for Notices {
    fn exempt(&self, record_type: &str, values: &Value, metric: &str) -> bool {
        record_type == aphel_sdk::tickets::TICKET
            && metric == aphel_sdk::sla::METRIC_FIRST_RESPONSE
            && expects_no_reply(values)
    }
}

async fn ai_ready(ctx: &Ctx<'_>) -> bool {
    let Ok(runtime) = aphel_sdk::runtime() else {
        return false;
    };
    let Ok(full) = runtime.ctx(ctx.scope).await else {
        return false;
    };
    match aphel_sdk::ai::gateway(&full) {
        Ok(gateway) => gateway.is_routed(&full, AI_TASK).await.unwrap_or(false),
        Err(_) => false,
    }
}

pub(crate) struct SenderVerdicts;

#[async_trait]
impl aphel_sdk::messaging::BlockedSenders for SenderVerdicts {
    async fn rules(&self, ctx: &Ctx<'_>) -> Result<aphel_sdk::messaging::SenderRules, AppError> {
        let mut rules = aphel_sdk::messaging::SenderRules::default();
        for rule in store::senders(ctx.pool()).await? {
            match rule.verdict.as_str() {
                VERDICT_BLOCK => rules.blocked.push(rule.pattern),
                VERDICT_ALLOW => rules.allowed.push(rule.pattern),
                _ => {}
            }
        }
        Ok(rules)
    }
}

pub(crate) struct Received<'a> {
    pub conversation_id: Uuid,
    pub subject: String,
    pub excerpt: String,
    pub channel: &'a str,
    pub requester: Option<String>,
    pub sender: Option<String>,
    pub sender_name: Option<String>,
    pub message_type: Option<String>,
    pub automatic: Vec<String>,
    pub reply_to_unknown: bool,
}

pub(crate) async fn open_item(ctx: &Ctx<'_>, links: &[RecordRef]) -> Result<bool, AppError> {
    for link in links
        .iter()
        .filter(|link| link.record_type.as_str() == INBOUND)
    {
        let status = ctx
            .load_record(INBOUND, link.record_id)
            .await?
            .and_then(|record| {
                record
                    .get("status")
                    .and_then(Value::as_str)
                    .map(str::to_owned)
            });
        if status.as_deref().is_some_and(|status| {
            [
                STATUS_CLASSIFYING,
                STATUS_RESOLVING,
                STATUS_AWAITING_CONTACT,
                STATUS_NOT_TICKET,
            ]
            .contains(&status)
        }) {
            return Ok(true);
        }
    }
    Ok(false)
}

pub(crate) async fn receive(ctx: &Ctx<'_>, received: Received<'_>) -> Result<(), AppError> {
    let mut decided = prefilter(ctx, received.sender.as_deref()).await?;
    let machine = machine_sent(
        received.sender.as_deref(),
        received.message_type.as_deref(),
        &received.automatic,
    );
    let ai = decided.is_none() && ai_ready(ctx).await;
    if decided.is_none() && !ai {
        decided = machine.map(|reason| (CATEGORY_PROMOTION, reason));
    }
    let execution = ExecutionContext::module(aphel_sdk::tickets::KEY, "tickets.triage", None)?;
    let created = execution
        .scope(ctx.create_record(
            INBOUND,
            json!({
                "subject": received.subject,
                "excerpt": received.excerpt,
                "sender": received.sender.as_deref().map(|sender| sender.trim().to_lowercase()),
                "sender_name": received.sender_name,
                "channel": received.channel,
                "conversation_id": received.conversation_id.to_string(),
                "contact_id": received.requester,
                "category": decided.map(|(category, _)| category),
                "reason": decided
                    .map(|(_, reason)| reason)
                    .or(machine)
                    .or(received.reply_to_unknown.then_some(REASON_UNKNOWN_REPLY)),
                "status": STATUS_CLASSIFYING,
            }),
        ))
        .await?;
    let Some(id) = created
        .get("id")
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok())
    else {
        return Ok(());
    };
    if let Some(links) = conversation_links(ctx.services()) {
        links
            .link(
                ctx,
                received.conversation_id,
                &RecordRef::new(RecordType::from_static(INBOUND), id),
            )
            .await?;
    }
    if !ai {
        resolve(
            ctx,
            id,
            if decided.is_some() {
                None
            } else {
                Some(REASON_NO_AI)
            },
        )
        .await?;
    }
    Ok(())
}

fn text<'a>(record: &'a Value, key: &str) -> Option<&'a str> {
    record
        .get(key)
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
}

pub(crate) async fn resolve(ctx: &Ctx<'_>, id: Uuid, reason: Option<&str>) -> Result<(), AppError> {
    if !store::claim(ctx.pool(), id).await? {
        return Ok(());
    }
    let outcome = conclude(ctx, id, reason).await;
    if outcome.is_err() {
        store::release(ctx.pool(), id).await?;
    }
    outcome
}

async fn conclude(ctx: &Ctx<'_>, id: Uuid, reason: Option<&str>) -> Result<(), AppError> {
    let Some(record) = ctx.load_record(INBOUND, id).await? else {
        return Ok(());
    };
    let decided = text(&record, "category");
    let unknown_reply = text(&record, "reason") == Some(REASON_UNKNOWN_REPLY);
    if unknown_reply && decided.is_none() {
        ctx.update_record(
            INBOUND,
            id,
            json!({ "status": STATUS_NOT_TICKET, "reason": REASON_UNKNOWN_REPLY }),
        )
        .await?;
        return Ok(());
    }
    let stored = text(&record, "reason");
    let category = decided.unwrap_or(match stored {
        Some(REASON_BULK) => CATEGORY_PROMOTION,
        Some(REASON_AUTOMATIC) => CATEGORY_INTERNAL,
        _ => CATEGORY_REQUEST,
    });
    let by_ai = reason.is_some() && decided.is_some();
    let reason = stored
        .filter(|stored| match *stored {
            REASON_UNKNOWN_REPLY => false,
            REASON_BULK | REASON_AUTOMATIC => !by_ai,
            _ => true,
        })
        .map(str::to_owned)
        .or_else(|| reason.map(str::to_owned))
        .unwrap_or_else(|| REASON_AI.to_owned());
    if category == CATEGORY_NOTICE || category == CATEGORY_INTERNAL {
        let about = match category {
            _ if decided.is_none() => About::Unsure,
            CATEGORY_INTERNAL => About::Company,
            _ => About::Customer,
        };
        return open_notice(ctx, id, &record, &reason, about).await;
    }
    if category != CATEGORY_REQUEST {
        ctx.update_record(
            INBOUND,
            id,
            json!({ "status": STATUS_NOT_TICKET, "category": category, "reason": reason }),
        )
        .await?;
        return Ok(());
    }
    let office = from_the_office(ctx, text(&record, "sender")).await?;
    let contact = text(&record, "contact_id").filter(|_| !office);
    if contact.is_none() && !office {
        ctx.update_record(
            INBOUND,
            id,
            json!({ "status": STATUS_AWAITING_CONTACT, "reason": reason }),
        )
        .await?;
        return Ok(());
    }
    let ticket = convert(ctx, &record, contact, Vec::new()).await?;
    ctx.update_record(
        INBOUND,
        id,
        json!({
            "status": STATUS_CONVERTED,
            "category": CATEGORY_REQUEST,
            "reason": reason,
            "ticket_id": ticket.map(|ticket| ticket.to_string()),
        }),
    )
    .await?;
    Ok(())
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum About {
    Company,
    Customer,
    Unsure,
}

fn sender_of(record: &Value) -> Option<String> {
    let address = text(record, "sender")?;
    Some(match text(record, "sender_name") {
        Some(name) if name != address => format!("{name} <{address}>"),
        _ => address.to_owned(),
    })
}

pub(crate) async fn open_notice(
    ctx: &Ctx<'_>,
    id: Uuid,
    record: &Value,
    reason: &str,
    about: About,
) -> Result<(), AppError> {
    let conversation_id = text(record, "conversation_id").and_then(|id| Uuid::parse_str(id).ok());
    let subject = text(record, "subject").unwrap_or_default();
    let excerpt = text(record, "excerpt").unwrap_or_default();
    let message = split::full_text(ctx, conversation_id, excerpt).await;
    let attached =
        split::attachments(ctx, conversation_id, split::SPLIT_FILES, split::SPLIT_BYTES).await;
    let contact = if from_the_office(ctx, text(record, "sender")).await? {
        None
    } else {
        text(record, "contact_id").map(str::to_owned)
    };
    let company = match about {
        About::Company => None,
        _ => {
            mentioned::choose(
                ctx,
                mentioned::Source {
                    contact: contact.as_deref(),
                    subject,
                    message: &message,
                    sender_name: text(record, "sender_name").unwrap_or_default(),
                    conversation_id,
                },
            )
            .await?
            .company
        }
    };
    let internal = about == About::Company || (about == About::Unsure && company.is_none());
    let ticket = crate::intake::open_ticket(
        ctx,
        NewTicket {
            conversation_id,
            subject,
            description: &with_files(message, &attached.names),
            channel: text(record, "channel").unwrap_or("other"),
            requester: contact.filter(|_| !internal),
            service: None,
            no_reply: true,
            kind: if internal {
                KIND_INTERNAL
            } else {
                KIND_REQUEST
            },
            organization: company,
            undecided: true,
            sender: sender_of(record),
        },
    )
    .await?;
    if let (Some(conversation_id), Some(ticket)) = (conversation_id, ticket)
        && !attached.names.is_empty()
    {
        digest::enqueue(ctx, conversation_id, subject, &[ticket]).await?;
    }
    ctx.update_record(
        INBOUND,
        id,
        json!({
            "status": STATUS_CONVERTED,
            "category": if internal { CATEGORY_INTERNAL } else { CATEGORY_NOTICE },
            "reason": reason,
            "ticket_id": ticket.map(|ticket| ticket.to_string()),
        }),
    )
    .await?;
    Ok(())
}

fn with_files(message: String, names: &[String]) -> String {
    if names.is_empty() {
        return message;
    }
    format!("{message}\n\nAnexos: {}", names.join(", "))
        .trim()
        .to_owned()
}

async fn convert(
    ctx: &Ctx<'_>,
    record: &Value,
    contact: Option<&str>,
    companies: Vec<String>,
) -> Result<Option<Uuid>, AppError> {
    let conversation_id = text(record, "conversation_id").and_then(|id| Uuid::parse_str(id).ok());
    let subject = text(record, "subject").unwrap_or_default();
    let excerpt = text(record, "excerpt").unwrap_or_default();
    let channel = text(record, "channel").unwrap_or("other");
    let message = split::full_text(ctx, conversation_id, excerpt).await;
    let attached =
        split::attachments(ctx, conversation_id, split::SPLIT_FILES, split::SPLIT_BYTES).await;
    let decided = mentioned::load_all(ctx, &companies).await?;
    let several = decided.len() > 1;
    let choice = match decided.first() {
        Some(main) => mentioned::Choice {
            company: Some(main.id.clone()),
            options: decided,
        },
        None => {
            mentioned::choose(
                ctx,
                mentioned::Source {
                    contact,
                    subject,
                    message: &format!("{message}\n{}", attached.names.join("\n")),
                    sender_name: text(record, "sender_name").unwrap_or_default(),
                    conversation_id,
                },
            )
            .await?
        }
    };
    let open_choice: &[mentioned::Company] = if several || choice.company.is_none() {
        &choice.options
    } else {
        &[]
    };
    let parts = split::requests(
        ctx,
        text(record, "id"),
        subject,
        &message,
        &attached,
        open_choice,
    )
    .await;
    let body = with_files(message, &attached.names);
    let mut opened = Vec::new();
    if parts.len() > 1 {
        let total = parts.len();
        for (index, part) in parts.into_iter().enumerate() {
            let description = format!(
                "Pedido {} de {} do e-mail \"{}\": {}\n\n{}",
                index + 1,
                total,
                subject,
                part.summary,
                body
            );
            let ticket = crate::intake::open_ticket(
                ctx,
                NewTicket {
                    conversation_id,
                    subject: &part.subject,
                    description: &description,
                    channel,
                    requester: contact.map(str::to_owned),
                    service: Some(part.service_id),
                    no_reply: false,
                    kind: KIND_REQUEST,
                    organization: part.company_id.or_else(|| choice.company.clone()),
                    undecided: true,
                    sender: contact.is_none().then(|| sender_of(record)).flatten(),
                },
            )
            .await?;
            opened.extend(ticket);
        }
    } else {
        opened.extend(
            crate::intake::open_ticket(
                ctx,
                NewTicket {
                    conversation_id,
                    subject,
                    description: &body,
                    channel,
                    requester: contact.map(str::to_owned),
                    service: parts.first().map(|part| part.service_id),
                    no_reply: false,
                    kind: KIND_REQUEST,
                    organization: choice
                        .company
                        .clone()
                        .or_else(|| parts.first().and_then(|part| part.company_id.clone())),
                    undecided: true,
                    sender: contact.is_none().then(|| sender_of(record)).flatten(),
                },
            )
            .await?,
        );
    }
    if let Some(conversation_id) = conversation_id
        && !attached.names.is_empty()
        && !opened.is_empty()
    {
        digest::enqueue(ctx, conversation_id, subject, &opened).await?;
    }
    if let (Some(conversation_id), Some(links), Some(contact)) = (
        conversation_id,
        conversation_links(ctx.services()),
        contact.and_then(|contact| Uuid::parse_str(contact).ok()),
    ) {
        links
            .link(
                ctx,
                conversation_id,
                &RecordRef::new(RecordType::CONTACT, contact),
            )
            .await?;
    }
    Ok(opened.first().copied())
}

pub(crate) async fn release_for_contact(ctx: &Ctx<'_>, contact: &Value) -> Result<(), AppError> {
    let Some(contact_id) = contact.get("id").and_then(Value::as_str) else {
        return Ok(());
    };
    let mut senders: Vec<String> = ["email", "phone", "mobile"]
        .iter()
        .filter_map(|key| text(contact, key))
        .map(str::to_lowercase)
        .collect();
    let phones: Vec<String> = senders
        .iter()
        .map(|value| {
            value
                .chars()
                .filter(char::is_ascii_digit)
                .collect::<String>()
        })
        .filter(|digits| digits.len() >= 10)
        .flat_map(|digits| {
            [
                digits.clone(),
                format!("+{digits}"),
                format!("+55{digits}"),
                format!("55{digits}"),
            ]
        })
        .collect();
    senders.extend(phones);
    for id in store::awaiting_from(ctx.pool(), STATUS_AWAITING_CONTACT, &senders).await? {
        link_contact(ctx, id, contact_id, Vec::new()).await?;
    }
    Ok(())
}

pub(crate) async fn link_contact(
    ctx: &Ctx<'_>,
    id: Uuid,
    contact_id: &str,
    companies: Vec<String>,
) -> Result<(), AppError> {
    let Some(record) = ctx.load_record(INBOUND, id).await? else {
        return Ok(());
    };
    if text(&record, "status") != Some(STATUS_AWAITING_CONTACT) {
        return Ok(());
    }
    let ticket = convert(ctx, &record, Some(contact_id), companies).await?;
    ctx.update_record(
        INBOUND,
        id,
        json!({
            "contact_id": contact_id,
            "status": STATUS_CONVERTED,
            "ticket_id": ticket.map(|ticket| ticket.to_string()),
        }),
    )
    .await?;
    Ok(())
}

pub(crate) struct Decisions {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Decisions {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

#[async_trait]
impl EventConsumer for Decisions {
    fn name(&self) -> &str {
        "tickets.triage"
    }

    fn accepts(&self, event_type: &str) -> bool {
        event_type == DECIDED_EVENT
            || event_type == CONTACT_CREATED
            || event_type == CONTACT_UPDATED
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let Some(record) = &event.record else {
            return Ok(());
        };
        let scope = AccessScope::system();
        let ctx = system_ctx(&scope, &self.pool, self.catalog.registry().await?);
        if event.event_type == DECIDED_EVENT {
            if record.record_type.as_str() != INBOUND {
                return Ok(());
            }
            return resolve(&ctx, record.record_id, Some(REASON_AI)).await;
        }
        if record.record_type != RecordType::CONTACT {
            return Ok(());
        }
        let Some(contact) = ctx
            .load_record(RecordType::CONTACT.as_str(), record.record_id)
            .await?
        else {
            return Ok(());
        };
        release_for_contact(&ctx, &contact).await
    }
}

pub(crate) fn sweep_schedule() -> Result<ScheduledJobDefinition, AppError> {
    Ok(ScheduledJobDefinition::new(SWEEP_JOB, SWEEP_CRON)?.with_max_attempts(1))
}

pub(crate) struct Sweep {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Sweep {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn JobHandler> {
        Arc::new(Self { pool, catalog })
    }
}

#[async_trait]
impl JobHandler for Sweep {
    fn kind(&self) -> &str {
        SWEEP_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let scope = AccessScope::system();
        let ctx = system_ctx(&scope, &self.pool, self.catalog.registry().await?);
        let before = ctx.now() - Duration::minutes(STALE_MINUTES);
        for id in store::stale(ctx.pool(), before).await? {
            store::release(ctx.pool(), id).await?;
            if let Err(error) = resolve(&ctx, id, Some(REASON_TIMEOUT)).await {
                tracing::warn!(%error, %id, "received message triage could not be concluded");
            }
        }
        Ok(())
    }
}

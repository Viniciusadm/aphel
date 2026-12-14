use async_trait::async_trait;
use serde_json::Value;

use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::domain::UserId;
use aphel_kernel::errors::AppError;
use aphel_sdk::dependencies::DEPENDENCY_RESOLVED;
use aphel_sdk::notifications::{
    NotificationIntent, NotificationKind, NotificationSource, NotificationSourceContext,
    NotificationTexts, NotificationView, event_dedupe, payload_user,
};
use aphel_sdk::platform::application::mail::MailLocale;
use aphel_sdk::platform::application::shared::{DomainEvent, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::tickets::TICKET;

pub(crate) const TICKET_ASSIGNED: NotificationKind =
    NotificationKind::from_static("ticket_assigned");
pub(crate) const SUBTICKET_RESOLVED: NotificationKind =
    NotificationKind::from_static("subticket_resolved");

const TICKET_CREATED: &str = "ticket.created";
const TICKET_UPDATED: &str = "ticket.updated";

pub(crate) struct TicketNotifications;

fn changed_owner(payload: &Value) -> Option<UserId> {
    payload
        .get("changes")?
        .as_array()?
        .iter()
        .find(|change| change.get("field").and_then(Value::as_str) == Some("owner_id"))
        .and_then(|change| payload_user(change.get("new")))
}

fn is_ticket(record: &RecordRef) -> bool {
    record.record_type.as_str() == TICKET
}

#[async_trait]
impl NotificationSource for TicketNotifications {
    fn accepts(&self, event_type: &str) -> bool {
        matches!(
            event_type,
            TICKET_CREATED | TICKET_UPDATED | DEPENDENCY_RESOLVED
        )
    }

    async fn intents(
        &self,
        context: &NotificationSourceContext<'_>,
        event: &DomainEvent,
    ) -> Result<Vec<NotificationIntent>, AppError> {
        let Some(record) = event.record.clone().filter(is_ticket) else {
            return Ok(Vec::new());
        };
        let Some(summary) = context.directory.record_summary(&record).await? else {
            return Ok(Vec::new());
        };
        let (kind, recipient, body) = match event.event_type.as_str() {
            TICKET_CREATED => (TICKET_ASSIGNED, summary.owner_id.clone(), None),
            TICKET_UPDATED => match changed_owner(&event.payload) {
                Some(owner) => (TICKET_ASSIGNED, Some(owner), None),
                None => return Ok(Vec::new()),
            },
            DEPENDENCY_RESOLVED => {
                let Some(child) = event
                    .payload
                    .get("depends_on")
                    .and_then(|target| {
                        let record_type = target.get("record_type")?.as_str()?;
                        let id = target.get("record_id")?.as_str()?;
                        Some(RecordRef::new(
                            RecordType::parse(record_type).ok()?,
                            uuid::Uuid::parse_str(id).ok()?,
                        ))
                    })
                    .filter(is_ticket)
                else {
                    return Ok(Vec::new());
                };
                let title = context
                    .directory
                    .record_summary(&child)
                    .await?
                    .map(|child| child.title);
                (SUBTICKET_RESOLVED, summary.owner_id.clone(), title)
            }
            _ => return Ok(Vec::new()),
        };
        let Some(recipient) = recipient else {
            return Ok(Vec::new());
        };
        let title = match company_title(context, &recipient, &record).await? {
            Some(company) => format!("{} — {company}", summary.title),
            None => summary.title,
        };
        Ok(vec![
            NotificationIntent::new(recipient, kind, title, event_dedupe(event, kind))
                .with_record(Some(record))
                .with_body(body),
        ])
    }
}

async fn company_title(
    context: &NotificationSourceContext<'_>,
    recipient: &UserId,
    ticket: &RecordRef,
) -> Result<Option<String>, AppError> {
    let Ok(runtime) = aphel_sdk::runtime() else {
        return Ok(None);
    };
    let scope = AccessScope::system();
    let ctx = runtime.ctx(&scope).await?;
    let Some(company) = ctx
        .load_record(TICKET, ticket.record_id)
        .await?
        .and_then(|values| {
            values
                .get("organization_id")
                .and_then(Value::as_str)
                .and_then(|id| uuid::Uuid::parse_str(id).ok())
        })
    else {
        return Ok(None);
    };
    context
        .directory
        .visible_title(recipient, &RecordRef::new(RecordType::COMPANY, company))
        .await
}

pub(crate) struct TicketNotificationTexts;

impl NotificationTexts for TicketNotificationTexts {
    fn headline(&self, view: &NotificationView, actor: &str, locale: MailLocale) -> Option<String> {
        let en = locale == MailLocale::En;
        Some(match view.kind {
            TICKET_ASSIGNED if en => format!("{actor} assigned you a ticket"),
            TICKET_ASSIGNED => format!("{actor} atribuiu um chamado a você"),
            SUBTICKET_RESOLVED if en => {
                "A sub-ticket of one of your tickets was finished".to_owned()
            }
            SUBTICKET_RESOLVED => "Um subchamado de um chamado seu foi concluído".to_owned(),
            _ => return None,
        })
    }
}

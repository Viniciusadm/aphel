use async_trait::async_trait;
use serde_json::Value;

use aphel_kernel::errors::AppError;
use aphel_sdk::notifications::{
    NotificationIntent, NotificationKind, NotificationSource, NotificationSourceContext,
    NotificationTexts, NotificationView, event_dedupe,
};
use aphel_sdk::platform::application::mail::MailLocale;
use aphel_sdk::platform::application::shared::DomainEvent;
use aphel_sdk::sla::{LEVEL_CRITICAL, SLA_BREACHED, SLA_WARNING};

pub(crate) const SLA_AT_RISK: NotificationKind = NotificationKind::from_static("sla_at_risk");
pub(crate) const SLA_MISSED: NotificationKind = NotificationKind::from_static("sla_breached");

pub(crate) struct SlaNotifications;

#[async_trait]
impl NotificationSource for SlaNotifications {
    fn accepts(&self, event_type: &str) -> bool {
        matches!(event_type, SLA_WARNING | SLA_BREACHED)
    }

    async fn intents(
        &self,
        context: &NotificationSourceContext<'_>,
        event: &DomainEvent,
    ) -> Result<Vec<NotificationIntent>, AppError> {
        let kind = match event.event_type.as_str() {
            SLA_BREACHED => SLA_MISSED,
            SLA_WARNING
                if event.payload.get("level").and_then(Value::as_str) == Some(LEVEL_CRITICAL) =>
            {
                SLA_AT_RISK
            }
            _ => return Ok(Vec::new()),
        };
        let Some(record) = event.record.clone() else {
            return Ok(Vec::new());
        };
        let Some(summary) = context.directory.record_summary(&record).await? else {
            return Ok(Vec::new());
        };
        let Some(owner) = summary.owner_id else {
            return Ok(Vec::new());
        };
        Ok(vec![
            NotificationIntent::new(owner, kind, summary.title, event_dedupe(event, kind))
                .with_record(Some(record))
                .with_data(event.payload.clone()),
        ])
    }
}

pub(crate) struct SlaNotificationTexts;

impl NotificationTexts for SlaNotificationTexts {
    fn headline(
        &self,
        view: &NotificationView,
        _actor: &str,
        locale: MailLocale,
    ) -> Option<String> {
        let en = locale == MailLocale::En;
        Some(match view.kind {
            SLA_AT_RISK if en => "A deadline of one of your records is about to expire".to_owned(),
            SLA_AT_RISK => "Um prazo de um registro seu está perto de vencer".to_owned(),
            SLA_MISSED if en => "A deadline of one of your records expired".to_owned(),
            SLA_MISSED => "Um prazo de um registro seu venceu".to_owned(),
            _ => return None,
        })
    }
}

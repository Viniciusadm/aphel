use async_trait::async_trait;
use serde_json::{Value, json};

use crate::knowledge::service::{CREATED, REMOVED, RULE_CHANGED};
use aphel_kernel::errors::AppError;
use aphel_sdk::notifications::{
    ALL_CHANNELS, NotificationIntent, NotificationKind, NotificationKindDefinition,
    NotificationSource, NotificationSourceContext, NotificationTexts, NotificationView,
    event_dedupe, payload_text, payload_user,
};
use aphel_sdk::platform::application::mail::MailLocale;
use aphel_sdk::platform::application::shared::DomainEvent;

const LINK: &str = "/ai-knowledge";
pub(crate) const RULE_NOTIFICATION: NotificationKind =
    NotificationKind::from_static("ai_rule_changed");

pub(crate) fn kind() -> NotificationKindDefinition {
    NotificationKindDefinition {
        kind: RULE_NOTIFICATION,
        channels: ALL_CHANNELS,
        email_default: false,
        push_default: false,
    }
}

pub(crate) struct RuleNotifications;

#[async_trait]
impl NotificationSource for RuleNotifications {
    fn accepts(&self, event_type: &str) -> bool {
        event_type == RULE_CHANGED
    }

    async fn intents(
        &self,
        _context: &NotificationSourceContext<'_>,
        event: &DomainEvent,
    ) -> Result<Vec<NotificationIntent>, AppError> {
        let Some(recipients) = event.payload.get("recipients").and_then(Value::as_array) else {
            return Ok(Vec::new());
        };
        Ok(recipients
            .iter()
            .filter_map(|value| payload_user(Some(value)))
            .map(|recipient| {
                NotificationIntent::new(
                    recipient,
                    RULE_NOTIFICATION,
                    payload_text(&event.payload, "text").unwrap_or_default(),
                    event_dedupe(event, RULE_NOTIFICATION),
                )
                .with_link(Some(LINK.to_owned()))
                .with_data(json!({
                    "action": event.payload.get("action"),
                    "scope": event.payload.get("scope"),
                }))
            })
            .collect())
    }
}

pub(crate) struct RuleTexts;

impl NotificationTexts for RuleTexts {
    fn headline(&self, view: &NotificationView, actor: &str, locale: MailLocale) -> Option<String> {
        if view.kind != RULE_NOTIFICATION {
            return None;
        }
        let action = view
            .data
            .get("action")
            .and_then(Value::as_str)
            .unwrap_or_default();
        Some(match action {
            CREATED => locale
                .pick(
                    &format!("{actor} ensinou uma regra à IA"),
                    &format!("{actor} taught the AI a rule"),
                )
                .to_owned(),
            REMOVED => locale
                .pick(
                    &format!("{actor} apagou uma regra da IA"),
                    &format!("{actor} removed an AI rule"),
                )
                .to_owned(),
            _ => locale
                .pick(
                    &format!("{actor} mudou uma regra da IA"),
                    &format!("{actor} changed an AI rule"),
                )
                .to_owned(),
        })
    }
}

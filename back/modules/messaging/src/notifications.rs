use async_trait::async_trait;
use serde_json::Value;

use aphel_kernel::errors::AppError;
use aphel_sdk::notifications::{
    NotificationIntent, NotificationKind, NotificationSource, NotificationSourceContext,
    NotificationTexts, NotificationView, event_dedupe, payload_user,
};
use aphel_sdk::platform::application::mail::MailLocale;
use aphel_sdk::platform::application::shared::DomainEvent;

use crate::{CONVERSATION_ASSIGNED, CONVERSATION_TRANSFERRED, MESSAGE_RECEIVED};

pub(crate) const NEW_MESSAGE: NotificationKind =
    NotificationKind::from_static("conversation_message");
pub(crate) const ASSIGNED: NotificationKind =
    NotificationKind::from_static("conversation_assigned");

pub(crate) const TRANSFERRED: NotificationKind =
    NotificationKind::from_static("conversation_transferred");

pub(crate) struct ConversationNotifications;

fn title(payload: &Value) -> String {
    ["peer_name", "subject", "peer"]
        .iter()
        .find_map(|key| {
            payload
                .get(*key)
                .and_then(Value::as_str)
                .filter(|value| !value.trim().is_empty())
        })
        .unwrap_or_default()
        .to_owned()
}

#[async_trait]
impl NotificationSource for ConversationNotifications {
    fn accepts(&self, event_type: &str) -> bool {
        matches!(
            event_type,
            MESSAGE_RECEIVED | CONVERSATION_ASSIGNED | CONVERSATION_TRANSFERRED
        )
    }

    async fn intents(
        &self,
        context: &NotificationSourceContext<'_>,
        event: &DomainEvent,
    ) -> Result<Vec<NotificationIntent>, AppError> {
        let first_link = event
            .payload
            .get("links")
            .and_then(Value::as_array)
            .and_then(|links| links.first())
            .cloned();
        let primary = match (&event.record, first_link) {
            (Some(record), Some(link)) => {
                link.get("record_type").and_then(Value::as_str) == Some(record.record_type.as_str())
                    && link.get("record_id").and_then(Value::as_str)
                        == Some(record.record_id.to_string().as_str())
            }
            _ => true,
        };
        if !primary {
            return Ok(Vec::new());
        }
        if event.event_type == CONVERSATION_TRANSFERRED {
            let reason = event
                .payload
                .get("reason")
                .and_then(Value::as_str)
                .map(|text| text.chars().take(200).collect::<String>());
            return Ok(event
                .payload
                .get("notify_user_ids")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(|user| payload_user(Some(user)))
                .filter(|user| context.actor != Some(user))
                .map(|user| {
                    NotificationIntent::new(
                        user,
                        TRANSFERRED,
                        title(&event.payload),
                        event_dedupe(event, TRANSFERRED),
                    )
                    .with_record(event.record.clone())
                    .with_body(reason.clone())
                    .with_link(
                        event
                            .payload
                            .get("conversation_id")
                            .and_then(Value::as_str)
                            .map(|id| format!("/messaging?conversation={id}")),
                    )
                })
                .collect());
        }
        let (kind, recipient, body) = match event.event_type.as_str() {
            MESSAGE_RECEIVED => (
                NEW_MESSAGE,
                payload_user(event.payload.get("assignee_user_id")),
                event
                    .payload
                    .get("excerpt")
                    .and_then(Value::as_str)
                    .map(|text| text.chars().take(200).collect::<String>()),
            ),
            CONVERSATION_ASSIGNED => (
                ASSIGNED,
                payload_user(event.payload.get("assignee_user_id")),
                None,
            ),
            _ => return Ok(Vec::new()),
        };
        let Some(recipient) = recipient else {
            return Ok(Vec::new());
        };
        Ok(vec![
            NotificationIntent::new(
                recipient,
                kind,
                title(&event.payload),
                event_dedupe(event, kind),
            )
            .with_record(event.record.clone())
            .with_body(body),
        ])
    }
}

pub(crate) struct ConversationNotificationTexts;

impl NotificationTexts for ConversationNotificationTexts {
    fn headline(&self, view: &NotificationView, actor: &str, locale: MailLocale) -> Option<String> {
        let en = locale == MailLocale::En;
        Some(match view.kind {
            NEW_MESSAGE if en => "New message in one of your conversations".to_owned(),
            NEW_MESSAGE => "Nova mensagem numa conversa sua".to_owned(),
            ASSIGNED if en => format!("{actor} assigned you a conversation"),
            ASSIGNED => format!("{actor} atribuiu uma conversa a você"),
            TRANSFERRED if en => format!("{actor} transferred a conversation to your team"),
            TRANSFERRED => format!("{actor} transferiu uma conversa para a sua equipe"),
            _ => return None,
        })
    }
}

use serde_json::{Value, json};

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiContextRequest, AiContextSection, AiContextSource};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};

use crate::access::{self, Reach};
use crate::store;

const MESSAGE_LIMIT: u32 = 10;
const BODY_CHARS: usize = 4_000;

pub(crate) struct LinkedConversation;

fn clip(text: &str) -> String {
    let trimmed = text.trim();
    if trimmed.chars().count() <= BODY_CHARS {
        return trimmed.to_owned();
    }
    let mut clipped: String = trimmed.chars().take(BODY_CHARS).collect();
    clipped.push('…');
    clipped
}

#[async_trait::async_trait]
impl AiContextSource for LinkedConversation {
    fn key(&self) -> &'static str {
        "messaging.conversation"
    }

    fn applies_to(&self, _record_type: &str) -> bool {
        true
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError> {
        if !request.include_personal {
            return Ok(Vec::new());
        }
        let Ok(record_type) = RecordType::parse(request.record_type) else {
            return Ok(Vec::new());
        };
        let record = RecordRef::new(record_type, request.record_id);
        let Some(conversation_id) = store::latest_linked_conversation(ctx.pool(), &record).await?
        else {
            return Ok(Vec::new());
        };
        if matches!(
            Reach::granted(ctx.scope, &crate::VIEW),
            Some(Reach::Limited { .. })
        ) && access::conversation(ctx, &crate::VIEW, conversation_id)
            .await
            .is_err()
        {
            return Ok(Vec::new());
        }
        let messages = store::recent_thread(ctx.pool(), conversation_id, MESSAGE_LIMIT).await?;
        if messages.is_empty() {
            return Ok(Vec::new());
        }
        let items: Vec<Value> = messages
            .iter()
            .map(|message| {
                json!({
                    "direction": if message.direction == "in" { "from_customer" } else { "from_team" },
                    "from": message.sender_name.clone().unwrap_or_else(|| message.sender.clone()),
                    "address": message.sender,
                    "subject": message.subject,
                    "at": message.at.to_rfc3339(),
                    "body": clip(&message.body),
                    "attachments": message.attachments,
                })
            })
            .collect();
        Ok(vec![AiContextSection::new(
            "conversation",
            json!({ "conversation_id": conversation_id, "messages": items }),
        )])
    }
}

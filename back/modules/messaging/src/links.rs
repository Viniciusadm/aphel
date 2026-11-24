use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::CONVERSATION_LINKED;
use crate::errors::conversation_not_found;
use crate::inbound::{audit_conversation, links_payload, publish_on_records};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::ConversationLinks;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef};

pub(crate) struct Links;

pub(crate) fn conversation_payload(conversation: &crate::store::StoredConversation) -> Value {
    json!({
        "conversation_id": conversation.id,
        "channel_id": conversation.channel_id,
        "peer": conversation.peer,
        "peer_name": conversation.peer_name,
        "status": conversation.status,
        "assignee_user_id": conversation.assignee_user_id,
        "links": links_payload(conversation),
    })
}

#[async_trait]
impl ConversationLinks for Links {
    async fn link(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
        record: &RecordRef,
    ) -> Result<bool, AppError> {
        let mut tx = ctx.begin().await?;
        let mut conversation = store::find_conversation_for_update(&mut tx, conversation_id)
            .await?
            .ok_or_else(conversation_not_found)?;
        if !store::add_link(&mut tx, conversation_id, record).await? {
            tx.rollback().await?;
            return Ok(false);
        }
        let old = links_payload(&conversation);
        conversation.links.push(record.clone());
        let new = links_payload(&conversation);
        let mut payload = conversation_payload(&conversation);
        payload["changes"] = json!([{ "field": "links", "old": old, "new": new }]);
        publish_on_records(
            ctx,
            &mut tx,
            ctx.scope,
            CONVERSATION_LINKED,
            &conversation,
            payload,
        )
        .await?;
        audit_conversation(
            ctx,
            &mut tx,
            ctx.scope,
            CONVERSATION_LINKED,
            &conversation,
            vec![
                FieldChange::new("links", old, new),
                FieldChange::new("conversation_id", Value::Null, json!(conversation.id)),
            ],
        )
        .await?;
        tx.commit().await?;
        Ok(true)
    }
}

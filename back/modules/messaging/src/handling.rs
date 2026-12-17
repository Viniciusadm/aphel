use async_trait::async_trait;
use chrono::{DateTime, Utc};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::inbound::{audit_conversation, publish_on_records};
use crate::store::{self, attachments};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{
    CONVERSATION_RELEASED, ConversationFile, ConversationHandling, ConversationInfo,
    ReceivedMessage, RecordReplies, SentReply, TranscriptLine,
};
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef};

const DOWNLOAD_CHECKS: u32 = 20;
const DOWNLOAD_WAIT: std::time::Duration = std::time::Duration::from_secs(3);
const MAX_TRANSCRIPT: u32 = 100;

pub(crate) struct Handling;

async fn downloaded(ctx: &Ctx<'_>, message_id: Uuid) -> Result<bool, AppError> {
    for attempt in 0..=DOWNLOAD_CHECKS {
        let pending = attachments::of_messages(ctx.pool(), &[message_id])
            .await?
            .iter()
            .any(|item| item.status == attachments::PENDING);
        if !pending {
            return Ok(true);
        }
        if attempt < DOWNLOAD_CHECKS {
            tokio::time::sleep(DOWNLOAD_WAIT).await;
        }
    }
    Ok(false)
}

async fn download(ctx: &Ctx<'_>, message_id: Uuid) -> Result<(), AppError> {
    let runtime = aphel_sdk::runtime()?;
    let full = runtime.ctx(ctx.scope).await?;
    crate::media::process(&full, message_id, false).await
}

async fn files_of(ctx: &Ctx<'_>, message_id: Uuid) -> Result<Vec<ConversationFile>, AppError> {
    if !downloaded(ctx, message_id).await?
        && let Err(error) = download(ctx, message_id).await
    {
        tracing::warn!(%error, %message_id, "could not fetch the attachments");
    }
    Ok(attachments::of_messages(ctx.pool(), &[message_id])
        .await?
        .into_iter()
        .filter(|item| item.status == attachments::STORED)
        .filter_map(|item| {
            Some(ConversationFile {
                file_id: item.file_id?,
                name: item.filename.unwrap_or_default(),
                mime_type: item.mime_type.unwrap_or_default(),
                size: item.size,
            })
        })
        .collect())
}

#[async_trait]
impl RecordReplies for Handling {
    async fn delivered_to(
        &self,
        ctx: &Ctx<'_>,
        record: &RecordRef,
        contact_id: Uuid,
        since: DateTime<Utc>,
    ) -> Result<Vec<SentReply>, AppError> {
        Ok(store::delivered_to(ctx.pool(), record, contact_id, since)
            .await?
            .into_iter()
            .map(|(body, at)| SentReply { body, at })
            .collect())
    }
}

pub(crate) async fn release(
    ctx: &Ctx<'_>,
    conversation_id: Uuid,
    handler: &str,
    resolve: bool,
) -> Result<bool, AppError> {
    let mut tx = ctx.begin().await?;
    let Some(mut conversation) =
        store::find_conversation_for_update(&mut tx, conversation_id).await?
    else {
        tx.rollback().await?;
        return Ok(false);
    };
    if conversation.handler.as_deref() != Some(handler) {
        tx.rollback().await?;
        return Ok(false);
    }
    conversation.handler = None;
    let mut changes = vec![FieldChange::new("handler", json!(handler), Value::Null)];
    if resolve && conversation.status != "resolved" {
        changes.push(FieldChange::new(
            "status",
            json!(conversation.status),
            json!("resolved"),
        ));
        conversation.status = "resolved".to_owned();
    }
    store::save_conversation(&mut tx, &conversation).await?;
    let payload = json!({
        "conversation_id": conversation.id,
        "channel_id": conversation.channel_id,
        "handler": handler,
        "resolved": resolve,
    });
    publish_on_records(
        ctx,
        &mut tx,
        ctx.scope,
        CONVERSATION_RELEASED,
        &conversation,
        payload,
    )
    .await?;
    audit_conversation(
        ctx,
        &mut tx,
        ctx.scope,
        CONVERSATION_RELEASED,
        &conversation,
        changes,
    )
    .await?;
    tx.commit().await?;
    Ok(true)
}

#[async_trait]
impl ConversationHandling for Handling {
    async fn conversation(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
    ) -> Result<Option<ConversationInfo>, AppError> {
        let Some(conversation) = store::find_conversation(ctx.pool(), conversation_id).await?
        else {
            return Ok(None);
        };
        let channel_kind = store::find_channel(ctx.pool(), conversation.channel_id)
            .await?
            .map(|channel| channel.kind.as_str().to_owned())
            .unwrap_or_default();
        Ok(Some(ConversationInfo {
            id: conversation.id,
            channel_id: conversation.channel_id,
            channel_kind,
            peer_name: conversation.peer_name,
            handler: conversation.handler,
            links: conversation.links,
        }))
    }

    async fn transcript(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
        limit: u32,
    ) -> Result<Vec<TranscriptLine>, AppError> {
        let (messages, _) = store::list_messages(
            ctx.pool(),
            conversation_id,
            u64::from(limit.clamp(1, MAX_TRANSCRIPT)),
        )
        .await?;
        Ok(messages
            .into_iter()
            .filter(|message| message.status != "failed")
            .map(|message| TranscriptLine {
                inbound: message.direction == "in",
                body: crate::text::reply_part(&message.body),
                option_id: message.option_id,
                at: message.created_at.and_utc(),
            })
            .collect())
    }

    async fn inbound_files(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
    ) -> Result<Vec<ConversationFile>, AppError> {
        match store::last_inbound_message(ctx.pool(), conversation_id).await? {
            Some(message) => files_of(ctx, message.id).await,
            None => Ok(Vec::new()),
        }
    }

    async fn latest_files(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
    ) -> Result<Vec<ConversationFile>, AppError> {
        match store::last_inbound_with_files(ctx.pool(), conversation_id).await? {
            Some(message_id) => files_of(ctx, message_id).await,
            None => Ok(Vec::new()),
        }
    }

    async fn received_since(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
        item_created_at: DateTime<Utc>,
    ) -> Result<Vec<ReceivedMessage>, AppError> {
        let (mut messages, _) =
            store::list_messages(ctx.pool(), conversation_id, u64::from(MAX_TRANSCRIPT)).await?;
        messages.retain(|message| message.direction == "in");
        let first = messages
            .iter()
            .rposition(|message| message.created_at.and_utc() <= item_created_at)
            .unwrap_or_default();
        let messages = messages.split_off(first.min(messages.len()));
        let ids: Vec<Uuid> = messages.iter().map(|message| message.id).collect();
        let files = attachments::of_messages(ctx.pool(), &ids).await?;
        Ok(messages
            .into_iter()
            .map(|message| ReceivedMessage {
                quote_line: crate::text::quote_line(&message.body),
                at: message.created_at.and_utc(),
                files: files
                    .iter()
                    .filter(|file| file.message_id == message.id)
                    .filter_map(|file| file.filename.clone())
                    .filter(|name| !name.trim().is_empty())
                    .collect(),
                body: message.body,
            })
            .collect())
    }

    async fn release(
        &self,
        ctx: &Ctx<'_>,
        conversation_id: Uuid,
        handler: &str,
        resolve: bool,
    ) -> Result<bool, AppError> {
        release(ctx, conversation_id, handler, resolve).await
    }
}

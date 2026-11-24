use serde_json::{Value, json};
use uuid::Uuid;

use crate::channels::{self, ChannelContext, InboundAttachment};
use crate::store::attachments::{self, FAILED, PENDING, REMOVED, STORED, StoredAttachment};
use crate::store::{self, StoredChannel, StoredMessage};
use crate::{settings, text};
use aphel_kernel::Ctx;
use aphel_kernel::domain::UserId;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiAudio, AiCallOptions, TRANSCRIBE_TASK};
use aphel_sdk::messaging::channel_provider;

pub(crate) const MEDIA_JOB: &str = "media";
pub(crate) const MEDIA_ATTEMPTS: u32 = 5;
pub(crate) const SETTING_TRANSCRIBE: &str = "transcribe_audio";
pub(crate) const SETTING_KEEP_AUDIO: &str = "keep_audio_after_transcription";
const TRANSCRIBED: &str = "done";
const TRANSCRIPTION_FAILED: &str = "failed";
const MAX_KINDS: [&str; 6] = ["image", "audio", "video", "document", "sticker", "voice"];

pub(crate) fn from_inbound(
    message_id: Uuid,
    items: &[InboundAttachment],
    now: chrono::NaiveDateTime,
) -> Vec<StoredAttachment> {
    items
        .iter()
        .take(10)
        .map(|item| {
            let kind = if MAX_KINDS.contains(&item.kind.as_str()) {
                item.kind.clone()
            } else {
                "document".to_owned()
            };
            StoredAttachment {
                id: Uuid::now_v7(),
                message_id,
                kind,
                mime_type: item
                    .mime_type
                    .as_deref()
                    .map(|mime| text::truncate(mime, 127)),
                filename: item
                    .filename
                    .as_deref()
                    .map(|name| text::truncate(name, 255)),
                size: None,
                file_id: item
                    .file_id
                    .as_deref()
                    .and_then(|id| Uuid::parse_str(id).ok()),
                media_ref: item
                    .media_ref
                    .as_deref()
                    .map(|value| text::truncate(value, 500)),
                status: PENDING.to_owned(),
                error: None,
                transcript: None,
                transcript_status: None,
                created_at: now,
            }
        })
        .collect()
}

fn is_audio(item: &StoredAttachment) -> bool {
    item.kind == "audio"
        || item.kind == "voice"
        || item
            .mime_type
            .as_deref()
            .is_some_and(|mime| mime.starts_with("audio/"))
}

fn extension(mime: &str) -> &'static str {
    match mime.split(';').next().unwrap_or_default().trim() {
        "audio/ogg" => "ogg",
        "audio/mpeg" => "mp3",
        "audio/mp4" | "audio/aac" => "m4a",
        "audio/wav" | "audio/x-wav" => "wav",
        "image/jpeg" => "jpg",
        "image/png" => "png",
        "image/webp" => "webp",
        "video/mp4" => "mp4",
        "application/pdf" => "pdf",
        _ => "bin",
    }
}

async fn setting(ctx: &Ctx<'_>, key: &str, default: bool) -> Result<bool, AppError> {
    Ok(settings(ctx)
        .await?
        .get(key)
        .and_then(Value::as_bool)
        .unwrap_or(default))
}

fn owner(channel: &StoredChannel) -> Result<UserId, AppError> {
    UserId::new(
        channel
            .acting_user_id
            .unwrap_or(channel.created_by)
            .to_string(),
    )
    .map_err(|_| AppError::Internal("the channel has no valid owner".to_owned()))
}

async fn fetch(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    item: &StoredAttachment,
) -> Result<(String, Option<String>, Vec<u8>), AppError> {
    if let Some(file_id) = item.file_id {
        let file = aphel_sdk::files::find(ctx.pool(), file_id)
            .await?
            .ok_or_else(|| AppError::Validation("the attached file does not exist".to_owned()))?;
        let bytes = aphel_sdk::files::read_all(&ctx.storage()?, &file.storage_key).await?;
        return Ok((file.mime_type, Some(file.original_name), bytes));
    }
    let media_ref = item
        .media_ref
        .as_deref()
        .ok_or_else(|| AppError::Validation("the attachment has no media".to_owned()))?;
    let credentials = channels::load_credentials(ctx, channel).await?;
    let context = ChannelContext {
        channel_id: channel.id,
        config: &channel.config,
        credentials: &credentials,
    };
    let media = channel_provider(channel.kind.as_str())?
        .fetch_media(ctx, &context, media_ref)
        .await
        .map_err(|error| AppError::unavailable_code(error.code, error.message))?;
    Ok((media.mime_type, media.filename, media.bytes))
}

async fn transcribe(
    ctx: &Ctx<'_>,
    message: &StoredMessage,
    mime_type: &str,
    filename: &str,
    bytes: Vec<u8>,
) -> Result<String, AppError> {
    let gateway = aphel_sdk::ai::gateway(ctx)?;
    let transcript = gateway
        .transcribe(
            ctx,
            AiCallOptions::task(TRANSCRIBE_TASK)
                .about(
                    "messaging.conversation",
                    message.conversation_id.to_string(),
                )
                .correlated(message.id.to_string()),
            AiAudio {
                bytes,
                mime_type: mime_type.to_owned(),
                file_name: filename.to_owned(),
                language: None,
            },
        )
        .await?;
    Ok(transcript.text.trim().to_owned())
}

async fn process_one(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    message: &StoredMessage,
    mut item: StoredAttachment,
) -> Result<StoredAttachment, AppError> {
    let (mime_type, filename, bytes) = fetch(ctx, channel, &item).await?;
    let mime_type = item.mime_type.clone().unwrap_or(mime_type);
    let filename = item.filename.clone().or(filename).unwrap_or_else(|| {
        format!(
            "{}-{}.{}",
            item.kind,
            message.id.simple(),
            extension(&mime_type)
        )
    });
    let audio = is_audio(&item);
    let transcribe_audio = audio
        && setting(ctx, SETTING_TRANSCRIBE, true).await?
        && aphel_sdk::ai::gateway(ctx).is_ok();
    let audio_copy = transcribe_audio.then(|| bytes.clone());
    if item.file_id.is_none() {
        let storage = ctx.storage()?;
        let file = aphel_sdk::files::put_bytes(
            &storage,
            &owner(channel)?,
            &filename,
            &mime_type,
            bytes,
            chrono::Utc::now(),
        )
        .await?;
        let mut tx = ctx.begin().await?;
        aphel_sdk::files::register(ctx.pool(), &mut tx, &file).await?;
        item.file_id = Some(file.id);
        item.size = Some(file.size);
        item.status = STORED.to_owned();
        attachments::save(&mut tx, &item).await?;
        tx.commit().await?;
    } else {
        item.size = item.size.or(Some(0));
        item.status = STORED.to_owned();
    }
    item.mime_type = Some(text::truncate(&mime_type, 127));
    item.filename = Some(text::truncate(&filename, 255));
    if let Some(audio) = audio_copy {
        match transcribe(ctx, message, &mime_type, &filename, audio).await {
            Ok(transcript) => {
                item.transcript = Some(transcript);
                item.transcript_status = Some(TRANSCRIBED.to_owned());
            }
            Err(error) => {
                item.transcript_status = Some(TRANSCRIPTION_FAILED.to_owned());
                item.error = Some(text::truncate(&format!("transcription: {error}"), 500));
            }
        }
    }
    let release = item.transcript_status.as_deref() == Some(TRANSCRIBED)
        && !setting(ctx, SETTING_KEEP_AUDIO, false).await?;
    let mut tx = ctx.begin().await?;
    let released = match (release, item.file_id) {
        (true, Some(file_id)) => {
            item.file_id = None;
            item.status = REMOVED.to_owned();
            attachments::save(&mut tx, &item).await?;
            aphel_sdk::files::release(&mut tx, &[file_id]).await?
        }
        _ => {
            attachments::save(&mut tx, &item).await?;
            Vec::new()
        }
    };
    if let Some(transcript) = item.transcript.as_deref().filter(|text| !text.is_empty())
        && message.body.trim().is_empty()
    {
        store::set_message_body(&mut tx, message.id, transcript).await?;
    }
    tx.commit().await?;
    if !released.is_empty() {
        aphel_sdk::files::delete_objects(&ctx.storage()?, &released).await;
    }
    Ok(item)
}

pub(crate) async fn process(
    ctx: &Ctx<'_>,
    message_id: Uuid,
    last_attempt: bool,
) -> Result<(), AppError> {
    let pool = ctx.pool().clone();
    let Some(message) = store::find_message(&pool, message_id).await? else {
        return Ok(());
    };
    let Some(channel) = store::find_channel(&pool, message.channel_id).await? else {
        return Ok(());
    };
    let mut retry = None;
    for item in attachments::of_messages(&pool, &[message_id]).await? {
        if item.status != PENDING {
            continue;
        }
        let failed_item = item.clone();
        if let Err(error) = process_one(ctx, &channel, &message, item).await {
            if last_attempt {
                let mut failed = failed_item;
                failed.status = FAILED.to_owned();
                failed.error = Some(text::truncate(&error.to_string(), 500));
                let mut tx = ctx.begin().await?;
                attachments::save(&mut tx, &failed).await?;
                tx.commit().await?;
            } else {
                retry = Some(error);
            }
        }
    }
    match retry {
        Some(error) => Err(error),
        None => Ok(()),
    }
}

pub(crate) fn payload(message_id: Uuid) -> Value {
    json!({ "message_id": message_id })
}

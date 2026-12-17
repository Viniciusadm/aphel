use aphel_sdk::messaging::channel_provider;
use chrono::Duration as ChronoDuration;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::actor;
use crate::channels::{self, ChannelContext, ChannelError, OutgoingMessage};
use crate::errors::{
    self, CHANNEL_INACTIVE, INVALID_REPLY, channel_not_found, conversation_not_found,
};
use crate::inbound::{audit_conversation, message_payload, preview, publish_on_records};
use crate::store::{self, StoredChannel, StoredConversation, StoredMessage};
use crate::text;
use crate::{MESSAGE_FAILED, MESSAGE_SENT, MESSAGE_STATUS_CHANGED, job_kind, user_uuid};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::messaging::{
    ChoiceOption, FamilyRules, OutgoingContent, OutgoingMedia, REPLY_NOT_EXPECTED,
    SilentConversations,
};
use aphel_sdk::platform::application::shared::{FieldChange, Job, JobContext};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const SEND_JOB: &str = "send";
pub(crate) const SEND_ATTEMPTS: u32 = 5;

pub(crate) fn reply_window_end(
    channel: &StoredChannel,
    conversation: &StoredConversation,
) -> Option<chrono::NaiveDateTime> {
    let window =
        aphel_sdk::messaging::compiled_channel_provider(channel.kind.as_str())?.reply_window()?;
    conversation
        .last_inbound_at
        .map(|at| at + ChronoDuration::seconds(window.seconds))
}

fn reply_subject(conversation: &StoredConversation) -> Option<String> {
    let subject = conversation.subject.clone()?;
    let lower = subject.to_lowercase();
    if lower.starts_with("re:") {
        Some(subject)
    } else {
        Some(text::truncate(&format!("Re: {subject}"), 500))
    }
}

fn invalid(field: &str, message: impl Into<String>) -> AppError {
    AppError::invalid_fields_code(
        INVALID_REPLY,
        "invalid message",
        vec![FieldViolation::new(field, message)],
    )
}

async fn check_content(
    ctx: &Ctx<'_>,
    rules: Option<FamilyRules>,
    content: &OutgoingContent,
    body: &str,
) -> Result<(), AppError> {
    let needs_body = !matches!(
        content,
        OutgoingContent::Media { .. } | OutgoingContent::Template { .. }
    );
    if needs_body && body.is_empty() {
        return Err(invalid("body", "escreva a mensagem"));
    }
    if matches!(content, OutgoingContent::Text) {
        return Ok(());
    }
    let Some(rules) = rules else {
        return Err(invalid("content", "este canal só envia texto"));
    };
    match content {
        OutgoingContent::Text => {}
        OutgoingContent::Media { kind, file_id, .. } => {
            if !rules.media || !["image", "audio", "video", "document"].contains(&kind.as_str()) {
                return Err(invalid(
                    "content.kind",
                    "tipo de mídia não aceito pelo canal",
                ));
            }
            if !file_exists(ctx, file_id).await? {
                return Err(invalid("content.file_id", "arquivo não encontrado"));
            }
        }
        OutgoingContent::Buttons { options } => {
            if options.is_empty() || options.len() > rules.max_buttons {
                return Err(invalid(
                    "content.options",
                    format!("use de 1 a {} botões", rules.max_buttons),
                ));
            }
            check_options(options, rules.max_button_title)?;
        }
        OutgoingContent::List { button, sections } => {
            let options: Vec<ChoiceOption> = sections
                .iter()
                .flat_map(|section| section.options.iter().cloned())
                .collect();
            if button.trim().is_empty() || button.chars().count() > rules.max_button_title {
                return Err(invalid(
                    "content.button",
                    "informe o texto do botão da lista",
                ));
            }
            if options.is_empty() || options.len() > rules.max_list_options {
                return Err(invalid(
                    "content.sections",
                    format!("use de 1 a {} opções", rules.max_list_options),
                ));
            }
            check_options(&options, 24)?;
        }
        OutgoingContent::Template {
            name,
            language,
            header,
            ..
        } => {
            if !rules.templates {
                return Err(invalid("content", "este canal não usa modelos"));
            }
            if name.trim().is_empty() || language.trim().is_empty() {
                return Err(invalid("content.name", "informe o modelo e o idioma"));
            }
            if let Some(header) = header {
                if !rules.media || !["image", "video", "document"].contains(&header.kind.as_str()) {
                    return Err(invalid(
                        "content.header.kind",
                        "tipo de cabeçalho não aceito pelo canal",
                    ));
                }
                if !file_exists(ctx, &header.file_id).await? {
                    return Err(invalid("content.header.file_id", "arquivo não encontrado"));
                }
            }
        }
    }
    Ok(())
}

async fn file_exists(ctx: &Ctx<'_>, file_id: &str) -> Result<bool, AppError> {
    Ok(match Uuid::parse_str(file_id) {
        Ok(id) => aphel_sdk::files::find(ctx.pool(), id).await?.is_some(),
        Err(_) => false,
    })
}

fn check_options(options: &[ChoiceOption], max_title: usize) -> Result<(), AppError> {
    let mut seen = std::collections::HashSet::new();
    for option in options {
        let title = option.title.trim();
        if option.id.trim().is_empty() || !seen.insert(option.id.trim().to_owned()) {
            return Err(invalid(
                "content.options",
                "cada opção precisa de um id único",
            ));
        }
        if title.is_empty() || title.chars().count() > max_title {
            return Err(invalid(
                "content.options",
                format!("o texto de cada opção pode ter até {max_title} caracteres"),
            ));
        }
    }
    Ok(())
}

pub(crate) struct Draft {
    body: String,
    content: OutgoingContent,
}

pub(crate) async fn check_draft(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    conversation: Option<&StoredConversation>,
    body: &str,
    content: OutgoingContent,
) -> Result<Draft, AppError> {
    if !channel.is_active {
        return Err(AppError::conflict_code(
            CHANNEL_INACTIVE,
            "the channel of this conversation is inactive",
        ));
    }
    let body = text::clean_body(body);
    let provider = channel_provider(channel.kind.as_str())?;
    let max = provider.max_body_chars();
    check_content(ctx, provider.rules(), &content, &body).await?;
    if body.chars().count() > max {
        return Err(AppError::invalid_fields_code(
            INVALID_REPLY,
            "the message is too long",
            vec![FieldViolation::new(
                "body",
                format!("a mensagem pode ter até {max} caracteres"),
            )],
        ));
    }
    if let Some(window) = provider.reply_window()
        && !matches!(content, OutgoingContent::Template { .. })
        && conversation
            .and_then(|conversation| reply_window_end(channel, conversation))
            .is_none_or(|end| end < text::now())
    {
        return Err(AppError::validation_code(window.code, window.message));
    }
    Ok(Draft { body, content })
}

pub(crate) async fn queue_reply(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    conversation_id: Uuid,
    body: &str,
    content: OutgoingContent,
) -> Result<(StoredChannel, StoredConversation, StoredMessage), AppError> {
    let pool = ctx.pool().clone();
    let conversation = store::find_conversation(&pool, conversation_id)
        .await?
        .ok_or_else(conversation_not_found)?;
    let channel = store::find_channel(&pool, conversation.channel_id)
        .await?
        .ok_or_else(channel_not_found)?;
    let draft = check_draft(ctx, &channel, Some(&conversation), body, content).await?;
    let mut tx = ctx.begin().await?;
    let mut conversation = store::find_conversation_for_update(&mut tx, conversation_id)
        .await?
        .ok_or_else(conversation_not_found)?;
    let message = queue_in(ctx, &mut tx, scope, &channel, &mut conversation, draft).await?;
    tx.commit().await?;
    Ok((channel, conversation, message))
}

async fn refuse_unexpected(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    conversation_id: Uuid,
) -> Result<(), AppError> {
    if !scope.is_system() && scope.automation_id().is_none() && scope.service().is_none() {
        return Ok(());
    }
    for source in ctx.app().contributions::<dyn SilentConversations>() {
        if source.silent(ctx, conversation_id).await? {
            return Err(AppError::conflict_code(
                REPLY_NOT_EXPECTED,
                "the sender of this notice expects no reply; only a person can write in this conversation",
            ));
        }
    }
    Ok(())
}

pub(crate) async fn queue_in(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    scope: &AccessScope,
    channel: &StoredChannel,
    conversation: &mut StoredConversation,
    draft: Draft,
) -> Result<StoredMessage, AppError> {
    let Draft { body, content } = draft;
    refuse_unexpected(ctx, scope, conversation.id).await?;
    let now = text::now();
    let message = StoredMessage {
        id: Uuid::now_v7(),
        conversation_id: conversation.id,
        channel_id: channel.id,
        direction: "out".to_owned(),
        external_id: None,
        sender: channel.address(),
        sender_name: None,
        subject: if channel_provider(channel.kind.as_str())?.uses_references() {
            reply_subject(conversation)
        } else {
            None
        },
        body: if body.is_empty() {
            content_preview(&content)
        } else {
            body
        },
        message_type: content.kind().to_owned(),
        content: (!matches!(content, OutgoingContent::Text))
            .then(|| serde_json::to_value(&content).unwrap_or(Value::Null)),
        option_id: None,
        status: "queued".to_owned(),
        error_code: None,
        error_message: None,
        in_reply_to: None,
        thread_references: None,
        sent_by_user_id: if scope.is_system() || scope.automation_id().is_some() {
            None
        } else {
            Some(user_uuid(scope)?)
        },
        sent_by_service: scope.service().map(|(kind, _)| kind.to_owned()),
        provider_timestamp: None,
        sent_at: None,
        delivered_at: None,
        read_at: None,
        html_designed: None,
        created_at: now,
    };
    store::insert_message(tx, &message).await?;
    conversation.last_message_at = now;
    conversation.last_message_preview = preview(&message);
    conversation.last_message_direction = Some("out".to_owned());
    conversation.unread_count = 0;
    store::save_conversation(tx, conversation).await?;
    ctx.jobs()
        .enqueue(
            tx,
            Job::new(job_kind(SEND_JOB), json!({ "message_id": message.id }))
                .with_max_attempts(SEND_ATTEMPTS),
        )
        .await?;
    publish_on_records(
        ctx,
        tx,
        scope,
        MESSAGE_SENT,
        conversation,
        message_payload(channel, conversation, &message),
    )
    .await?;
    audit_conversation(
        ctx,
        tx,
        scope,
        MESSAGE_SENT,
        conversation,
        vec![
            FieldChange::new("conversation_id", Value::Null, json!(conversation.id)),
            FieldChange::new("message_id", Value::Null, json!(message.id)),
            FieldChange::new("channel_id", Value::Null, json!(channel.id)),
        ],
    )
    .await?;
    Ok(message)
}

pub(crate) async fn window_open(ctx: &Ctx<'_>, conversation_id: Uuid) -> Result<bool, AppError> {
    let pool = ctx.pool().clone();
    let conversation = store::find_conversation(&pool, conversation_id)
        .await?
        .ok_or_else(conversation_not_found)?;
    let channel = store::find_channel(&pool, conversation.channel_id)
        .await?
        .ok_or_else(channel_not_found)?;
    let Ok(provider) = channel_provider(channel.kind.as_str()) else {
        return Ok(false);
    };
    Ok(provider.reply_window().is_none()
        || reply_window_end(&channel, &conversation).is_some_and(|end| end >= text::now()))
}

const MEDIA_LINK_TTL: std::time::Duration = std::time::Duration::from_secs(60 * 60);

fn content_preview(content: &OutgoingContent) -> String {
    match content {
        OutgoingContent::Media { filename, kind, .. } => {
            format!("[{}] {}", kind, filename.clone().unwrap_or_default())
                .trim()
                .to_owned()
        }
        OutgoingContent::Template { name, .. } => format!("[modelo] {name}"),
        _ => String::new(),
    }
}

fn email_domain(address: &str) -> String {
    address
        .split_once('@')
        .map(|(_, domain)| domain.to_owned())
        .unwrap_or_else(|| "aphel.local".to_owned())
}

async fn outgoing(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    conversation: &StoredConversation,
    message: &StoredMessage,
) -> Result<OutgoingMessage, AppError> {
    let mut outgoing = OutgoingMessage {
        to: conversation.peer.clone(),
        to_name: conversation.peer_name.clone(),
        body: message.body.clone(),
        subject: message.subject.clone(),
        message_id: format!(
            "{}@{}",
            message.id.simple(),
            email_domain(&channel.address())
        ),
        in_reply_to: None,
        references: Vec::new(),
        content: message
            .content
            .clone()
            .and_then(|content| serde_json::from_value(content).ok())
            .unwrap_or_default(),
        media: None,
    };
    let attached = match &outgoing.content {
        OutgoingContent::Media {
            kind,
            file_id,
            filename,
        } => Some((kind.clone(), file_id.clone(), filename.clone())),
        OutgoingContent::Template {
            header: Some(header),
            ..
        } => Some((
            header.kind.clone(),
            header.file_id.clone(),
            header.filename.clone(),
        )),
        _ => None,
    };
    if let Some((kind, file_id, filename)) = attached
        && let Ok(id) = Uuid::parse_str(&file_id)
        && let Some(file) = aphel_sdk::files::find(ctx.pool(), id).await?
    {
        outgoing.media = Some(OutgoingMedia {
            kind,
            filename: filename.unwrap_or_else(|| file.original_name.clone()),
            mime_type: file.mime_type.clone(),
            bytes: aphel_sdk::files::read_all(&ctx.storage()?, &file.storage_key).await?,
            url: aphel_sdk::runtime()
                .unwrap_or_else(|_| ctx.runtime())
                .public_file_url(&file, MEDIA_LINK_TTL)
                .await
                .inspect_err(|error| tracing::warn!(%error, "no public link for outgoing media"))
                .ok(),
        });
    }
    if channel_provider(channel.kind.as_str())?.uses_references()
        && let Some(last) = store::last_inbound_message(ctx.pool(), conversation.id).await?
        && let Some(id) = last.external_id.filter(|id| !id.starts_with("imap-"))
    {
        let mut references: Vec<String> = last
            .thread_references
            .as_deref()
            .unwrap_or_default()
            .split_whitespace()
            .map(str::to_owned)
            .collect();
        references.push(id.clone());
        let skip = references.len().saturating_sub(20);
        outgoing.references = references.into_iter().skip(skip).collect();
        outgoing.in_reply_to = Some(id);
    }
    Ok(outgoing)
}

async fn fail(
    ctx: &Ctx<'_>,
    scope: Option<&AccessScope>,
    channel: &StoredChannel,
    conversation: &StoredConversation,
    message: &StoredMessage,
    error: &ChannelError,
) -> Result<(), AppError> {
    let mut tx = ctx.begin().await?;
    store::mark_message_failed(&mut tx, message, error.code, &error.message).await?;
    if let Some(scope) = scope {
        let failed = StoredMessage {
            status: "failed".to_owned(),
            ..message.clone()
        };
        let mut payload = message_payload(channel, conversation, &failed);
        if let Value::Object(map) = &mut payload {
            map.insert("error_code".to_owned(), json!(error.code));
        }
        publish_on_records(ctx, &mut tx, scope, MESSAGE_FAILED, conversation, payload).await?;
        audit_conversation(
            ctx,
            &mut tx,
            scope,
            MESSAGE_FAILED,
            conversation,
            vec![
                FieldChange::new("message_id", Value::Null, json!(message.id)),
                FieldChange::new("error_code", Value::Null, json!(error.code)),
            ],
        )
        .await?;
    }
    Ok(tx.commit().await?)
}

pub(crate) async fn deliver(
    ctx: &Ctx<'_>,
    job: &JobContext,
    message_id: Uuid,
) -> Result<(), AppError> {
    let pool = ctx.pool().clone();
    let Some(message) = store::find_message(&pool, message_id).await? else {
        return Ok(());
    };
    if !store::claim_message_for_sending(&pool, message_id).await? {
        return Ok(());
    }
    let Some(conversation) = store::find_conversation(&pool, message.conversation_id).await? else {
        return Ok(());
    };
    let Some(channel) = store::find_channel(&pool, message.channel_id).await? else {
        return Ok(());
    };
    let scope = actor::user_scope_or_actor(ctx, &channel, message.sent_by_user_id).await?;
    let Some(scope) = scope else {
        let error = ChannelError::permanent(
            errors::ACTING_USER_UNAVAILABLE,
            "nobody can send through this channel anymore",
        );
        return fail(ctx, None, &channel, &conversation, &message, &error).await;
    };
    if !channel.is_active {
        let error = ChannelError::permanent(CHANNEL_INACTIVE, "the channel is inactive");
        return fail(ctx, Some(&scope), &channel, &conversation, &message, &error).await;
    }
    let credentials = channels::load_credentials(ctx, &channel).await?;
    let outgoing = outgoing(ctx, &channel, &conversation, &message).await?;
    let context = ChannelContext {
        channel_id: channel.id,
        config: &channel.config,
        credentials: &credentials,
    };
    match channel_provider(channel.kind.as_str())?
        .send(&ctx.with_scope(&scope), &context, &outgoing)
        .await
    {
        Ok(sent) => {
            let references = (!outgoing.references.is_empty())
                .then(|| text::truncate(&outgoing.references.join(" "), 8000));
            let external_id = text::truncate(&sent.external_id, 255);
            let mut tx = ctx.begin().await?;
            store::mark_message_sent(
                &mut tx,
                &message,
                &external_id,
                outgoing.in_reply_to.as_deref(),
                references.as_deref(),
            )
            .await?;
            let delivered = StoredMessage {
                status: "sent".to_owned(),
                external_id: Some(external_id),
                ..message.clone()
            };
            publish_on_records(
                ctx,
                &mut tx,
                &scope,
                MESSAGE_STATUS_CHANGED,
                &conversation,
                message_payload(&channel, &conversation, &delivered),
            )
            .await?;
            Ok(tx.commit().await?)
        }
        Err(error) if error.permanent || job.attempt >= job.max_attempts => {
            fail(ctx, Some(&scope), &channel, &conversation, &message, &error).await
        }
        Err(error) => {
            store::record_message_attempt(&pool, &message, error.code, &error.message).await?;
            Err(AppError::unavailable_code(error.code, error.message))
        }
    }
}

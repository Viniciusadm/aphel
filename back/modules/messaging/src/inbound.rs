use aphel_contract_crm::{CrmPermissions, CrmRecordTypes};
use chrono::DateTime;
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::actor;
use crate::channels::{ChannelKind, InboundMessage};
use crate::store::{self, StoredChannel, StoredConversation, StoredMessage};
use crate::text::{self, EXCERPT_CHARS, PREVIEW_CHARS};
use crate::{MESSAGE_RECEIVED, error_code};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::records::RecordCtx;
use aphel_sdk::platform::application::shared::{
    Actor, AuditEntry, DomainEvent, FieldChange, RecordRef, RecordType,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{AccessScope, Permission};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum IngestOutcome {
    Stored {
        conversation_id: Uuid,
        message_id: Uuid,
    },
    Duplicate,
}

pub(crate) fn message_payload(
    channel: &StoredChannel,
    conversation: &StoredConversation,
    message: &StoredMessage,
) -> Value {
    json!({
        "conversation_id": conversation.id,
        "message_id": message.id,
        "channel_id": channel.id,
        "channel_kind": channel.kind.as_str(),
        "channel_name": channel.name,
        "direction": message.direction,
        "peer": conversation.peer,
        "peer_name": conversation.peer_name,
        "subject": message.subject,
        "excerpt": text::truncate(&text::reply_part(&message.body), EXCERPT_CHARS),
        "message_type": message.message_type,
        "automatic": aphel_sdk::messaging::is_automatic_message(&message.message_type),
        "status": message.status,
        "sent_by_user_id": message.sent_by_user_id,
        "sent_by_service": message.sent_by_service,
        "option_id": message.option_id,
        "assignee_user_id": conversation.assignee_user_id,
        "links": links_payload(conversation),
    })
}

pub(crate) fn links_payload(conversation: &StoredConversation) -> Value {
    json!(
        conversation
            .links
            .iter()
            .map(|record| json!({
                "record_type": record.record_type.as_str(),
                "record_id": record.record_id,
            }))
            .collect::<Vec<_>>()
    )
}

pub(crate) fn linked_records(conversation: &StoredConversation) -> Vec<RecordRef> {
    conversation.links.clone()
}

pub(crate) fn linked_contact(conversation: &StoredConversation) -> Option<Uuid> {
    conversation
        .links
        .iter()
        .find(|record| record.record_type == RecordType::CONTACT)
        .map(|record| record.record_id)
}

pub(crate) async fn publish_on_records(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    scope: &AccessScope,
    event_type: &str,
    conversation: &StoredConversation,
    payload: Value,
) -> Result<(), AppError> {
    let actor = Actor::from_scope(scope);
    let now = text::now().and_utc();
    let records = linked_records(conversation);
    if records.is_empty() {
        return ctx
            .events()
            .publish(
                tx,
                DomainEvent::new(actor, event_type, now).with_payload(payload),
            )
            .await;
    }
    for record in records {
        ctx.events()
            .publish(
                tx,
                DomainEvent::new(actor.clone(), event_type, now)
                    .with_record(record)
                    .with_payload(payload.clone()),
            )
            .await?;
    }
    Ok(())
}

pub(crate) async fn audit_conversation(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    scope: &AccessScope,
    event_type: &str,
    conversation: &StoredConversation,
    changes: Vec<FieldChange>,
) -> Result<(), AppError> {
    let mut entry = AuditEntry::new(Actor::from_scope(scope), event_type, text::now().and_utc())
        .with_changes(changes);
    if let Some(record) = linked_records(conversation).into_iter().next() {
        entry = entry.with_record(record);
    }
    ctx.audit().record(tx, entry).await
}

pub(crate) fn preview(message: &StoredMessage) -> Option<String> {
    let base = if message.body.trim().is_empty() {
        message.subject.clone().unwrap_or_default()
    } else {
        text::reply_part(&message.body)
    };
    let preview = text::single_line(&base, PREVIEW_CHARS);
    (!preview.is_empty()).then_some(preview)
}

pub(crate) async fn contact_by_peer(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    kind: ChannelKind,
    peer: &str,
) -> Option<Uuid> {
    use aphel_sdk::party::ContactPointKind;
    use aphel_sdk::party::directory::{PartyLookup, PartyQuery, find_party};
    let provider = aphel_sdk::messaging::channel_provider(kind.as_str()).ok()?;
    let lookup = match provider.contact_kind() {
        ContactPointKind::Email => PartyLookup::Email(vec![peer.to_owned()]),
        ContactPointKind::Phone => PartyLookup::Phone(vec![peer.to_owned()]),
        ContactPointKind::Web => return None,
    };
    find_party(
        &ctx.with_scope(scope),
        &PartyQuery::new(lookup).of_type(RecordType::CONTACT),
    )
    .await
    .ok()
    .flatten()
    .map(|record| record.record_id)
}

async fn create_contact(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    values: Map<String, Value>,
) -> Result<Uuid, AppError> {
    let state = ctx.runtime();
    let created = ctx
        .registry()
        .handler(RecordType::CONTACT.as_str())?
        .create(
            &RecordCtx::from_runtime(scope, &state),
            Value::Object(values),
        )
        .await?;
    created
        .get("id")
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok())
        .ok_or_else(|| AppError::Internal("the created contact has no id".to_owned()))
}

async fn resolve_contact(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    channel: &StoredChannel,
    message: &InboundMessage,
) -> Result<Option<Uuid>, AppError> {
    let keys: Vec<String> = match ctx.field_set(scope, RecordType::CONTACT.as_str()).await {
        Ok(fields) => fields
            .active()
            .map(|field| field.key().to_owned())
            .collect(),
        Err(_) => Vec::new(),
    };
    if let Some(id) = contact_by_peer(ctx, scope, channel.kind.clone(), &message.from).await {
        return Ok(Some(id));
    }
    if !actor::creates_unknown_contacts(ctx).await?
        || scope.scope_for(&Permission::CONTACTS_CREATE).is_none()
    {
        return Ok(None);
    }
    let display = message
        .from_name
        .clone()
        .filter(|name| !name.trim().is_empty())
        .unwrap_or_else(|| message.from.clone());
    let (first_name, last_name) = text::split_name(&display);
    let mut values = Map::new();
    values.insert(
        "first_name".to_owned(),
        Value::String(text::truncate(&first_name, 140)),
    );
    if let Some(last_name) = last_name {
        values.insert(
            "last_name".to_owned(),
            Value::String(text::truncate(&last_name, 140)),
        );
    }
    use aphel_sdk::party::PartyTraits;
    let provider = aphel_sdk::messaging::channel_provider(channel.kind.as_str())?;
    let mapping = ctx
        .registry()
        .get(&RecordType::CONTACT)
        .and_then(|entity| entity.capabilities.contact_points());
    let target = mapping.as_ref().and_then(|mapping| {
        mapping
            .fields(provider.contact_kind())
            .find(|key| keys.iter().any(|field| field == key))
    });
    if let Some(target) = target {
        values.insert(target.to_owned(), Value::String(message.from.clone()));
    }
    match create_contact(ctx, scope, values).await {
        Ok(id) => Ok(Some(id)),
        Err(error) => {
            store::record_channel_error(
                ctx.pool(),
                channel,
                &text::truncate(&format!("contact not created: {}", error_code(&error)), 500),
            )
            .await?;
            Ok(None)
        }
    }
}

async fn existing_conversation(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    message: &InboundMessage,
) -> Result<Option<StoredConversation>, AppError> {
    let pool = ctx.pool().clone();
    if !aphel_sdk::messaging::channel_provider(channel.kind.as_str())?.uses_references() {
        store::latest_conversation_with_peer(&pool, channel.id, &message.from).await
    } else {
        let ids: Vec<String> = message
            .in_reply_to
            .iter()
            .chain(message.references.iter())
            .cloned()
            .collect();
        match store::conversation_by_message_ids(&pool, channel.id, &ids).await? {
            Some(id) => store::find_conversation(&pool, id).await,
            None => Ok(None),
        }
    }
}

async fn route(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    existing: Option<&StoredConversation>,
    contact_id: Option<Uuid>,
) -> Result<Option<String>, AppError> {
    let mut links: Vec<RecordRef> = existing
        .map(|found| found.links.clone())
        .unwrap_or_default();
    if let Some(contact_id) = contact_id
        && !links
            .iter()
            .any(|link| link.record_type == RecordType::CONTACT)
    {
        links.push(RecordRef::new(RecordType::CONTACT, contact_id));
    }
    let request = aphel_sdk::messaging::RoutingRequest {
        conversation_id: existing.map_or_else(Uuid::nil, |found| found.id),
        channel_id: channel.id,
        channel_kind: channel.kind.as_str(),
        links: &links,
        reopened: existing.is_some(),
        new_conversation: existing.is_none(),
    };
    for router in aphel_sdk::messaging::conversation_routers(ctx) {
        match router.claims(ctx, &request).await {
            Ok(true) => return Ok(Some(router.key().to_owned())),
            Ok(false) => {}
            Err(error) => {
                tracing::warn!(router = router.key(), %error, "conversation router failed, leaving the conversation to people");
            }
        }
    }
    Ok(None)
}

fn older_than_channel(channel: &StoredChannel, message: &InboundMessage) -> bool {
    message
        .sent_at
        .and_then(|sent_at| DateTime::from_timestamp(sent_at, 0))
        .is_some_and(|sent_at| sent_at.naive_utc() < channel.created_at)
}

async fn complete_attachments(
    ctx: &Ctx<'_>,
    message_id: Uuid,
    items: &[aphel_sdk::messaging::InboundAttachment],
) -> Result<(), AppError> {
    if items.is_empty() {
        return Ok(());
    }
    let known: std::collections::HashSet<String> =
        crate::store::attachments::of_messages(ctx.pool(), &[message_id])
            .await?
            .into_iter()
            .filter_map(|item| item.media_ref)
            .collect();
    let missing: Vec<_> = items
        .iter()
        .filter(|item| {
            item.media_ref
                .as_ref()
                .is_some_and(|media_ref| !known.contains(media_ref))
        })
        .cloned()
        .collect();
    if missing.is_empty() {
        return Ok(());
    }
    let attachments = crate::media::from_inbound(message_id, &missing, text::now());
    let mut tx = ctx.begin().await?;
    for attachment in &attachments {
        crate::store::attachments::insert(&mut tx, attachment).await?;
    }
    ctx.jobs()
        .enqueue(
            &mut tx,
            aphel_sdk::platform::application::shared::Job::new(
                crate::job_kind(crate::media::MEDIA_JOB),
                crate::media::payload(message_id),
            )
            .with_max_attempts(crate::media::MEDIA_ATTEMPTS),
        )
        .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn refresh(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    message: &InboundMessage,
) -> Result<bool, AppError> {
    match store::inbound_message_id(ctx.pool(), channel.id, &message.external_id).await? {
        Some(stored) => refresh_text(ctx, stored, message).await,
        None => Ok(false),
    }
}

async fn refresh_text(
    ctx: &Ctx<'_>,
    message_id: Uuid,
    message: &InboundMessage,
) -> Result<bool, AppError> {
    if message.html.is_none() && message.body.is_empty() {
        return Ok(false);
    }
    let Some(stored) = store::find_message(ctx.pool(), message_id).await? else {
        return Ok(false);
    };
    if stored.html_designed.is_some() == message.html.is_some() && stored.body == message.body {
        return Ok(false);
    }
    let refreshed = StoredMessage {
        body: message.body.clone(),
        ..stored.clone()
    };
    let mut tx = ctx.begin().await?;
    if let Some(html) = &message.html {
        store::save_html(&mut tx, message_id, html).await?;
    }
    store::refresh_body(
        &mut tx,
        &stored,
        &refreshed.body,
        preview(&stored).as_deref(),
        preview(&refreshed).as_deref(),
    )
    .await?;
    tx.commit().await?;
    Ok(true)
}

pub(crate) async fn ingest(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    message: InboundMessage,
) -> Result<IngestOutcome, AppError> {
    let pool = ctx.pool().clone();
    if store::message_exists(&pool, channel.id, &message.external_id).await? {
        if let Some(stored) =
            store::inbound_message_id(&pool, channel.id, &message.external_id).await?
        {
            complete_attachments(ctx, stored, &message.attachments).await?;
            refresh_text(ctx, stored, &message).await?;
        }
        return Ok(IngestOutcome::Duplicate);
    }
    if older_than_channel(channel, &message) {
        return Ok(IngestOutcome::Duplicate);
    }
    let mut guard = ctx.begin().await?;
    store::lock_channel(&mut guard, channel.id).await?;
    if store::message_exists(&pool, channel.id, &message.external_id).await? {
        return Ok(IngestOutcome::Duplicate);
    }
    let actor = actor::acting_scope(ctx, channel).await?;
    if actor.is_none() {
        store::record_channel_error(
            &pool,
            channel,
            "no active member can act for this channel; messages are stored without contact, events or audit",
        )
        .await?;
    }
    let blocked = aphel_sdk::messaging::sender_rules(ctx)
        .await
        .blocks(&message.from);
    let existing = existing_conversation(ctx, channel, &message).await?;
    let contact_id = match existing.as_ref().and_then(linked_contact) {
        Some(id) => Some(id),
        None => match &actor {
            Some(scope) if !blocked => resolve_contact(ctx, scope, channel, &message).await?,
            _ => None,
        },
    };
    let now = text::now();
    let stored = StoredMessage {
        id: Uuid::now_v7(),
        conversation_id: Uuid::nil(),
        channel_id: channel.id,
        direction: "in".to_owned(),
        external_id: Some(message.external_id.clone()),
        sender: message.from.clone(),
        sender_name: message.from_name.clone(),
        subject: message.subject.clone(),
        body: message.body.clone(),
        message_type: message.message_type.clone(),
        content: None,
        option_id: message.option_id.clone(),
        status: "received".to_owned(),
        error_code: None,
        error_message: None,
        in_reply_to: message.in_reply_to.clone(),
        thread_references: (!message.references.is_empty())
            .then(|| text::truncate(&message.references.join(" "), 8000)),
        sent_by_user_id: None,
        sent_by_service: None,
        provider_timestamp: message
            .sent_at
            .and_then(|seconds| DateTime::from_timestamp(seconds, 0))
            .map(|value| value.naive_utc()),
        sent_at: None,
        delivered_at: None,
        read_at: None,
        html_designed: message.html.as_ref().map(|html| html.designed),
        created_at: now,
    };
    let preview = preview(&stored);
    let handler = match &existing {
        _ if blocked => None,
        Some(found) if found.handler.is_some() => None,
        Some(found) if found.status != "resolved" || found.assignee_user_id.is_some() => None,
        _ if aphel_sdk::messaging::is_automatic_message(&message.message_type) => None,
        _ => route(ctx, channel, existing.as_ref(), contact_id).await?,
    };
    let mut tx = ctx.begin().await?;
    let locked = match &existing {
        Some(found) => store::find_conversation_for_update(&mut tx, found.id).await?,
        None => None,
    };
    let reopened;
    let conversation = match locked {
        Some(mut conversation) => {
            reopened = conversation.status == "resolved";
            if reopened {
                conversation.status = "open".to_owned();
            }
            if handler.is_some() {
                conversation.handler.clone_from(&handler);
            }
            conversation.unread_count = conversation.unread_count.saturating_add(1);
            conversation.last_message_at = now;
            conversation.last_inbound_at = Some(now);
            conversation.last_message_preview = preview;
            conversation.last_message_direction = Some("in".to_owned());
            if linked_contact(&conversation).is_none()
                && let Some(contact_id) = contact_id
            {
                let contact = RecordRef::new(RecordType::CONTACT, contact_id);
                store::add_link(&mut tx, conversation.id, &contact).await?;
                conversation.links.push(contact);
            }
            if message.from_name.is_some() {
                conversation.peer_name = message.from_name.clone();
            }
            if conversation.subject.is_none() {
                conversation.subject = message.subject.clone();
            }
            store::save_conversation(&mut tx, &conversation).await?;
            conversation
        }
        None => {
            reopened = false;
            let conversation = StoredConversation {
                id: Uuid::now_v7(),
                channel_id: channel.id,
                peer: message.from.clone(),
                peer_name: message.from_name.clone(),
                subject: message.subject.clone(),
                links: contact_id
                    .map(|id| RecordRef::new(RecordType::CONTACT, id))
                    .into_iter()
                    .collect(),
                status: "open".to_owned(),
                assignee_user_id: None,
                handler: handler.clone(),
                unread_count: 1,
                last_message_at: now,
                last_inbound_at: Some(now),
                last_message_preview: preview,
                last_message_direction: Some("in".to_owned()),
                created_at: now,
            };
            store::insert_conversation(&mut tx, &conversation).await?;
            conversation
        }
    };
    let stored = StoredMessage {
        conversation_id: conversation.id,
        ..stored
    };
    if !store::insert_message(&mut tx, &stored).await? {
        tx.rollback().await?;
        return Ok(IngestOutcome::Duplicate);
    }
    if let Some(html) = &message.html {
        store::save_html(&mut tx, stored.id, html).await?;
    }
    let attachments = crate::media::from_inbound(stored.id, &message.attachments, now);
    for attachment in &attachments {
        crate::store::attachments::insert(&mut tx, attachment).await?;
    }
    if !attachments.is_empty() && !blocked {
        ctx.jobs()
            .enqueue(
                &mut tx,
                aphel_sdk::platform::application::shared::Job::new(
                    crate::job_kind(crate::media::MEDIA_JOB),
                    crate::media::payload(stored.id),
                )
                .with_max_attempts(crate::media::MEDIA_ATTEMPTS),
            )
            .await?;
    }
    if let Some(scope) = actor.as_ref().filter(|_| !blocked) {
        let mut payload = message_payload(channel, &conversation, &stored);
        if let Value::Object(map) = &mut payload {
            map.insert("reopened".to_owned(), json!(reopened));
            map.insert(
                "reply_to_unknown".to_owned(),
                json!(message.in_reply_to.is_some() && existing.is_none()),
            );
            map.insert(
                aphel_sdk::messaging::HANDLER_KEY.to_owned(),
                json!(conversation.handler),
            );
        }
        publish_on_records(
            ctx,
            &mut tx,
            scope,
            MESSAGE_RECEIVED,
            &conversation,
            payload,
        )
        .await?;
        audit_conversation(
            ctx,
            &mut tx,
            scope,
            MESSAGE_RECEIVED,
            &conversation,
            vec![
                FieldChange::new("conversation_id", Value::Null, json!(conversation.id)),
                FieldChange::new("message_id", Value::Null, json!(stored.id)),
                FieldChange::new("channel_id", Value::Null, json!(channel.id)),
            ],
        )
        .await?;
    }
    tx.commit().await?;
    guard.commit().await?;
    Ok(IngestOutcome::Stored {
        conversation_id: conversation.id,
        message_id: stored.id,
    })
}

use aphel_sdk::platform::application::fields::CustomFieldPorts;
use std::collections::{HashMap, HashSet};

use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde_json::{Value, json};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope, Page, PageMeta};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::AccessScope;

use crate::access::{self, Reach};
use crate::actor::scope_for_user;
use crate::errors::{
    ATTACHMENT_NOT_FOUND, INVALID_ASSIGNEE, INVALID_QUERY, RECORD_NOT_ACCESSIBLE,
    conversation_not_found,
};
use crate::inbound::{audit_conversation, links_payload, publish_on_records};
use crate::model::{
    AssignRequest, AttachmentItem, ConversationChannel, ConversationDetail, ConversationStatus,
    ConversationSummary, FormattedMessage, HtmlView, LinkRequest, LinkedRecord, MessageItem,
    ReceivingMailbox, ReplyRequest, StatusRequest,
};
use crate::sending::{self, reply_window_end};
use crate::store::{
    self, AssigneeFilter, ConversationFilter, StoredChannel, StoredConversation, StoredMessage,
};
use crate::text::{self, timestamp};
use crate::{
    CONVERSATION_ASSIGNED, CONVERSATION_LINKED, CONVERSATION_STATUS_CHANGED, REPLY, TAG, VIEW, can,
    user_uuid,
};

const DEFAULT_PER_PAGE: u32 = 25;
const MAX_PER_PAGE: u32 = 100;
const MESSAGE_LIMIT: u64 = 300;
const MAX_LINKS: usize = 20;
const MAX_MAILBOX_RECORDS: usize = 50;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_conversations))
        .routes(routes!(get_conversation))
        .routes(routes!(reply))
        .routes(routes!(message_html))
        .routes(routes!(mailboxes))
        .routes(routes!(assign))
        .routes(routes!(take_over))
        .routes(routes!(change_status))
        .routes(routes!(link))
        .routes(routes!(mark_read))
        .routes(routes!(download_attachment))
}

fn parse_id(value: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(value).map_err(|_| conversation_not_found())
}

async fn record_label(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    record: &RecordRef,
) -> Result<Option<aphel_sdk::records::VisibleRecordLabel>, AppError> {
    if ctx.registry().get(&record.record_type).is_none() {
        return Ok(None);
    }
    aphel_sdk::records::visible_record_label(
        ctx.pool(),
        ctx.registry(),
        ctx.fields().definitions(),
        scope,
        record,
    )
    .await
}

#[derive(Default)]
struct RecordCache(HashMap<(String, Uuid), Option<String>>);

impl RecordCache {
    async fn resolve(
        &mut self,
        ctx: &Ctx<'_>,
        scope: &AccessScope,
        record_type: &str,
        id: Uuid,
    ) -> LinkedRecord {
        let key = (record_type.to_owned(), id);
        if !self.0.contains_key(&key) {
            let title = match RecordType::parse(record_type) {
                Ok(kind) => match record_label(ctx, scope, &RecordRef::new(kind, id)).await {
                    Ok(Some(label)) => Some(label.title.unwrap_or_default()),
                    _ => None,
                },
                Err(_) => None,
            };
            self.0.insert(key.clone(), title);
        }
        let title = self.0.get(&key).cloned().flatten();
        LinkedRecord {
            record_type: record_type.to_owned(),
            id,
            accessible: title.is_some(),
            title: title.filter(|title| !title.is_empty()),
        }
    }
}

async fn summary(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    cache: &mut RecordCache,
    channel: &StoredChannel,
    conversation: StoredConversation,
) -> ConversationSummary {
    let mut links = Vec::with_capacity(conversation.links.len());
    for record in &conversation.links {
        links.push(
            cache
                .resolve(ctx, scope, record.record_type.as_str(), record.record_id)
                .await,
        );
    }
    ConversationSummary {
        id: conversation.id,
        channel: ConversationChannel {
            available: aphel_sdk::messaging::channel_provider(channel.kind.as_str()).is_ok(),
            uses_references: aphel_sdk::messaging::compiled_channel_provider(channel.kind.as_str())
                .is_some_and(|provider| provider.uses_references()),
            max_body_chars: aphel_sdk::messaging::compiled_channel_provider(channel.kind.as_str())
                .map_or(0, |provider| provider.max_body_chars()),
            reply_window_seconds: aphel_sdk::messaging::compiled_channel_provider(
                channel.kind.as_str(),
            )
            .and_then(|provider| provider.reply_window())
            .map(|window| window.seconds),
            id: channel.id,
            name: channel.name.clone(),
            kind: channel.kind.clone(),
            address: channel.address(),
            is_active: channel.is_active,
        },
        reply_window_ends_at: reply_window_end(channel, &conversation).map(timestamp),
        status: ConversationStatus::parse(&conversation.status).unwrap_or(ConversationStatus::Open),
        peer: conversation.peer,
        peer_name: conversation.peer_name,
        subject: conversation.subject,
        assignee_user_id: conversation.assignee_user_id,
        handler: conversation.handler,
        unread_count: conversation.unread_count,
        last_message_at: timestamp(conversation.last_message_at),
        last_message_preview: conversation.last_message_preview,
        last_message_direction: conversation.last_message_direction,
        links,
        created_at: timestamp(conversation.created_at),
    }
}

fn attachment_item(item: crate::store::attachments::StoredAttachment) -> AttachmentItem {
    AttachmentItem {
        id: item.id,
        kind: item.kind,
        mime_type: item.mime_type,
        filename: item.filename,
        size: item.size,
        downloadable: item.file_id.is_some(),
        status: item.status,
        transcript: item.transcript,
        transcript_status: item.transcript_status,
    }
}

pub(crate) fn message_item(
    message: StoredMessage,
    attachments: Vec<crate::store::attachments::StoredAttachment>,
) -> MessageItem {
    MessageItem {
        option_id: message.option_id,
        content: message.content,
        attachments: attachments
            .into_iter()
            .filter(|item| item.message_id == message.id)
            .map(attachment_item)
            .collect(),
        id: message.id,
        direction: message.direction,
        sender: message.sender,
        sender_name: message.sender_name,
        subject: message.subject,
        quote_line: text::quote_line(&message.body).and_then(|line| u32::try_from(line).ok()),
        html: message.html_designed.map(|designed| {
            if designed {
                HtmlView::Designed
            } else {
                HtmlView::Simple
            }
        }),
        body: message.body,
        message_type: message.message_type,
        status: message.status,
        error_code: message.error_code,
        error_message: message.error_message,
        sent_by_user_id: message.sent_by_user_id,
        sent_by_service: message.sent_by_service,
        provider_timestamp: message.provider_timestamp.map(timestamp),
        sent_at: message.sent_at.map(timestamp),
        delivered_at: message.delivered_at.map(timestamp),
        read_at: message.read_at.map(timestamp),
        created_at: timestamp(message.created_at),
    }
}

async fn channel_of(
    ctx: &Ctx<'_>,
    conversation: &StoredConversation,
) -> Result<StoredChannel, AppError> {
    store::find_channel(ctx.pool(), conversation.channel_id)
        .await?
        .ok_or_else(conversation_not_found)
}

async fn single_summary(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    conversation: StoredConversation,
) -> Result<ConversationSummary, AppError> {
    let channel = channel_of(ctx, &conversation).await?;
    Ok(summary(
        ctx,
        scope,
        &mut RecordCache::default(),
        &channel,
        conversation,
    )
    .await)
}

fn uuid_param(
    params: &HashMap<String, String>,
    key: &str,
    violations: &mut Vec<FieldViolation>,
) -> Option<Uuid> {
    let value = params
        .get(key)
        .map(|value| value.trim())
        .filter(|value| !value.is_empty())?;
    match Uuid::parse_str(value) {
        Ok(id) => Some(id),
        Err(_) => {
            violations.push(FieldViolation::new(key, "identificador inválido"));
            None
        }
    }
}

fn parse_filter(
    scope: &AccessScope,
    params: &HashMap<String, String>,
) -> Result<(ConversationFilter, u32, u32), AppError> {
    let mut violations = Vec::new();
    let mut filter = ConversationFilter {
        channel_id: uuid_param(params, "channel_id", &mut violations),
        ..ConversationFilter::default()
    };
    let linked_type = params
        .get("record_type")
        .map(|value| value.trim())
        .filter(|value| !value.is_empty());
    let linked_id = uuid_param(params, "record_id", &mut violations);
    match (linked_type, linked_id) {
        (Some(record_type), Some(id)) => match RecordType::parse(record_type) {
            Ok(record_type) => filter.linked = Some(RecordRef::new(record_type, id)),
            Err(_) => violations.push(FieldViolation::new("record_type", "tipo inválido")),
        },
        (None, None) => {}
        _ => violations.push(FieldViolation::new(
            "record_id",
            "informe record_type e record_id juntos",
        )),
    }
    if let Some(status) = params.get("status").filter(|value| !value.is_empty()) {
        match ConversationStatus::parse(status) {
            Some(status) => filter.status = Some(status.as_str().to_owned()),
            None => violations.push(FieldViolation::new(
                "status",
                "use open, pending ou resolved",
            )),
        }
    }
    filter.assignee = match params.get("assignee").map(String::as_str) {
        None | Some("") | Some("any") => None,
        Some("me") => Some(AssigneeFilter::User(user_uuid(scope)?)),
        Some("none") => Some(AssigneeFilter::Unassigned),
        Some(value) => match Uuid::parse_str(value) {
            Ok(id) => Some(AssigneeFilter::User(id)),
            Err(_) => {
                violations.push(FieldViolation::new(
                    "assignee",
                    "use me, none, any ou um id de usuário",
                ));
                None
            }
        },
    };
    filter.unread = matches!(params.get("unread").map(String::as_str), Some("true" | "1"));
    filter.search = params
        .get("search")
        .map(|value| text::single_line(value, 100))
        .filter(|value| !value.is_empty());
    let number = |key: &str, default: u32| -> Option<u32> {
        match params.get(key).filter(|value| !value.is_empty()) {
            None => Some(default),
            Some(value) => value.parse::<u32>().ok().filter(|value| *value >= 1),
        }
    };
    let page = number("page", 1).unwrap_or_else(|| {
        violations.push(FieldViolation::new("page", "página inválida"));
        1
    });
    let per_page = number("per_page", DEFAULT_PER_PAGE)
        .filter(|value| *value <= MAX_PER_PAGE)
        .unwrap_or_else(|| {
            violations.push(FieldViolation::new("per_page", "use de 1 a 100"));
            DEFAULT_PER_PAGE
        });
    if !violations.is_empty() {
        return Err(AppError::invalid_fields_code(
            INVALID_QUERY,
            "invalid query",
            violations,
        ));
    }
    Ok((filter, page, per_page))
}

#[utoipa::path(
    get,
    path = "/messaging/conversations",
    tag = TAG,
    operation_id = "messaging_list_conversations",
    security(("session_cookie" = [])),
    params(
        ("channel_id" = Option<String>, Query, description = "Only this channel"),
        ("status" = Option<String>, Query, description = "`open`, `pending` or `resolved`"),
        ("assignee" = Option<String>, Query, description = "`me`, `none` (unassigned), `any` or a user id"),
        ("record_type" = Option<String>, Query, description = "With `record_id`: conversations linked to this record (contact, ticket, deal...)"),
        ("record_id" = Option<String>, Query, description = "Id of the linked record"),
        ("unread" = Option<bool>, Query, description = "Only conversations with unread messages"),
        ("search" = Option<String>, Query, description = "Text in the phone/e-mail, name, subject or last message"),
        ("page" = Option<u32>, Query, description = "Page, from 1"),
        ("per_page" = Option<u32>, Query, description = "Items per page, up to 100 (default 25)"),
    ),
    responses(
        (status = 200, description = "Conversations, most recent activity first. Linked records come with `accessible = false` and no title when the user cannot read them", body = Page<ConversationSummary>),
        (status = 403, description = "Missing `messaging.view` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid filter (`messaging_invalid_query` with `details.fields`)", body = ErrorEnvelope),
    )
)]
async fn list_conversations(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(params): Query<HashMap<String, String>>,
) -> Result<Json<Page<ConversationSummary>>, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let reach = Reach::of(scope, &VIEW)?;
    let (mut filter, page, per_page) = parse_filter(scope, &params)?;
    filter.reach = match &filter.linked {
        Some(record)
            if aphel_sdk::messaging::owns_conversations(record.record_type.as_str())
                && aphel_sdk::records::accessible_record(
                    &ctx,
                    record.record_type.as_str(),
                    &record.record_id.to_string(),
                    aphel_sdk::records::RecordAccess::Read,
                )
                .await
                .is_ok() =>
        {
            Reach::All
        }
        _ => reach,
    };
    if filter.linked.is_none() {
        filter.hidden = aphel_sdk::messaging::sender_rules(&ctx).await;
    }
    let pool = ctx.pool().clone();
    let (conversations, total) = store::list_conversations(
        &pool,
        &filter,
        u64::from(page - 1) * u64::from(per_page),
        u64::from(per_page),
    )
    .await?;
    let channels = store::list_channels(&pool).await?;
    let mut cache = RecordCache::default();
    let mut data = Vec::with_capacity(conversations.len());
    for conversation in conversations {
        let Some(channel) = channels
            .iter()
            .find(|channel| channel.id == conversation.channel_id)
        else {
            continue;
        };
        data.push(summary(&ctx, scope, &mut cache, channel, conversation).await);
    }
    Ok(Json(Page {
        data,
        meta: PageMeta {
            total,
            page,
            per_page,
        },
    }))
}

#[utoipa::path(
    get,
    path = "/messaging/conversations/{id}",
    tag = TAG,
    operation_id = "messaging_get_conversation",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    responses(
        (status = 200, description = "The conversation with its latest 300 messages, oldest first", body = Data<ConversationDetail>),
        (status = 403, description = "Missing `messaging.view` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
    )
)]
async fn get_conversation(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<ConversationDetail>>, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let pool = ctx.pool().clone();
    let conversation = access::conversation(&ctx, &VIEW, parse_id(&id)?).await?;
    let transfer = crate::transfer::info(&ctx, &conversation).await?;
    let (messages, total_messages) =
        store::list_messages(&pool, conversation.id, MESSAGE_LIMIT).await?;
    let ids: Vec<Uuid> = messages.iter().map(|message| message.id).collect();
    let attachments = crate::store::attachments::of_messages(&pool, &ids).await?;
    Ok(Json(Data {
        data: ConversationDetail {
            conversation: single_summary(&ctx, scope, conversation).await?,
            messages: messages
                .into_iter()
                .map(|message| message_item(message, attachments.clone()))
                .collect(),
            total_messages,
            transfer,
        },
    }))
}

#[utoipa::path(
    get,
    path = "/messaging/mailboxes",
    tag = TAG,
    operation_id = "messaging_mailboxes",
    security(("session_cookie" = [])),
    params(("records" = String, Query, description = "Up to 50 records as `record_type:record_id`, separated by commas")),
    responses(
        (status = 200, description = "The mailbox or number that received the first conversation linked to each record. Records without a conversation, or that the user cannot read, are left out; the inbox permission is not needed", body = Data<Vec<ReceivingMailbox>>),
        (status = 422, description = "Too many records (`messaging_invalid_query`)", body = ErrorEnvelope),
    )
)]
async fn mailboxes(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(params): Query<HashMap<String, String>>,
) -> Result<Json<Data<Vec<ReceivingMailbox>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let wanted: Vec<&str> = params
        .get("records")
        .map(String::as_str)
        .unwrap_or_default()
        .split(',')
        .filter(|record| !record.trim().is_empty())
        .collect();
    if wanted.len() > MAX_MAILBOX_RECORDS {
        return Err(AppError::validation_code(
            INVALID_QUERY,
            format!("ask for at most {MAX_MAILBOX_RECORDS} records"),
        )
        .into());
    }
    let mut records = Vec::new();
    for item in wanted {
        if let Some((record_type, id)) = item.trim().rsplit_once(':')
            && let Ok(record) = aphel_sdk::records::accessible_record(
                &ctx,
                record_type,
                id,
                aphel_sdk::records::RecordAccess::Read,
            )
            .await
        {
            records.push(record);
        }
    }
    let channels = store::list_channels(ctx.pool()).await?;
    let find = |id: Uuid| channels.iter().find(|channel| channel.id == id);
    let reply = match Reach::granted(ctx.scope, &VIEW) {
        Some(_) => Reach::granted(ctx.scope, &REPLY),
        None => None,
    };
    let targets = channels
        .iter()
        .filter(|channel| crate::transfer::transferable(channel))
        .count();
    let mut seen = HashSet::new();
    let mut data = Vec::new();
    for found in store::mailboxes_of(ctx.pool(), &records).await? {
        let (Some(received_in), Some(current)) = (find(found.received_in), find(found.channel_id))
        else {
            continue;
        };
        if !seen.insert((
            found.record.record_type.as_str().to_owned(),
            found.record.record_id,
        )) {
            continue;
        }
        let movable = targets > 1
            && aphel_sdk::messaging::compiled_channel_provider(current.kind.as_str())
                .is_some_and(|provider| provider.uses_references());
        let can_transfer = match &reply {
            Some(Reach::All) => movable,
            Some(reach) if movable => {
                match store::find_conversation(ctx.pool(), found.conversation_id).await? {
                    Some(conversation) => access::can_access(&ctx, reach, &conversation).await?,
                    None => false,
                }
            }
            _ => false,
        };
        data.push(ReceivingMailbox {
            record_type: found.record.record_type.as_str().to_owned(),
            record_id: found.record.record_id,
            name: received_in.name.clone(),
            address: received_in.address(),
            kind: received_in.kind.clone(),
            conversation_id: found.conversation_id,
            channel_id: current.id,
            moved_to: (current.id != received_in.id).then(|| crate::transfer::reference(current)),
            can_transfer,
        });
    }
    Ok(Json(Data { data }))
}

#[utoipa::path(
    get,
    path = "/messaging/conversations/{id}/messages/{message_id}/html",
    tag = TAG,
    operation_id = "messaging_message_html",
    security(("session_cookie" = [])),
    params(
        ("id" = String, Path, description = "Conversation id"),
        ("message_id" = String, Path, description = "Message id"),
    ),
    responses(
        (status = 200, description = "The formatted version of a received email, already sanitized (no scripts or forms). Show it in a sandboxed frame. Only messages with `html` have one", body = Data<FormattedMessage>),
        (status = 403, description = "Missing `messaging.view` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown message or no formatted version (`messaging_conversation_not_found`)", body = ErrorEnvelope),
    )
)]
async fn message_html(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((id, message_id)): Path<(String, String)>,
) -> Result<Json<Data<FormattedMessage>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let conversation = access::conversation(&ctx, &VIEW, parse_id(&id)?).await?;
    let html = store::message_html(ctx.pool(), conversation.id, parse_id(&message_id)?)
        .await?
        .ok_or_else(conversation_not_found)?;
    Ok(Json(Data {
        data: FormattedMessage { html },
    }))
}

#[utoipa::path(
    post,
    path = "/messaging/conversations/{id}/messages",
    tag = TAG,
    operation_id = "messaging_reply",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    request_body = ReplyRequest,
    responses(
        (status = 202, description = "Reply queued (`status = queued`) and sent in the background by the job `messaging.send` with retries. Publishes `message.sent`", body = Data<MessageItem>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "The channel is inactive (`messaging_channel_inactive`)", body = ErrorEnvelope),
        (status = 422, description = "Empty or too long message (`messaging_invalid_reply`), or WhatsApp conversation outside the 24-hour window (`whatsapp_window_closed`)", body = ErrorEnvelope),
    )
)]
async fn reply(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(request): JsonBody<ReplyRequest>,
) -> Result<(StatusCode, Json<Data<MessageItem>>), ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    scope.require(&VIEW)?;
    let conversation = access::conversation(&ctx, &REPLY, parse_id(&id)?).await?;
    let (_, _, message) = sending::queue_reply(
        &ctx,
        scope,
        conversation.id,
        &request.body,
        request.content.unwrap_or_default(),
    )
    .await?;
    Ok((
        StatusCode::ACCEPTED,
        Json(Data {
            data: message_item(message, Vec::new()),
        }),
    ))
}

async fn mutate<F>(
    ctx: &Ctx<'_>,
    scope: &AccessScope,
    id: Uuid,
    event_type: &'static str,
    apply: F,
) -> Result<StoredConversation, AppError>
where
    F: FnOnce(&mut StoredConversation) -> Vec<(&'static str, Value, Value)>,
{
    let mut tx = ctx.begin().await?;
    let mut conversation = store::find_conversation_for_update(&mut tx, id)
        .await?
        .ok_or_else(conversation_not_found)?;
    let before = conversation.links.clone();
    let changes = apply(&mut conversation);
    if changes.is_empty() {
        tx.rollback().await?;
        return Ok(conversation);
    }
    store::save_conversation(&mut tx, &conversation).await?;
    for record in before
        .iter()
        .filter(|record| !conversation.links.contains(record))
    {
        store::remove_link(&mut tx, conversation.id, record).await?;
    }
    for record in conversation
        .links
        .iter()
        .filter(|record| !before.contains(record))
    {
        store::add_link(&mut tx, conversation.id, record).await?;
    }
    let mut payload = crate::links::conversation_payload(&conversation);
    if let Value::Object(map) = &mut payload {
        map.insert(
            "changes".to_owned(),
            json!(
                changes
                    .iter()
                    .map(|(field, old, new)| json!({ "field": field, "old": old, "new": new }))
                    .collect::<Vec<_>>()
            ),
        );
    }
    publish_on_records(ctx, &mut tx, scope, event_type, &conversation, payload).await?;
    let changes = changes
        .into_iter()
        .map(|(field, old, new)| FieldChange::new(field, old, new))
        .chain([FieldChange::new(
            "conversation_id",
            Value::Null,
            json!(conversation.id),
        )])
        .collect();
    audit_conversation(ctx, &mut tx, scope, event_type, &conversation, changes).await?;
    tx.commit().await?;
    Ok(conversation)
}

#[utoipa::path(
    put,
    path = "/messaging/conversations/{id}/assignee",
    tag = TAG,
    operation_id = "messaging_assign",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    request_body = AssignRequest,
    responses(
        (status = 200, description = "Assignee changed (`null` unassigns). Publishes `conversation.assigned`", body = Data<ConversationSummary>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The user is not an active member who can see the inbox (`messaging_invalid_assignee`)", body = ErrorEnvelope),
    )
)]
async fn assign(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(request): JsonBody<AssignRequest>,
) -> Result<Json<Data<ConversationSummary>>, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let id = access::conversation(&ctx, &REPLY, parse_id(&id)?).await?.id;
    if let Some(user_id) = request.user_id {
        let member = scope_for_user(&ctx, user_id)
            .await?
            .is_some_and(|member| can(&member, &VIEW));
        if !member {
            return Err(AppError::invalid_fields_code(
                INVALID_ASSIGNEE,
                "the user must be an active member with access to the inbox",
                vec![FieldViolation::new(
                    "user_id",
                    "usuário sem acesso à caixa de entrada",
                )],
            )
            .into());
        }
    }
    let conversation = mutate(&ctx, scope, id, CONVERSATION_ASSIGNED, |conversation| {
        if conversation.assignee_user_id == request.user_id {
            return Vec::new();
        }
        let old = json!(conversation.assignee_user_id);
        conversation.assignee_user_id = request.user_id;
        vec![("assignee_user_id", old, json!(request.user_id))]
    })
    .await?;
    Ok(Json(Data {
        data: single_summary(&ctx, scope, conversation).await?,
    }))
}

#[utoipa::path(
    post,
    path = "/messaging/conversations/{id}/take-over",
    tag = TAG,
    operation_id = "messaging_take_over",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    responses(
        (status = 200, description = "The automatic handler (a bot) stops answering and the conversation is assigned to the person when it had no assignee. Publishes `conversation.released`", body = Data<ConversationSummary>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
    )
)]
async fn take_over(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<ConversationSummary>>, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let id = access::conversation(&ctx, &REPLY, parse_id(&id)?).await?.id;
    let user_id = Uuid::parse_str(scope.user_id().as_str()).ok();
    let conversation = mutate(
        &ctx,
        scope,
        id,
        aphel_sdk::messaging::CONVERSATION_RELEASED,
        |conversation| {
            let mut changes = Vec::new();
            if let Some(handler) = conversation.handler.take() {
                changes.push(("handler", json!(handler), Value::Null));
            }
            if conversation.assignee_user_id.is_none() && user_id.is_some() {
                conversation.assignee_user_id = user_id;
                changes.push(("assignee_user_id", Value::Null, json!(user_id)));
            }
            changes
        },
    )
    .await?;
    Ok(Json(Data {
        data: single_summary(&ctx, scope, conversation).await?,
    }))
}

#[utoipa::path(
    put,
    path = "/messaging/conversations/{id}/status",
    tag = TAG,
    operation_id = "messaging_change_status",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    request_body = StatusRequest,
    responses(
        (status = 200, description = "Status changed (`open`, `pending`, `resolved`). A new incoming message reopens a resolved conversation. Publishes `conversation.status_changed`", body = Data<ConversationSummary>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid body (`invalid_json`)", body = ErrorEnvelope),
    )
)]
async fn change_status(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(request): JsonBody<StatusRequest>,
) -> Result<Json<Data<ConversationSummary>>, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let id = access::conversation(&ctx, &REPLY, parse_id(&id)?).await?.id;
    let status = request.status.as_str();
    let conversation = mutate(
        &ctx,
        scope,
        id,
        CONVERSATION_STATUS_CHANGED,
        |conversation| {
            if conversation.status == status {
                return Vec::new();
            }
            let old = json!(conversation.status);
            conversation.status = status.to_owned();
            if status == "resolved" {
                conversation.unread_count = 0;
            }
            vec![("status", old, json!(status))]
        },
    )
    .await?;
    Ok(Json(Data {
        data: single_summary(&ctx, scope, conversation).await?,
    }))
}

#[utoipa::path(
    put,
    path = "/messaging/conversations/{id}/links",
    tag = TAG,
    operation_id = "messaging_link",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    request_body = LinkRequest,
    responses(
        (status = 200, description = "Replaces the records linked to the conversation (contacts, companies, tickets, deals... up to 20). Every record added or removed must be readable by the user. Publishes `conversation.linked`", body = Data<ConversationSummary>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Record not found or not readable (`messaging_record_not_accessible` with `details.fields`)", body = ErrorEnvelope),
    )
)]
async fn link(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(request): JsonBody<LinkRequest>,
) -> Result<Json<Data<ConversationSummary>>, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let current = access::conversation(&ctx, &REPLY, parse_id(&id)?).await?;
    let id = current.id;
    let mut violations = Vec::new();
    let mut wanted: Vec<RecordRef> = Vec::new();
    for (index, target) in request.links.iter().enumerate() {
        match RecordType::parse(target.record_type.trim()) {
            Ok(record_type) => {
                let record = RecordRef::new(record_type, target.record_id);
                if !wanted.contains(&record) {
                    wanted.push(record);
                }
            }
            Err(_) => violations.push(FieldViolation::new(
                format!("links.{index}.record_type"),
                "tipo de registro inválido",
            )),
        }
    }
    if wanted.len() > MAX_LINKS {
        violations.push(FieldViolation::new(
            "links",
            format!("até {MAX_LINKS} vínculos por conversa"),
        ));
    }
    let changed: HashSet<&RecordRef> = current
        .links
        .iter()
        .filter(|record| !wanted.contains(record))
        .chain(
            wanted
                .iter()
                .filter(|record| !current.links.contains(record)),
        )
        .collect();
    for record in changed {
        let readable = matches!(record_label(&ctx, scope, record).await, Ok(Some(_)));
        if !readable {
            violations.push(FieldViolation::new(
                format!("links.{}", record.record_type.as_str()),
                "registro inexistente ou sem acesso",
            ));
        }
    }
    if !violations.is_empty() {
        return Err(AppError::invalid_fields_code(
            RECORD_NOT_ACCESSIBLE,
            "the record does not exist or the user cannot read it",
            violations,
        )
        .into());
    }
    let conversation = mutate(&ctx, scope, id, CONVERSATION_LINKED, |conversation| {
        if conversation.links == wanted {
            return Vec::new();
        }
        let old = links_payload(conversation);
        conversation.links = wanted;
        vec![("links", old, links_payload(conversation))]
    })
    .await?;
    Ok(Json(Data {
        data: single_summary(&ctx, scope, conversation).await?,
    }))
}

#[utoipa::path(
    post,
    path = "/messaging/conversations/{id}/read",
    tag = TAG,
    operation_id = "messaging_mark_read",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    responses(
        (status = 204, description = "Unread counter cleared"),
        (status = 403, description = "Missing `messaging.view` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation (`messaging_conversation_not_found`)", body = ErrorEnvelope),
    )
)]
async fn mark_read(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    let conversation = access::conversation(&ctx, &VIEW, parse_id(&id)?).await?;
    store::mark_conversation_read(ctx.pool(), conversation.id).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(
    get,
    path = "/messaging/attachments/{id}",
    tag = TAG,
    operation_id = "messaging_download_attachment",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Attachment id")),
    responses(
        (status = 200, description = "Content of a file received or sent in a conversation", content_type = "application/octet-stream"),
        (status = 403, description = "Missing `messaging.view` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown attachment, or its file was removed after transcription (`messaging_attachment_not_found`)", body = ErrorEnvelope),
    )
)]
async fn download_attachment(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<axum::response::Response, ApiError> {
    let scope = &tenant.scope;
    let ctx = Ctx::from_state(&state, scope).await?;
    scope.require(&VIEW)?;
    let not_found = || AppError::not_found_code(ATTACHMENT_NOT_FOUND, "attachment not found");
    let id = Uuid::parse_str(&id).map_err(|_| not_found())?;
    let item = crate::store::attachments::find(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let message = store::find_message(ctx.pool(), item.message_id)
        .await?
        .ok_or_else(not_found)?;
    access::conversation(&ctx, &VIEW, message.conversation_id)
        .await
        .map_err(|_| not_found())?;
    let file = match item.file_id {
        Some(file_id) => aphel_sdk::files::find(ctx.pool(), file_id).await?,
        None => None,
    }
    .ok_or_else(not_found)?;
    let content = ctx.storage()?.get_stream(&file.storage_key).await?;
    Ok(
        aphel_sdk::platform::api::routes::v1::files::file_download_response(
            item.filename.as_deref().unwrap_or(&file.original_name),
            item.mime_type.as_deref().unwrap_or(&file.mime_type),
            file.size,
            axum::body::Body::from_stream(content),
        )?,
    )
}

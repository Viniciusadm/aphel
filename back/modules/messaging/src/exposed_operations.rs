use aphel_kernel::modules::OperationSpec;
use aphel_sdk::{OperationKey, operation};

use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::errors::{channel_not_found, conversation_not_found};
use crate::inbox_routes::message_item;
use crate::model::ReplyRequest;
use crate::opt_outs::Purpose;
use crate::outbound::{self, Outbound, Recipient};
use crate::sending;
use crate::store;
use crate::{REPLY, VIEW};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::{OperationFuture, operation_input, operation_output};
use aphel_sdk::messaging::OutgoingContent;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{ExecutionContext, RecordRef};
use aphel_sdk::records::{RecordAccess, accessible_record};

#[derive(Deserialize)]
struct ReplyInput {
    conversation_id: String,
    #[serde(flatten)]
    request: ReplyRequest,
}

fn reply<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&VIEW)?;
        let input: ReplyInput = operation_input(input)?;
        let conversation_id =
            Uuid::parse_str(&input.conversation_id).map_err(|_| conversation_not_found())?;
        crate::access::conversation(ctx, &REPLY, conversation_id).await?;
        let (_, _, message) = sending::queue_reply(
            ctx,
            ctx.scope,
            conversation_id,
            &input.request.body,
            input.request.content.unwrap_or_default(),
        )
        .await?;
        operation_output(message_item(message, Vec::new()))
    })
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct RecordReplyInput {
    record_type: String,
    record_id: String,
    body: String,
    #[serde(default)]
    file_id: Option<String>,
    #[serde(default)]
    file_name: Option<String>,
}

fn reply_on_record<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&VIEW)?;
        ctx.scope.require(&REPLY)?;
        let input: RecordReplyInput = operation_input(input)?;
        if let Some(subject) = aphel_sdk::ai_agents::current_subject()
            && (subject.record_type.as_str() != input.record_type.trim()
                || subject.record_id.to_string() != input.record_id.trim())
        {
            return Err(AppError::forbidden_code(
                REPLY_OTHER_RECORD,
                "an agent can only reply on the record it is handling",
            ));
        }
        let record = accessible_record(
            ctx,
            &input.record_type,
            &input.record_id,
            RecordAccess::Read,
        )
        .await?;
        let conversation_id = store::latest_linked_conversation(ctx.pool(), &record)
            .await?
            .ok_or_else(|| {
                AppError::validation_code(
                    crate::automation::NO_CONVERSATION,
                    "the record has no linked conversation to reply on",
                )
            })?;
        crate::access::conversation(ctx, &REPLY, conversation_id).await?;
        let (_, conversation, message) = sending::queue_reply(
            ctx,
            ctx.scope,
            conversation_id,
            &input.body,
            match input.file_id {
                Some(file_id) => OutgoingContent::Media {
                    kind: "document".to_owned(),
                    file_id: file_id.trim().to_owned(),
                    filename: input.file_name.filter(|name| !name.trim().is_empty()),
                },
                None => OutgoingContent::default(),
            },
        )
        .await?;
        operation_output(json!({
            "conversation_id": conversation.id,
            "message_id": message.id,
            "status": message.status,
        }))
    })
}

pub(crate) fn reply_on_record_schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "record_type": { "type": "string", "description": "Type of the record whose conversation gets the reply, e.g. tickets.ticket" },
            "record_id": { "type": "string", "format": "uuid" },
            "body": { "type": "string", "minLength": 1, "maxLength": 4000, "description": "The message to the customer, in their language, ready to send" },
            "file_id": { "type": "string", "format": "uuid", "description": "A stored file to attach, e.g. the file_id of a document found in the document library" },
            "file_name": { "type": "string", "maxLength": 200, "description": "Name the customer sees for the attachment" }
        },
        "required": ["record_type", "record_id", "body"],
        "additionalProperties": false
    })
}

#[derive(Deserialize)]
struct RecordInput {
    record_type: String,
    record_id: String,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct SendInput {
    #[serde(default)]
    channel_id: Option<String>,
    #[serde(default)]
    phone: Option<String>,
    #[serde(default)]
    user_id: Option<String>,
    #[serde(default)]
    record: Option<RecordInput>,
    #[serde(default)]
    about: Option<RecordInput>,
    #[serde(default)]
    body: String,
    #[serde(default)]
    content: Option<OutgoingContent>,
    #[serde(default)]
    closed_window_content: Option<OutgoingContent>,
    #[serde(default)]
    purpose: Option<String>,
}

fn send_to<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&VIEW)?;
        ctx.scope.require(&REPLY)?;
        let input: SendInput = operation_input(input)?;
        let invalid = |field: &str, message: &str| {
            AppError::invalid_fields_code(
                crate::errors::INVALID_REPLY,
                "invalid message",
                vec![FieldViolation::new(field, message)],
            )
        };
        let recipient = match (input.phone, input.user_id, input.record) {
            (Some(phone), None, None) => Recipient::Phone(phone),
            (None, Some(user_id), None) => Recipient::User(user_id),
            (None, None, Some(record)) => {
                Recipient::Record(RecordRef::parse(&record.record_type, &record.record_id)?)
            }
            _ => return Err(invalid("phone", "inform one of phone, user_id or record")),
        };
        let about = match input.about {
            Some(record) => Some(
                accessible_record(
                    ctx,
                    &record.record_type,
                    &record.record_id,
                    RecordAccess::Read,
                )
                .await?,
            ),
            None => None,
        };
        let channel_id = input
            .channel_id
            .map(|id| Uuid::parse_str(id.trim()).map_err(|_| channel_not_found()))
            .transpose()?;
        let purpose = match input.purpose.as_deref() {
            None => Purpose::Transactional,
            Some(value) => Purpose::parse(value)
                .ok_or_else(|| invalid("purpose", "must be transactional or marketing"))?,
        };
        let (conversation, message) = outbound::send(
            ctx,
            Outbound {
                channel_id,
                recipient,
                body: input.body,
                content: input.content.unwrap_or_default(),
                closed_window_content: input.closed_window_content,
                purpose,
                about,
            },
        )
        .await?;
        operation_output(json!({
            "conversation_id": conversation.id,
            "message_id": message.id,
            "status": message.status,
        }))
    })
}

#[derive(Deserialize)]
struct IngestInput {
    channel_id: String,
    #[serde(default)]
    messages: Vec<aphel_sdk::messaging::InboundMessage>,
    #[serde(default)]
    statuses: Vec<aphel_sdk::messaging::StatusUpdate>,
}

fn ingest<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: IngestInput = operation_input(input)?;
        let not_found = || AppError::not_found_code(INGEST_CHANNEL_NOT_FOUND, "channel not found");
        let caller = ExecutionContext::current()
            .filter(|execution| execution.executor_kind == ExecutionContext::PLUGIN_EXECUTOR)
            .map(|execution| execution.executor)
            .ok_or_else(not_found)?;
        let channel_id = Uuid::parse_str(input.channel_id.trim()).map_err(|_| not_found())?;
        let channel = store::find_channel(ctx.pool(), channel_id)
            .await?
            .ok_or_else(not_found)?;
        let owned = aphel_sdk::messaging::channel_provider(channel.kind.as_str())
            .ok()
            .and_then(|provider| provider.source())
            .is_some_and(|source| source == caller);
        if !owned {
            return Err(not_found());
        }
        if input.messages.len() + input.statuses.len() > crate::intake::MAX_ITEMS {
            return Err(AppError::validation_code(
                INGEST_TOO_LARGE,
                format!(
                    "send at most {} messages and statuses per call",
                    crate::intake::MAX_ITEMS
                ),
            ));
        }
        if !channel.is_active {
            return operation_output(json!({ "queued": 0, "statuses": 0, "ignored": true }));
        }
        let accepted =
            crate::intake::accept(ctx, &channel, input.messages, &input.statuses).await?;
        operation_output(json!({ "queued": accepted.queued, "statuses": accepted.statuses }))
    })
}

const OP_MESSAGING_REPLY: OperationKey<Value, Value> = operation!("messaging.reply");
const OP_MESSAGING_SEND_TO: OperationKey<Value, Value> = operation!("messaging.send_to");
const OP_MESSAGING_INGEST: OperationKey<Value, Value> = operation!("messaging.ingest");
const OP_MESSAGING_REPLY_ON_RECORD: OperationKey<Value, Value> =
    operation!("messaging.reply_on_record");
pub(crate) const INGEST_CHANNEL_NOT_FOUND: &str = "messaging_channel_not_found";
const INGEST_TOO_LARGE: &str = "messaging_ingest_too_large";
const REPLY_OTHER_RECORD: &str = "messaging_reply_other_record";

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(OP_MESSAGING_INGEST, OperationSpec::write("Deliver messages received and delivery statuses of a channel provided by the calling plugin (only the plugin that contributes the channel kind may call it): { channel_id, messages: [{ external_id, from, from_name?, subject?, body, message_type, sent_at?, attachments?: [{ kind, mime_type?, filename?, file_id?, media_ref? }], option_id? }], statuses: [{ external_id, status: sent|delivered|read|failed, at?, error? }] } -> { queued, statuses }"), ingest);
    app.operation(OP_MESSAGING_REPLY, OperationSpec::write("Queue a reply in a shared inbox conversation (needs messaging view and reply permissions): { conversation_id, body }").durable(), reply);
    app.operation(
        OP_MESSAGING_REPLY_ON_RECORD,
        OperationSpec::external(
            "Reply to the customer in the latest shared inbox conversation linked to a record, through the same channel (e-mail or WhatsApp), optionally with a stored file attached: { record_type, record_id, body, file_id?, file_name? } -> { conversation_id, message_id, status }",
        )
        .durable()
        .labelled(aphel_sdk::platform::application::fields::LocalizedLabels::of(&[
            ("pt-BR", "Responder o cliente na conversa do registro"),
            ("en", "Reply to the customer on the record's conversation"),
        ]))
        .ai_tool()
        .with_schemas(reply_on_record_schema(), json!({ "type": "object" })),
        reply_on_record,
    );
    app.operation(OP_MESSAGING_SEND_TO, OperationSpec::write("Queue a message to a phone, a user or a record with a phone, opening the conversation when there is none (needs messaging view and reply permissions; opt-outs and the reply window of the channel apply): { channel_id?, phone? | user_id? | record?: { record_type, record_id }, about?: { record_type, record_id }, body?, content?, closed_window_content?, purpose?: transactional|marketing } -> { conversation_id, message_id, status }").durable(), send_to);
}

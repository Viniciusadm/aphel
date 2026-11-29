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
use crate::{REPLY, VIEW};
use crate::{jobs, store};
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
        ctx.scope.require(&REPLY)?;
        let input: ReplyInput = operation_input(input)?;
        let conversation_id =
            Uuid::parse_str(&input.conversation_id).map_err(|_| conversation_not_found())?;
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

const MAX_INGEST_ITEMS: usize = 100;
const STATUSES: [&str; 4] = ["sent", "delivered", "read", "failed"];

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
        if input.messages.len() + input.statuses.len() > MAX_INGEST_ITEMS {
            return Err(AppError::validation_code(
                INGEST_TOO_LARGE,
                format!("send at most {MAX_INGEST_ITEMS} messages and statuses per call"),
            ));
        }
        if !channel.is_active {
            return operation_output(json!({ "queued": 0, "statuses": 0, "ignored": true }));
        }
        let mut queued = 0;
        for mut message in input.messages {
            message.from = match crate::text::normalize_phone(&message.from) {
                Some(phone)
                    if aphel_sdk::messaging::channel_provider(channel.kind.as_str())?
                        .contact_kind()
                        == aphel_sdk::party::ContactPointKind::Phone =>
                {
                    phone
                }
                _ => message.from.trim().to_owned(),
            };
            if message.external_id.trim().is_empty() || message.from.is_empty() {
                continue;
            }
            if !store::message_exists(ctx.pool(), channel.id, &message.external_id).await? {
                jobs::enqueue_inbound(ctx, &channel, &message).await?;
                queued += 1;
            }
        }
        let mut statuses = 0;
        for status in input
            .statuses
            .iter()
            .filter(|status| STATUSES.contains(&status.status.as_str()))
        {
            store::apply_delivery_status(
                ctx.pool(),
                &channel,
                &status.external_id,
                &status.status,
                status
                    .at
                    .and_then(|seconds| chrono::DateTime::from_timestamp(seconds, 0))
                    .map(|at| at.naive_utc()),
                status.error.as_deref(),
            )
            .await?;
            statuses += 1;
        }
        operation_output(json!({ "queued": queued, "statuses": statuses }))
    })
}

const OP_MESSAGING_REPLY: OperationKey<Value, Value> = operation!("messaging.reply");
const OP_MESSAGING_SEND_TO: OperationKey<Value, Value> = operation!("messaging.send_to");
const OP_MESSAGING_INGEST: OperationKey<Value, Value> = operation!("messaging.ingest");
pub(crate) const INGEST_CHANNEL_NOT_FOUND: &str = "messaging_channel_not_found";
const INGEST_TOO_LARGE: &str = "messaging_ingest_too_large";

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(OP_MESSAGING_INGEST, OperationSpec::write("Deliver messages received and delivery statuses of a channel provided by the calling plugin (only the plugin that contributes the channel kind may call it): { channel_id, messages: [{ external_id, from, from_name?, subject?, body, message_type, sent_at?, attachments?: [{ kind, mime_type?, filename?, file_id?, media_ref? }], option_id? }], statuses: [{ external_id, status: sent|delivered|read|failed, at?, error? }] } -> { queued, statuses }"), ingest);
    app.operation(OP_MESSAGING_REPLY, OperationSpec::write("Queue a reply in a shared inbox conversation (needs messaging view and reply permissions): { conversation_id, body }").durable(), reply);
    app.operation(OP_MESSAGING_SEND_TO, OperationSpec::write("Queue a message to a phone, a user or a record with a phone, opening the conversation when there is none (needs messaging view and reply permissions; opt-outs and the reply window of the channel apply): { channel_id?, phone? | user_id? | record?: { record_type, record_id }, about?: { record_type, record_id }, body?, content?, closed_window_content?, purpose?: transactional|marketing } -> { conversation_id, message_id, status }").durable(), send_to);
}

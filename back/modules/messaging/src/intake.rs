use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{InboundMessage, StatusUpdate, channel_provider};
use aphel_sdk::party::ContactPointKind;

use crate::inbound::{message_payload, publish_on_records};
use crate::store::{self, StoredChannel};
use crate::{MESSAGE_STATUS_CHANGED, jobs, text};
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const MAX_ITEMS: usize = 100;
const STATUSES: [&str; 4] = ["sent", "delivered", "read", "failed"];

pub(crate) struct Accepted {
    pub queued: usize,
    pub statuses: usize,
}

pub(crate) async fn accept(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    messages: Vec<InboundMessage>,
    statuses: &[StatusUpdate],
) -> Result<Accepted, AppError> {
    let phone = channel_provider(channel.kind.as_str())?.contact_kind() == ContactPointKind::Phone;
    let mut queued = 0;
    for mut message in messages {
        message.from = match text::normalize_phone(&message.from) {
            Some(normalized) if phone => normalized,
            _ => message.from.trim().to_owned(),
        };
        if message.external_id.trim().is_empty() || message.from.is_empty() {
            continue;
        }
        if !store::message_exists(ctx.pool(), channel.id, &message.external_id).await? {
            jobs::enqueue_inbound(ctx, channel, &message).await?;
            queued += 1;
        }
    }
    let mut applied = 0;
    for status in statuses
        .iter()
        .filter(|status| STATUSES.contains(&status.status.as_str()))
    {
        let changed = store::apply_delivery_status(
            ctx.pool(),
            channel,
            &status.external_id,
            &status.status,
            status
                .at
                .and_then(|seconds| chrono::DateTime::from_timestamp(seconds, 0))
                .map(|at| at.naive_utc()),
            status.error.as_deref(),
        )
        .await?;
        if changed {
            announce_status(ctx, channel, &status.external_id).await?;
        }
        applied += 1;
    }
    Ok(Accepted {
        queued,
        statuses: applied,
    })
}

async fn announce_status(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    external_id: &str,
) -> Result<(), AppError> {
    let Some(message) =
        store::find_message_by_external_id(ctx.pool(), channel.id, external_id).await?
    else {
        return Ok(());
    };
    let Some(conversation) = store::find_conversation(ctx.pool(), message.conversation_id).await?
    else {
        return Ok(());
    };
    let mut tx = ctx.begin().await?;
    publish_on_records(
        ctx,
        &mut tx,
        &AccessScope::system(),
        MESSAGE_STATUS_CHANGED,
        &conversation,
        message_payload(channel, &conversation, &message),
    )
    .await?;
    Ok(tx.commit().await?)
}

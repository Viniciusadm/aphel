use aphel_contract_crm::CrmRecordTypes;
use aphel_sdk::messaging::{OutgoingContent, channel_provider};
use aphel_sdk::party::directory::phone_variants;
use aphel_sdk::party::{ContactPointKind, PartyTraits};
use aphel_sdk::platform::application::fields::CustomFieldPorts;
use serde_json::Value;
use uuid::Uuid;

use crate::access::Reach;
use crate::errors::{self, channel_not_found, conversation_not_found};
use crate::inbound::contact_by_peer;
use crate::opt_outs::{Purpose, opted_out_error};
use crate::store::{self, StoredChannel, StoredConversation, StoredMessage};
use crate::{REPLY, opt_out_store, sending, text};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::fields::FieldSet;
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::records::{RecordAccess, accessible_record};

pub(crate) enum Recipient {
    Phone(String),
    User(String),
    Record(RecordRef),
}

pub(crate) struct Outbound {
    pub(crate) channel_id: Option<Uuid>,
    pub(crate) recipient: Recipient,
    pub(crate) body: String,
    pub(crate) content: OutgoingContent,
    pub(crate) closed_window_content: Option<OutgoingContent>,
    pub(crate) purpose: Purpose,
    pub(crate) about: Option<RecordRef>,
}

struct Target {
    phone: String,
    owner: Option<RecordRef>,
    staff: bool,
}

fn without_phone() -> AppError {
    AppError::validation_code(
        errors::RECIPIENT_WITHOUT_PHONE,
        "the recipient has no phone number in international format",
    )
}

fn international(raw: &str) -> Option<String> {
    Some(raw.trim())
        .filter(|raw| raw.starts_with('+'))
        .and_then(text::normalize_phone)
}

async fn record_phone(ctx: &Ctx<'_>, record: &RecordRef) -> Result<Option<String>, AppError> {
    let kind = record.record_type.as_str();
    accessible_record(ctx, kind, &record.record_id.to_string(), RecordAccess::Read).await?;
    let definition = ctx.registry().require(kind)?;
    let Some(points) = definition.capabilities.contact_points() else {
        return Ok(None);
    };
    let visible = FieldSet::for_scope(ctx.fields().definitions(), definition, ctx.scope).await?;
    let Some(values) = ctx.load_record(kind, record.record_id).await? else {
        return Ok(None);
    };
    Ok(points
        .fields(ContactPointKind::Phone)
        .filter(|field| !visible.is_hidden(field))
        .find_map(|field| {
            values
                .get(field)
                .and_then(Value::as_str)
                .and_then(international)
        }))
}

async fn target(ctx: &Ctx<'_>, recipient: &Recipient) -> Result<Target, AppError> {
    let (phone, owner, staff) = match recipient {
        Recipient::Phone(raw) => (international(raw), None, false),
        Recipient::User(user_id) => {
            let phones = aphel_sdk::notifications::user_phones(ctx).ok_or_else(without_phone)?;
            let phone = phones.phone(ctx, user_id).await?;
            (phone.as_deref().and_then(international), None, true)
        }
        Recipient::Record(record) => (
            record_phone(ctx, record).await?,
            Some(record.clone()),
            false,
        ),
    };
    Ok(Target {
        phone: phone.ok_or_else(without_phone)?,
        owner,
        staff,
    })
}

fn spellings(phone: &str) -> Vec<String> {
    let mut spellings = vec![phone.to_owned()];
    spellings.extend(
        phone_variants(phone)
            .into_iter()
            .filter(|other| other != phone),
    );
    spellings
}

async fn latest_with(
    ctx: &Ctx<'_>,
    channel: &StoredChannel,
    phones: &[String],
) -> Result<Option<StoredConversation>, AppError> {
    let mut latest: Option<StoredConversation> = None;
    for phone in phones {
        if let Some(found) =
            store::latest_conversation_with_peer(ctx.pool(), channel.id, phone).await?
            && latest
                .as_ref()
                .is_none_or(|current| found.last_message_at > current.last_message_at)
        {
            latest = Some(found);
        }
    }
    Ok(latest)
}

async fn channel_for(
    ctx: &Ctx<'_>,
    reach: &Reach,
    channel_id: Option<Uuid>,
    phones: &[String],
) -> Result<(StoredChannel, Option<StoredConversation>), AppError> {
    let teams = match reach {
        Reach::All => Default::default(),
        Reach::Limited { .. } => store::access::teams_by_channel(ctx.pool()).await?,
    };
    let channels: Vec<StoredChannel> = store::list_channels(ctx.pool())
        .await?
        .into_iter()
        .filter(|channel| {
            channel_provider(channel.kind.as_str())
                .is_ok_and(|provider| provider.contact_kind() == ContactPointKind::Phone)
                && reach.covers(teams.get(&channel.id).map_or(&[][..], Vec::as_slice))
        })
        .collect();
    if let Some(id) = channel_id {
        let channel = channels
            .into_iter()
            .find(|channel| channel.id == id)
            .ok_or_else(channel_not_found)?;
        let existing = latest_with(ctx, &channel, phones).await?;
        return Ok((channel, existing));
    }
    let mut chosen: Option<(StoredChannel, Option<StoredConversation>)> = None;
    for channel in channels.into_iter().filter(|channel| channel.is_active) {
        let existing = latest_with(ctx, &channel, phones).await?;
        let newer = match &chosen {
            None => true,
            Some((_, current)) => {
                existing.as_ref().map(|found| found.last_message_at)
                    > current.as_ref().map(|found| found.last_message_at)
            }
        };
        if newer {
            chosen = Some((channel, existing));
        }
    }
    chosen.ok_or_else(|| {
        AppError::conflict_code(
            errors::NO_PHONE_CHANNEL,
            "no active messaging channel sends to phone numbers",
        )
    })
}

pub(crate) async fn send(
    ctx: &Ctx<'_>,
    outbound: Outbound,
) -> Result<(StoredConversation, StoredMessage), AppError> {
    let reach = Reach::of(ctx.scope, &REPLY)?;
    let target = target(ctx, &outbound.recipient).await?;
    let phones = spellings(&target.phone);
    for phone in &phones {
        if opt_out_store::opted_out(ctx.pool(), phone, outbound.purpose).await? {
            return Err(opted_out_error(phone));
        }
    }
    let (channel, existing) = channel_for(ctx, &reach, outbound.channel_id, &phones).await?;
    let provider = channel_provider(channel.kind.as_str())?;
    let closed = provider.reply_window().is_some()
        && existing
            .as_ref()
            .and_then(|found| sending::reply_window_end(&channel, found))
            .is_none_or(|end| end < text::now());
    let (body, content) = match outbound.closed_window_content {
        Some(template) if closed => (String::new(), template),
        _ => (outbound.body, outbound.content),
    };
    let draft = sending::check_draft(ctx, &channel, existing.as_ref(), &body, content).await?;
    let mut links: Vec<RecordRef> = Vec::new();
    if !target.staff {
        match &target.owner {
            Some(owner) => links.push(owner.clone()),
            None => links.extend(
                contact_by_peer(ctx, ctx.scope, channel.kind.clone(), &target.phone)
                    .await
                    .map(|id| RecordRef::new(RecordType::CONTACT, id)),
            ),
        }
        links.extend(outbound.about);
    }
    let mut tx = ctx.begin().await?;
    store::lock_channel(&mut tx, channel.id).await?;
    let current = latest_with(ctx, &channel, &phones).await?;
    let mut conversation = match current {
        Some(found) => store::find_conversation_for_update(&mut tx, found.id)
            .await?
            .ok_or_else(conversation_not_found)?,
        None => {
            let now = text::now();
            let conversation = StoredConversation {
                id: Uuid::now_v7(),
                channel_id: channel.id,
                peer: target.phone.clone(),
                peer_name: None,
                subject: None,
                links: Vec::new(),
                status: "open".to_owned(),
                assignee_user_id: None,
                handler: None,
                unread_count: 0,
                last_message_at: now,
                last_inbound_at: None,
                last_message_preview: None,
                last_message_direction: None,
                created_at: now,
            };
            store::insert_conversation(&mut tx, &conversation).await?;
            conversation
        }
    };
    for link in links {
        if store::add_link(&mut tx, conversation.id, &link).await? {
            conversation.links.push(link);
        }
    }
    let message =
        sending::queue_in(ctx, &mut tx, ctx.scope, &channel, &mut conversation, draft).await?;
    tx.commit().await?;
    Ok((conversation, message))
}

use axum::Json;
use axum::extract::{Path, State};
use chrono::Duration;
use serde_json::{Value, json};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::access::{self, Reach};
use crate::actor::scope_for_user;
use crate::errors::{
    TRANSFER_INVALID, TRANSFER_UNDO_UNAVAILABLE, channel_not_found, conversation_not_found,
};
use crate::inbound::{audit_conversation, publish_on_records};
use crate::links::conversation_payload;
use crate::model::{ChannelReference, TransferInfo, TransferRequest, TransferResult};
use crate::store::transfers::{self, StoredTransfer};
use crate::store::{self, StoredChannel, StoredConversation};
use crate::text::{self, timestamp};
use crate::{CONVERSATION_TRANSFERRED, REPLY, TAG, VIEW, user_uuid};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::FieldChange;

const UNDO_MINUTES: i64 = 10;
const MAX_REASON: usize = 500;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(targets))
        .routes(routes!(transfer))
        .routes(routes!(undo))
}

pub(crate) fn reference(channel: &StoredChannel) -> ChannelReference {
    ChannelReference {
        id: channel.id,
        name: channel.name.clone(),
        address: channel.address(),
        kind: channel.kind.clone(),
    }
}

pub(crate) fn transferable(channel: &StoredChannel) -> bool {
    channel.is_active
        && aphel_sdk::messaging::channel_provider(channel.kind.as_str())
            .is_ok_and(|provider| provider.uses_references())
}

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        TRANSFER_INVALID,
        "the conversation cannot be transferred to this channel",
        vec![FieldViolation::new(field, message)],
    )
}

fn undo_unavailable() -> AppError {
    AppError::conflict_code(
        TRANSFER_UNDO_UNAVAILABLE,
        "this transfer can no longer be undone",
    )
}

fn undo_open(ctx: &Ctx<'_>, transfer: &StoredTransfer) -> bool {
    transfer.moved_by.is_some()
        && transfer.moved_by == user_uuid(ctx.scope).ok()
        && transfer.moved_at + Duration::minutes(UNDO_MINUTES) > text::now()
}

pub(crate) async fn info(
    ctx: &Ctx<'_>,
    conversation: &StoredConversation,
) -> Result<Option<TransferInfo>, AppError> {
    let Some(last) = transfers::latest(ctx.pool(), conversation.id).await? else {
        return Ok(None);
    };
    let Some(received_in) = store::received_in(ctx.pool(), conversation.id).await? else {
        return Ok(None);
    };
    let Some(channel) = store::find_channel(ctx.pool(), received_in).await? else {
        return Ok(None);
    };
    Ok(Some(TransferInfo {
        received_in: reference(&channel),
        reason: last.reason.clone(),
        moved_by: last.moved_by,
        moved_at: timestamp(last.moved_at),
    }))
}

async fn keeps_access(
    ctx: &Ctx<'_>,
    assignee: Option<Uuid>,
    teams: &[Uuid],
) -> Result<bool, AppError> {
    let Some(user) = assignee else {
        return Ok(false);
    };
    Ok(scope_for_user(ctx, user)
        .await?
        .and_then(|scope| Reach::granted(&scope, &VIEW))
        .is_some_and(|reach| reach.covers(teams)))
}

async fn recipients(ctx: &Ctx<'_>, team: Option<Uuid>) -> Result<Vec<Uuid>, AppError> {
    let Some(team) = team else {
        return Ok(Vec::new());
    };
    let mut recipients = Vec::new();
    for user in store::access::team_members(ctx.pool(), team).await? {
        if scope_for_user(ctx, user)
            .await?
            .is_some_and(|scope| crate::can(&scope, &VIEW))
        {
            recipients.push(user);
        }
    }
    Ok(recipients)
}

struct Move<'a> {
    from: &'a StoredChannel,
    to: &'a StoredChannel,
    assignee: Option<Uuid>,
    reason: Option<&'a str>,
    transfer_id: Uuid,
    undone: bool,
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    conversation: &mut StoredConversation,
    moving: Move<'_>,
    from_teams: &[Uuid],
    to_teams: &[Uuid],
    notify: &[Uuid],
) -> Result<(), AppError> {
    let before = conversation.assignee_user_id;
    transfers::move_conversation(tx, conversation.id, moving.to.id, moving.assignee).await?;
    conversation.channel_id = moving.to.id;
    conversation.assignee_user_id = moving.assignee;
    let mut payload = conversation_payload(conversation);
    if let Value::Object(map) = &mut payload {
        for (key, value) in [
            ("transfer_id", json!(moving.transfer_id)),
            ("undone", json!(moving.undone)),
            ("from_channel_id", json!(moving.from.id)),
            ("from_name", json!(moving.from.name)),
            ("to_name", json!(moving.to.name)),
            ("from_team_ids", json!(from_teams)),
            ("team_id", json!(to_teams.first())),
            ("reason", json!(moving.reason)),
            ("subject", json!(conversation.subject)),
            ("notify_user_ids", json!(notify)),
        ] {
            map.insert(key.to_owned(), value);
        }
    }
    publish_on_records(
        ctx,
        tx,
        ctx.scope,
        CONVERSATION_TRANSFERRED,
        conversation,
        payload,
    )
    .await?;
    let mut changes = vec![
        FieldChange::new("conversation_id", Value::Null, json!(conversation.id)),
        FieldChange::new("channel_id", json!(moving.from.id), json!(moving.to.id)),
    ];
    if before != moving.assignee {
        changes.push(FieldChange::new(
            "assignee_user_id",
            json!(before),
            json!(moving.assignee),
        ));
    }
    if let Some(reason) = moving.reason {
        changes.push(FieldChange::new("reason", Value::Null, json!(reason)));
    }
    audit_conversation(
        ctx,
        tx,
        ctx.scope,
        CONVERSATION_TRANSFERRED,
        conversation,
        changes,
    )
    .await
}

#[utoipa::path(
    get,
    path = "/messaging/transfer-targets",
    tag = TAG,
    operation_id = "messaging_transfer_targets",
    security(("session_cookie" = [])),
    responses(
        (status = 200, description = "Active mailboxes a conversation can be transferred to, including the ones the user cannot read: only name and address", body = Data<Vec<ChannelReference>>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
    )
)]
async fn targets(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<ChannelReference>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&REPLY)?;
    let channels = store::list_channels(ctx.pool()).await?;
    Ok(Json(Data::new(
        channels
            .iter()
            .filter(|channel| transferable(channel))
            .map(reference)
            .collect(),
    )))
}

#[utoipa::path(
    post,
    path = "/messaging/conversations/{id}/transfer",
    tag = TAG,
    operation_id = "messaging_transfer",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    request_body = TransferRequest,
    responses(
        (status = 200, description = "The conversation now belongs to the other mailbox: its teams see it, replies leave from its address and new messages of the same thread join it, whichever address they were sent to. The assignee is removed when that person cannot see the new mailbox. Publishes `conversation.transferred`", body = Data<TransferResult>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown conversation, or one the user cannot see (`messaging_conversation_not_found`), or unknown channel (`messaging_channel_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Same mailbox, inactive channel or a channel that is not a mailbox (`messaging_transfer_invalid` with `details.fields`)", body = ErrorEnvelope),
    )
)]
async fn transfer(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(request): JsonBody<TransferRequest>,
) -> Result<Json<Data<TransferResult>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = Uuid::parse_str(&id).map_err(|_| conversation_not_found())?;
    let current = access::conversation(&ctx, &REPLY, id).await?;
    let from = store::find_channel(ctx.pool(), current.channel_id)
        .await?
        .ok_or_else(channel_not_found)?;
    let to = store::find_channel(ctx.pool(), request.channel_id)
        .await?
        .ok_or_else(channel_not_found)?;
    if from.id == to.id {
        return Err(invalid("channel_id", "a conversa já está nesta caixa").into());
    }
    let uses_references = aphel_sdk::messaging::compiled_channel_provider(from.kind.as_str())
        .is_some_and(|provider| provider.uses_references());
    if !uses_references {
        return Err(invalid("channel_id", "só conversas de e-mail podem mudar de caixa").into());
    }
    if !transferable(&to) {
        return Err(invalid("channel_id", "escolha uma caixa de e-mail ativa").into());
    }
    let reason = request
        .reason
        .map(|reason| text::truncate(reason.trim(), MAX_REASON))
        .filter(|reason| !reason.is_empty());
    let from_teams = store::access::teams_of(ctx.pool(), from.id).await?;
    let to_teams = store::access::teams_of(ctx.pool(), to.id).await?;
    let notify = recipients(&ctx, to_teams.first().copied()).await?;
    let assignee = current.assignee_user_id;
    let kept = if keeps_access(&ctx, assignee, &to_teams).await? {
        assignee
    } else {
        None
    };
    let mut tx = ctx.begin().await?;
    let mut conversation = store::find_conversation_for_update(&mut tx, id)
        .await?
        .ok_or_else(conversation_not_found)?;
    if conversation.channel_id != from.id || conversation.assignee_user_id != assignee {
        return Err(AppError::Conflict("the conversation changed, try again".to_owned()).into());
    }
    let stored = StoredTransfer {
        id: Uuid::now_v7(),
        conversation_id: id,
        from_channel_id: from.id,
        to_channel_id: to.id,
        previous_assignee_id: assignee,
        reason,
        moved_by: user_uuid(ctx.scope).ok(),
        moved_at: text::now(),
    };
    transfers::insert(&mut tx, &stored).await?;
    publish(
        &ctx,
        &mut tx,
        &mut conversation,
        Move {
            from: &from,
            to: &to,
            assignee: kept,
            reason: stored.reason.as_deref(),
            transfer_id: stored.id,
            undone: false,
        },
        &from_teams,
        &to_teams,
        &notify,
    )
    .await?;
    tx.commit().await.map_err(AppError::from)?;
    let visible = match Reach::granted(ctx.scope, &VIEW) {
        Some(reach) => access::can_access(&ctx, &reach, &conversation).await?,
        None => false,
    };
    Ok(Json(Data::new(TransferResult {
        channel: reference(&to),
        visible,
        undo_until: timestamp(stored.moved_at + Duration::minutes(UNDO_MINUTES)),
    })))
}

#[utoipa::path(
    post,
    path = "/messaging/conversations/{id}/transfer/undo",
    tag = TAG,
    operation_id = "messaging_transfer_undo",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Conversation id")),
    responses(
        (status = 200, description = "The conversation is back in the previous mailbox, with its previous assignee. Only whoever transferred it, for 10 minutes and while nobody replied, even without access to the new mailbox. Publishes `conversation.transferred` with `undone`", body = Data<TransferResult>),
        (status = 403, description = "Missing `messaging.reply` (`permission_denied`)", body = ErrorEnvelope),
        (status = 409, description = "Too late, already answered or made by someone else (`messaging_transfer_undo_unavailable`)", body = ErrorEnvelope),
    )
)]
async fn undo(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<TransferResult>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&REPLY)?;
    let id = Uuid::parse_str(&id).map_err(|_| conversation_not_found())?;
    let last = transfers::latest(ctx.pool(), id)
        .await?
        .filter(|last| undo_open(&ctx, last))
        .ok_or_else(undo_unavailable)?;
    let from = store::find_channel(ctx.pool(), last.to_channel_id)
        .await?
        .ok_or_else(channel_not_found)?;
    let to = store::find_channel(ctx.pool(), last.from_channel_id)
        .await?
        .ok_or_else(channel_not_found)?;
    let from_teams = store::access::teams_of(ctx.pool(), from.id).await?;
    let to_teams = store::access::teams_of(ctx.pool(), to.id).await?;
    let mut tx = ctx.begin().await?;
    let mut conversation = store::find_conversation_for_update(&mut tx, id)
        .await?
        .ok_or_else(conversation_not_found)?;
    if conversation.channel_id != from.id
        || transfers::answered_since(&mut tx, id, last.moved_at).await?
        || !transfers::mark_undone(&mut tx, last.id, text::now()).await?
    {
        return Err(undo_unavailable().into());
    }
    publish(
        &ctx,
        &mut tx,
        &mut conversation,
        Move {
            from: &from,
            to: &to,
            assignee: last.previous_assignee_id,
            reason: None,
            transfer_id: last.id,
            undone: true,
        },
        &from_teams,
        &to_teams,
        &[],
    )
    .await?;
    tx.commit().await.map_err(AppError::from)?;
    Ok(Json(Data::new(TransferResult {
        channel: reference(&to),
        visible: true,
        undo_until: timestamp(last.moved_at),
    })))
}

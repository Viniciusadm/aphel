use std::sync::Arc;

use async_trait::async_trait;
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::transfer_store::{self as store, TicketTransfer};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::CONVERSATION_TRANSFERRED;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer, ExecutionContext};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::tickets::{KEY, TICKET};

const TEAM: &str = "team_id";
const OWNER: &str = "owner_id";

pub(crate) struct Transfers {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Transfers {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

fn text(values: &Value, key: &str) -> Option<String> {
    values
        .get(key)
        .and_then(Value::as_str)
        .filter(|value| !value.trim().is_empty())
        .map(str::to_owned)
}

fn closed(ticket: &Value) -> bool {
    ["resolved_at", "closed_at"]
        .iter()
        .any(|key| text(ticket, key).is_some())
}

async fn update(ctx: &Ctx<'_>, id: Uuid, changes: Map<String, Value>) -> Result<(), AppError> {
    let execution = ExecutionContext::module(KEY, "tickets.transfer", None)?;
    execution
        .scope(ctx.update_record(TICKET, id, Value::Object(changes)))
        .await?;
    Ok(())
}

async fn follow(
    ctx: &Ctx<'_>,
    id: Uuid,
    ticket: &Value,
    transfer_id: String,
    payload: &Value,
) -> Result<(), AppError> {
    let current = text(ticket, TEAM);
    let target = text(payload, TEAM);
    let came_from_origin = current.as_ref().is_none_or(|team| {
        payload
            .get("from_team_ids")
            .and_then(Value::as_array)
            .is_some_and(|teams| teams.iter().any(|item| item.as_str() == Some(team)))
    });
    if closed(ticket) || !came_from_origin || current == target {
        return Ok(());
    }
    if store::find(ctx.pool(), &transfer_id, id)
        .await?
        .is_some_and(|found| found.undone)
    {
        return Ok(());
    }
    store::record(
        ctx.pool(),
        &TicketTransfer {
            transfer_id,
            ticket_id: id,
            previous_team_id: current,
            previous_owner_id: text(ticket, OWNER),
            team_id: target.clone(),
            undone: false,
        },
    )
    .await?;
    let mut changes = Map::new();
    changes.insert(TEAM.to_owned(), json!(target));
    if target.is_none() || crate::distribution::rule_of(ctx).await?.is_none() {
        changes.insert(OWNER.to_owned(), Value::Null);
    }
    update(ctx, id, changes).await
}

async fn restore(
    ctx: &Ctx<'_>,
    id: Uuid,
    ticket: &Value,
    transfer_id: String,
) -> Result<(), AppError> {
    let Some(made) = store::find(ctx.pool(), &transfer_id, id).await? else {
        return store::record(
            ctx.pool(),
            &TicketTransfer {
                transfer_id,
                ticket_id: id,
                previous_team_id: None,
                previous_owner_id: None,
                team_id: None,
                undone: true,
            },
        )
        .await;
    };
    if made.undone {
        return Ok(());
    }
    if text(ticket, TEAM) == made.team_id {
        let mut changes = Map::new();
        changes.insert(TEAM.to_owned(), json!(made.previous_team_id));
        changes.insert(OWNER.to_owned(), json!(made.previous_owner_id));
        update(ctx, id, changes).await?;
    }
    store::mark_undone(ctx.pool(), &transfer_id, id).await
}

#[async_trait]
impl EventConsumer for Transfers {
    fn name(&self) -> &str {
        "tickets.transfers"
    }

    fn accepts(&self, event_type: &str) -> bool {
        event_type == CONVERSATION_TRANSFERRED
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let Some(record) = event
            .record
            .as_ref()
            .filter(|record| record.record_type.as_str() == TICKET)
        else {
            return Ok(());
        };
        let Some(transfer_id) = text(&event.payload, "transfer_id") else {
            return Ok(());
        };
        let scope = AccessScope::system();
        let ctx = crate::triage::system_ctx(&scope, &self.pool, self.catalog.registry().await?);
        let Some(ticket) = ctx.load_record(TICKET, record.record_id).await? else {
            return Ok(());
        };
        if event.payload.get("undone").and_then(Value::as_bool) == Some(true) {
            restore(&ctx, record.record_id, &ticket, transfer_id).await
        } else {
            follow(&ctx, record.record_id, &ticket, transfer_id, &event.payload).await
        }
    }
}

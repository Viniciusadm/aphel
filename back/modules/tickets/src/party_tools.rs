use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::{labels, store};
use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::{AppBuilder, OperationSpec};
use aphel_sdk::ai_agents::{Behalf, current_behalf};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    Filter, FilterOperator, RecordQuery, RecordQueryEngine, SortSpec,
};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::tickets::TICKET;
use aphel_sdk::workflow::{StageKind, WorkflowReader};
use aphel_sdk::{OperationKey, operation};

pub(crate) const NO_PARTY: &str = "ticket_tool_without_customer";
pub(crate) const NOT_YOURS: &str = "ticket_not_found_for_customer";
pub(crate) const INVALID_TOOL_INPUT: &str = "ticket_tool_invalid_input";
const LIST_LIMIT: u64 = 10;
const MAX_SUBJECT_CHARS: usize = 200;
const MAX_DESCRIPTION_CHARS: usize = 4_000;

const OP_MINE: OperationKey<MineInput, Value> = operation!("tickets.mine");
const OP_STATUS: OperationKey<StatusInput, Value> = operation!("tickets.status");
const OP_OPEN: OperationKey<OpenInput, Value> = operation!("tickets.open");

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct MineInput {
    #[serde(default)]
    open_only: Option<bool>,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct StatusInput {
    number: u64,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct OpenInput {
    subject: String,
    #[serde(default)]
    description: Option<String>,
}

fn behalf() -> Result<Behalf, AppError> {
    current_behalf().ok_or_else(|| {
        AppError::forbidden_code(
            NO_PARTY,
            "this tool only works in a conversation with an identified customer",
        )
    })
}

fn party_field(party: &RecordRef) -> Result<&'static str, AppError> {
    if party.record_type == RecordType::CONTACT {
        Ok("requester_id")
    } else if party.record_type == RecordType::COMPANY {
        Ok("organization_id")
    } else {
        Err(AppError::forbidden_code(
            NO_PARTY,
            "this tool only works for a person or a company",
        ))
    }
}

fn belongs(ticket: &Value, party: &RecordRef) -> bool {
    party_field(party).is_ok_and(|field| {
        ticket.get(field).and_then(Value::as_str) == Some(party.record_id.to_string().as_str())
    })
}

pub(crate) async fn describe(
    ctx: &Ctx<'_>,
    workflow: &WorkflowReader,
    ticket: &Value,
) -> Result<Value, AppError> {
    let id = ticket
        .get("id")
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok());
    let stage = match id {
        Some(id) => workflow.record_stage(TICKET, id).await?,
        None => None,
    };
    let service = match (
        ticket
            .get("service_id")
            .and_then(Value::as_str)
            .and_then(|id| Uuid::parse_str(id).ok()),
        aphel_sdk::service_catalog::catalog(ctx),
    ) {
        (Some(id), Some(catalog)) => catalog
            .find(ctx.pool(), id)
            .await?
            .map(|service| service.name),
        _ => None,
    };
    Ok(json!({
        "number": ticket.get("number"),
        "subject": ticket.get("subject"),
        "service": service,
        "stage": stage.as_ref().map(|stage| stage.name.clone()),
        "situation": stage.as_ref().map(|stage| match stage.kind {
            StageKind::Open => "open",
            StageKind::Done => "resolved",
            StageKind::Canceled => "canceled",
        }),
        "priority": ticket.get("priority"),
        "created_at": ticket.get("created_at"),
        "updated_at": ticket.get("updated_at"),
        "resolved_at": ticket.get("resolved_at"),
    }))
}

async fn mine(ctx: &Ctx<'_>, input: MineInput) -> Result<Value, AppError> {
    let behalf = behalf()?;
    let field = party_field(&behalf.party)?;
    let query = ctx.query();
    let listing = RecordQueryEngine::new(&query)
        .query(
            ctx.scope,
            TICKET,
            RecordQuery {
                filter: Some(Filter::condition(
                    field,
                    FilterOperator::Eq,
                    json!(behalf.party.record_id.to_string()),
                )),
                sort: vec![SortSpec::desc("created_at")],
                window: ListWindow {
                    offset: 0,
                    limit: LIST_LIMIT,
                },
                ..RecordQuery::default()
            },
        )
        .await?;
    let workflow = WorkflowReader::of(ctx)?;
    let mut items = Vec::new();
    for id in listing.items {
        let Some(ticket) = ctx.load_record(TICKET, id).await? else {
            continue;
        };
        let item = describe(ctx, &workflow, &ticket).await?;
        if input.open_only.unwrap_or(false) && item.get("situation") != Some(&json!("open")) {
            continue;
        }
        items.push(item);
    }
    Ok(json!({ "items": items }))
}

async fn status(ctx: &Ctx<'_>, input: StatusInput) -> Result<Value, AppError> {
    let behalf = behalf()?;
    let not_found =
        || AppError::not_found_code(NOT_YOURS, "this customer has no ticket with that number");
    let id = store::find_by_number(ctx.pool(), input.number)
        .await?
        .ok_or_else(not_found)?;
    let ticket = ctx.load_record(TICKET, id).await?.ok_or_else(not_found)?;
    if !belongs(&ticket, &behalf.party) {
        return Err(not_found());
    }
    describe(ctx, &WorkflowReader::of(ctx)?, &ticket).await
}

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID_TOOL_INPUT,
        "invalid ticket",
        vec![FieldViolation::new(field, message)],
    )
}

async fn open(ctx: &Ctx<'_>, input: OpenInput) -> Result<Value, AppError> {
    let behalf = behalf()?;
    let field = party_field(&behalf.party)?;
    let subject = input.subject.trim();
    if subject.is_empty() || subject.chars().count() > MAX_SUBJECT_CHARS {
        return Err(invalid("subject", "write a short subject"));
    }
    let description = input
        .description
        .map(|text| {
            text.trim()
                .chars()
                .take(MAX_DESCRIPTION_CHARS)
                .collect::<String>()
        })
        .filter(|text| !text.is_empty());
    let handling = aphel_sdk::messaging::conversation_handling(ctx.services());
    let channel = match (behalf.conversation_id, &handling) {
        (Some(id), Some(handling)) => handling
            .conversation(ctx, id)
            .await?
            .map(|conversation| crate::intake::channel_of(&conversation.channel_kind)),
        _ => None,
    };
    let created = ctx
        .create_record(
            TICKET,
            json!({
                "subject": subject,
                "description": description,
                "channel": channel.unwrap_or("other"),
                field: behalf.party.record_id.to_string(),
            }),
        )
        .await?;
    let id = created
        .get("id")
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok())
        .ok_or_else(|| AppError::Internal("the new ticket has no id".to_owned()))?;
    if let (Some(conversation_id), Some(links)) = (
        behalf.conversation_id,
        aphel_sdk::messaging::conversation_links(ctx.services()),
    ) {
        links
            .link(
                ctx,
                conversation_id,
                &RecordRef::new(RecordType::from_static(TICKET), id),
            )
            .await?;
    }
    Ok(json!({ "number": created.get("number"), "subject": subject }))
}

pub(crate) fn register(app: &mut AppBuilder) {
    app.operation(
        OP_MINE,
        OperationSpec::read(
            "Tickets of the customer the conversation is with, newest first: { open_only? } -> { items: [{ number, subject, service, stage, situation, priority, created_at, updated_at, resolved_at }] }",
        )
        .labelled(labels("Customer tickets"))
        .party_tool()
        .with_schemas(
            json!({
                "type": "object",
                "properties": { "open_only": { "type": "boolean", "description": "Only tickets still open" } },
                "additionalProperties": false
            }),
            json!({ "type": "object" }),
        ),
        |ctx, input| Box::pin(mine(ctx, input)),
    );
    app.operation(
        OP_STATUS,
        OperationSpec::read(
            "Where one ticket of the customer stands, by its number: { number } -> { number, subject, service, stage, situation, priority, created_at, updated_at, resolved_at }",
        )
        .labelled(labels("Ticket status"))
        .party_tool()
        .with_schemas(
            json!({
                "type": "object",
                "properties": { "number": { "type": "integer", "minimum": 1 } },
                "required": ["number"],
                "additionalProperties": false
            }),
            json!({ "type": "object" }),
        ),
        |ctx, input| Box::pin(status(ctx, input)),
    );
    app.operation(
        OP_OPEN,
        OperationSpec::write(
            "Open a ticket for the customer of the conversation and link it to the conversation: { subject, description? } -> { number, subject }",
        )
        .labelled(labels("Open ticket"))
        .party_tool()
        .with_schemas(
            json!({
                "type": "object",
                "properties": {
                    "subject": { "type": "string", "maxLength": MAX_SUBJECT_CHARS, "description": "Short summary of the request" },
                    "description": { "type": "string", "description": "What the customer asked for, with the details they gave" }
                },
                "required": ["subject"],
                "additionalProperties": false
            }),
            json!({ "type": "object" }),
        ),
        |ctx, input| Box::pin(open(ctx, input)),
    );
}

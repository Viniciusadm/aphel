use serde::Deserialize;
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::service_tasks::task_record;
use crate::{labels, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::{AppBuilder, OperationSpec};
use aphel_sdk::ai_agents::current_subject;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::text::fold;
use aphel_sdk::tickets::{READ, TICKET, UPDATE};
use aphel_sdk::workflow::{StageKind, WorkflowReader};
use aphel_sdk::{OperationKey, operation};

pub(crate) const OTHER_TICKET: &str = "ticket_tool_other_record";
pub(crate) const TASK_NOT_COMPLETABLE: &str = "ticket_task_not_completable";
const INVALID_INPUT: &str = "ticket_tool_invalid_input";

const OP_TASKS: OperationKey<TicketInput, Value> = operation!("tickets.tasks");
const OP_COMPLETE_TASK: OperationKey<CompleteInput, Value> = operation!("tickets.complete_task");
const OP_CHANGE: OperationKey<ChangeInput, Value> = operation!("tickets.change");
const OP_COMPLETE_ACTIVITY: OperationKey<Value, Value> = operation!("tasks.complete");

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct TicketInput {
    ticket_id: String,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct CompleteInput {
    ticket_id: String,
    task_id: String,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct ChangeInput {
    ticket_id: String,
    #[serde(default)]
    stage: Option<String>,
    #[serde(default)]
    priority: Option<String>,
    #[serde(default)]
    owner_id: Option<String>,
    #[serde(default)]
    team_id: Option<String>,
}

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID_INPUT,
        "invalid tool input",
        vec![FieldViolation::new(field, message)],
    )
}

fn ticket_of(ctx: &Ctx<'_>, id: &str, permission: &'static str) -> Result<Uuid, AppError> {
    let id = Uuid::parse_str(id.trim()).map_err(|_| invalid("ticket_id", "must be a UUID"))?;
    match current_subject() {
        Some(subject) if subject.record_type.as_str() == TICKET && subject.record_id == id => {}
        Some(_) => {
            return Err(AppError::forbidden_code(
                OTHER_TICKET,
                "this tool only works on the ticket being handled",
            ));
        }
        None => {
            ctx.scope.require(&Permission::from_static(permission))?;
        }
    }
    Ok(id)
}

fn text<'a>(values: &'a Value, key: &str) -> Option<&'a str> {
    values.get(key).and_then(Value::as_str)
}

async fn stage_names(
    ctx: &Ctx<'_>,
    ticket_id: Uuid,
) -> Result<Vec<(Uuid, String, StageKind)>, AppError> {
    let workflow = WorkflowReader::of(ctx)?;
    let Some(location) = workflow.record_location(TICKET, ticket_id).await? else {
        return Ok(Vec::new());
    };
    Ok(workflow
        .list_stages(location.pipeline_id)
        .await?
        .into_iter()
        .filter(|stage| stage.is_active)
        .map(|stage| (stage.id, stage.name, stage.kind))
        .collect())
}

fn kind_name(kind: StageKind) -> &'static str {
    match kind {
        StageKind::Open => "open",
        StageKind::Done => "done",
        StageKind::Canceled => "canceled",
    }
}

async fn tasks(ctx: &Ctx<'_>, input: TicketInput) -> Result<Value, AppError> {
    let ticket_id = ticket_of(ctx, &input.ticket_id, READ)?;
    let links = store::service_task_links(ctx.pool(), ticket_id).await?;
    let mut items = Vec::new();
    for link in links {
        let Some(task_id) = link.task_id else {
            continue;
        };
        let Some(task) = ctx.load_record(task_record().as_str(), task_id).await? else {
            continue;
        };
        items.push(json!({
            "task_id": task_id,
            "title": text(&task, "title"),
            "status": text(&task, "status"),
            "owner_id": text(&task, "owner_id"),
            "due_at": text(&task, "due_at"),
            "ai_can_complete": link.ai_can_complete,
        }));
    }
    let stages: Vec<Value> = stage_names(ctx, ticket_id)
        .await?
        .into_iter()
        .map(|(_, name, kind)| json!({ "name": name, "situation": kind_name(kind) }))
        .collect();
    Ok(json!({ "tasks": items, "stages": stages }))
}

async fn complete_task(ctx: &Ctx<'_>, input: CompleteInput) -> Result<Value, AppError> {
    let ticket_id = ticket_of(ctx, &input.ticket_id, UPDATE)?;
    let task_id =
        Uuid::parse_str(input.task_id.trim()).map_err(|_| invalid("task_id", "must be a UUID"))?;
    let link = store::service_task_links(ctx.pool(), ticket_id)
        .await?
        .into_iter()
        .find(|link| link.task_id == Some(task_id))
        .ok_or_else(|| invalid("task_id", "not a task of this ticket"))?;
    if !link.ai_can_complete && current_subject().is_some() {
        return Err(AppError::forbidden_code(
            TASK_NOT_COMPLETABLE,
            "this task must be completed by a person",
        ));
    }
    ctx.call(OP_COMPLETE_ACTIVITY, json!({ "id": task_id.to_string() }))
        .await?;
    Ok(json!({ "task_id": task_id, "status": "done" }))
}

async fn change(ctx: &Ctx<'_>, input: ChangeInput) -> Result<Value, AppError> {
    let ticket_id = ticket_of(ctx, &input.ticket_id, UPDATE)?;
    let mut values = Map::new();
    if let Some(stage) = input
        .stage
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
    {
        let wanted = fold(stage);
        let stages = stage_names(ctx, ticket_id).await?;
        let (id, _, _) = stages
            .iter()
            .find(|(_, name, _)| fold(name) == wanted)
            .ok_or_else(|| {
                invalid(
                    "stage",
                    &format!(
                        "unknown stage; use one of: {}",
                        stages
                            .iter()
                            .map(|(_, name, _)| name.as_str())
                            .collect::<Vec<_>>()
                            .join(", ")
                    ),
                )
            })?;
        values.insert("stage_id".to_owned(), json!(id.to_string()));
    }
    if let Some(priority) = input
        .priority
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
    {
        values.insert("priority".to_owned(), json!(priority));
    }
    for (key, value) in [("owner_id", input.owner_id), ("team_id", input.team_id)] {
        if let Some(value) = value.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            Uuid::parse_str(value).map_err(|_| invalid(key, "must be a UUID"))?;
            values.insert(key.to_owned(), json!(value));
        }
    }
    if values.is_empty() {
        return Err(invalid("ticket_id", "inform at least one change"));
    }
    ctx.update_record(TICKET, ticket_id, Value::Object(values.clone()))
        .await?;
    Ok(json!({ "ticket_id": ticket_id, "changed": values }))
}

fn ticket_id_schema() -> Value {
    json!({ "type": "string", "format": "uuid", "description": "Id of the ticket being handled" })
}

pub(crate) fn register(app: &mut AppBuilder) {
    app.operation(
        OP_TASKS,
        OperationSpec::read(
            "Tasks the service created on the ticket and the stages it can move to: { ticket_id } -> { tasks: [{ task_id, title, status, owner_id, due_at, ai_can_complete }], stages: [{ name, situation }] }",
        )
        .labelled(labels("Ticket tasks"))
        .ai_tool()
        .with_schemas(
            json!({
                "type": "object",
                "properties": { "ticket_id": ticket_id_schema() },
                "required": ["ticket_id"],
                "additionalProperties": false
            }),
            json!({ "type": "object" }),
        ),
        |ctx, input| Box::pin(tasks(ctx, input)),
    );
    app.operation(
        OP_COMPLETE_TASK,
        OperationSpec::write(
            "Mark a task of the ticket as done; an agent may only complete tasks marked ai_can_complete: { ticket_id, task_id } -> { task_id, status }",
        )
        .labelled(labels("Complete a ticket task"))
        .ai_tool()
        .with_schemas(
            json!({
                "type": "object",
                "properties": {
                    "ticket_id": ticket_id_schema(),
                    "task_id": { "type": "string", "format": "uuid" }
                },
                "required": ["ticket_id", "task_id"],
                "additionalProperties": false
            }),
            json!({ "type": "object" }),
        ),
        |ctx, input| Box::pin(complete_task(ctx, input)),
    );
    app.operation(
        OP_CHANGE,
        OperationSpec::write(
            "Change the stage (by name), priority, owner or team of the ticket: { ticket_id, stage?, priority?: low|normal|high|urgent, owner_id?, team_id? } -> { ticket_id, changed }",
        )
        .labelled(labels("Change the ticket"))
        .ai_tool()
        .with_schemas(
            json!({
                "type": "object",
                "properties": {
                    "ticket_id": ticket_id_schema(),
                    "stage": { "type": "string", "description": "Name of the stage, as listed by tickets.tasks" },
                    "priority": { "type": "string", "enum": ["low", "normal", "high", "urgent"] },
                    "owner_id": { "type": "string", "format": "uuid", "description": "User who becomes responsible" },
                    "team_id": { "type": "string", "format": "uuid" }
                },
                "required": ["ticket_id"],
                "additionalProperties": false
            }),
            json!({ "type": "object" }),
        ),
        |ctx, input| Box::pin(change(ctx, input)),
    );
}

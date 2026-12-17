use axum::Json;
use axum::extract::{Path, State};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::ai::{AiTask, AiTier, truncate};
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::directory::DirectoryUseCases;
use aphel_sdk::platform::application::fields::PRIORITIES;
use aphel_sdk::platform::application::shared::{
    Actor, DomainEvent, EventPublisher, RecordRef, RecordType,
};
use aphel_sdk::platform::domain::access::{AccessScope, Permission};
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::platform::infrastructure::repositories::mysql_directory::MySqlUserDirectory;
use aphel_sdk::service_catalog::{
    AUDIENCE_CUSTOMER, AUDIENCE_INTERNAL, EXECUTION_ASSISTED, EXECUTION_AUTONOMOUS,
    EXECUTION_MANUAL, SERVICE,
};
use aphel_sdk::tickets::{TICKET, UPDATE};

use crate::conversation::{
    self, ConversationLine, KIND_PROPOSAL, KIND_QUESTION, MAX_LINE_CHARS, Turn, clean_list,
    optional, string_list, text,
};

pub(crate) const TAG: &str = "tickets";
pub(crate) const TASK: &str = "tickets.teach";
const TAUGHT: &str = "taught";

pub(crate) const AI_TASK: AiTask = AiTask::new(
    TASK,
    AiTier::Strong,
    "Ensinar a IA um pedido novo",
    "Teach the AI a new request",
);
const ARTICLE: &str = "knowledge.article";
const KNOWLEDGE: &str = "knowledge";
const ACTOR: &str = "ai_teach";
const PUBLISH_REASON: &str = "Written with the AI from a ticket";
const NOT_FOUND: &str = "ticket_not_found";
const INVALID: &str = "ticket_teach_invalid";
const MAX_DESCRIPTION_CHARS: usize = 4_000;
const MAX_ANSWERS: usize = 6;
const MAX_TOKENS: u32 = 2_500;
const MODES: [&str; 3] = [EXECUTION_ASSISTED, EXECUTION_AUTONOMOUS, EXECUTION_MANUAL];

const SYSTEM: &str = "You help a person at a service team teach the system how to handle a kind of request it does not know yet. You receive the ticket the system could not handle, the services the team already offers, the teams, whether a knowledge base exists and, in ai_gap, what the AI said it was missing when it gave up, if it said anything. Talk to the person in the organization's language, in short, plain sentences, never with technical words such as field, record, JSON or prompt.

Your goal is what the system lacked: a service it can match next time, an answer it could not find, or both. When a knowledge base exists, write one article with what the team and the AI should know to answer.

How to talk:
- Ask one question per turn, at most one or two sentences, and offer 2 to 4 short answers in options when the answer is a choice. The person can always type something else.
- Never ask what you can infer from the ticket or from common sense for this kind of business. Cover only what is missing among: what the request is and when it applies, which team handles it, what must be asked of the customer, the steps the team follows and how long they take, what the customer should be told, and finally whether the AI may handle it alone (answers and sends documents, with a person approving each message) or should only help the team (recommended unless the documents the AI would send are stored in the system).
- After at most four questions, or as soon as you know enough, or when the person asks you to finish, send a proposal. When the person asks for changes to a proposal, send a new complete proposal.
- The ticket may already carry a service (current_service) that the system picked by mistake: judge only from what the customer asked, never keep it because it is there.
- When the ticket's current service fits and ai_gap says the AI only lacked information (such as office hours, an address, a price list or a procedure that is not written down), keep that service: propose it with existing_service_id set and empty service.ai_instructions, ask the person only for the missing facts, and put them in the article. Do not ask about teams, steps or modes then.
- If one of the existing services already covers this request, say so and propose it with existing_service_id set, putting in service.ai_instructions only one or two sentences to add to that service so the system matches it next time; leave the other service fields empty.

Proposal rules:
- service.name: short, how the team calls it. service.description: one sentence for people. service.ai_instructions: when to use this service, with the words customers use, and anything the AI must know to handle it.
- service.team_id: one of the given team ids, or empty. service.default_priority: low, normal, high or urgent. service.execution_mode: assisted, autonomous or manual.
- service.required_info: what must be collected from the customer, one short item each.
- service.tasks: the steps, one per item, in order. Prefix with \"[IA] \" a step the AI can finish itself (asking the customer for missing information, sending an answer) and end with \" (N dias)\" or \" (N days)\" when the step has a deadline in days.
- article: title, one-sentence summary and a body in plain text with short paragraphs or lists, using only what the person said or what is clearly true; never invent prices, deadlines or legal rules. Leave the article title empty when there is no knowledge base or nothing worth writing.
- message: for a question, the question; for a proposal, one or two sentences saying what will be created and that the person can ask for changes.";

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID,
        "invalid AI teaching request",
        vec![FieldViolation::new(field, message)],
    )
}

fn ticket_id(id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id).map_err(|_| AppError::not_found_code(NOT_FOUND, "ticket not found"))
}

async fn load_ticket(ctx: &Ctx<'_>, id: Uuid) -> Result<Value, AppError> {
    ctx.load_record(TICKET, id)
        .await?
        .ok_or_else(|| AppError::not_found_code(NOT_FOUND, "ticket not found"))
}

fn knowledge_enabled(ctx: &Ctx<'_>) -> bool {
    ctx.app().is_enabled(KNOWLEDGE)
        && ctx.registry().require(ARTICLE).is_ok()
        && aphel_sdk::publication::publisher(ctx.services()).is_some()
}

struct Team {
    id: String,
    name: String,
}

async fn teams(ctx: &Ctx<'_>) -> Result<Vec<Team>, AppError> {
    Ok(
        DirectoryUseCases::new(MySqlUserDirectory::new(ctx.pool().clone()))
            .list_teams()
            .await?
            .into_iter()
            .map(|team| Team {
                id: team.id,
                name: team.name,
            })
            .collect(),
    )
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct TeachInput {
    #[serde(default)]
    lines: Vec<ConversationLine>,
    #[serde(default)]
    gap: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct ServiceDraft {
    #[serde(default)]
    name: String,
    #[serde(default)]
    description: String,
    #[serde(default)]
    ai_instructions: String,
    #[serde(default)]
    team_id: String,
    #[serde(default)]
    default_priority: String,
    #[serde(default)]
    execution_mode: String,
    #[serde(default)]
    required_info: Vec<String>,
    #[serde(default)]
    tasks: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct ArticleDraft {
    #[serde(default)]
    title: String,
    #[serde(default)]
    summary: String,
    #[serde(default)]
    body: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct Proposal {
    #[serde(default)]
    existing_service_id: String,
    #[serde(default)]
    existing_service_name: String,
    #[serde(default)]
    team_name: String,
    #[serde(default)]
    service: ServiceDraft,
    #[serde(default)]
    article: ArticleDraft,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct TeachReply {
    kind: String,
    message: String,
    options: Vec<String>,
    proposal: Option<Proposal>,
    knowledge: bool,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct TeachResult {
    service_id: String,
    service_created: bool,
    article_id: Option<String>,
}

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(converse))
        .routes(routes!(apply))
}

fn schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "kind": { "type": "string", "enum": [KIND_QUESTION, KIND_PROPOSAL] },
            "message": { "type": "string" },
            "options": string_list(),
            "existing_service_id": { "type": "string" },
            "service": {
                "type": "object",
                "properties": {
                    "name": { "type": "string" },
                    "description": { "type": "string" },
                    "ai_instructions": { "type": "string" },
                    "team_id": { "type": "string" },
                    "default_priority": { "type": "string", "enum": PRIORITIES },
                    "execution_mode": { "type": "string", "enum": MODES },
                    "required_info": string_list(),
                    "tasks": string_list()
                },
                "required": ["name", "description", "ai_instructions", "team_id", "default_priority", "execution_mode", "required_info", "tasks"],
                "additionalProperties": false
            },
            "article": {
                "type": "object",
                "properties": {
                    "title": { "type": "string" },
                    "summary": { "type": "string" },
                    "body": { "type": "string" }
                },
                "required": ["title", "summary", "body"],
                "additionalProperties": false
            }
        },
        "required": ["kind", "message", "options", "existing_service_id", "service", "article"],
        "additionalProperties": false
    })
}

async fn context(
    ctx: &Ctx<'_>,
    ticket: &Value,
    knowledge: bool,
    gap: &str,
) -> Result<Value, AppError> {
    let internal = crate::ai_context::is_internal(ticket);
    let services: Vec<_> = match aphel_sdk::service_catalog::catalog(ctx) {
        Some(catalog) => catalog
            .active(ctx.pool())
            .await?
            .into_iter()
            .filter(|service| service.serves(internal))
            .collect(),
        None => Vec::new(),
    };
    let teams = teams(ctx).await?;
    let current = Uuid::parse_str(&text(ticket, "service_id"))
        .ok()
        .and_then(|id| services.iter().find(|service| service.id == id))
        .map(|service| service.name.clone());
    Ok(json!({
        "language": ctx.organization_locale().await?,
        "ticket": {
            "subject": text(ticket, "subject"),
            "description": truncate(&text(ticket, "description"), MAX_DESCRIPTION_CHARS),
            "channel": text(ticket, "channel"),
            "internal_work": internal,
            "current_service": current,
        },
        "ai_gap": gap,
        "existing_services": services.iter().map(|service| json!({
            "id": service.id.to_string(),
            "name": service.name,
            "description": service.description,
            "when_to_use": service.ai_instructions,
        })).collect::<Vec<_>>(),
        "teams": teams.iter().map(|team| json!({ "id": team.id, "name": team.name })).collect::<Vec<_>>(),
        "knowledge_base": knowledge,
    }))
}

async fn proposal_of(ctx: &Ctx<'_>, output: &Value) -> Result<Proposal, AppError> {
    let mut proposal = Proposal {
        existing_service_id: text(output, "existing_service_id"),
        service: serde_json::from_value(output.get("service").cloned().unwrap_or_default())
            .unwrap_or_default(),
        article: serde_json::from_value(output.get("article").cloned().unwrap_or_default())
            .unwrap_or_default(),
        ..Proposal::default()
    };
    if !proposal.existing_service_id.is_empty() {
        let existing = match (
            Uuid::parse_str(&proposal.existing_service_id),
            aphel_sdk::service_catalog::catalog(ctx),
        ) {
            (Ok(id), Some(catalog)) => catalog.find(ctx.pool(), id).await?,
            _ => None,
        };
        match existing {
            Some(service) => proposal.existing_service_name = service.name,
            None => proposal.existing_service_id.clear(),
        }
    }
    let teams = teams(ctx).await?;
    match teams
        .iter()
        .find(|team| team.id == proposal.service.team_id)
    {
        Some(team) => proposal.team_name = team.name.clone(),
        None => proposal.service.team_id.clear(),
    }
    if !PRIORITIES.contains(&proposal.service.default_priority.as_str()) {
        proposal.service.default_priority = "normal".to_owned();
    }
    if !MODES.contains(&proposal.service.execution_mode.as_str()) {
        proposal.service.execution_mode = EXECUTION_ASSISTED.to_owned();
    }
    proposal.service.required_info = clean_list(proposal.service.required_info);
    proposal.service.tasks = clean_list(proposal.service.tasks);
    Ok(proposal)
}

#[utoipa::path(post, path = "/tickets/{id}/teach", tag = TAG, operation_id = "tickets_teach_converse",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Ticket id")),
    request_body = TeachInput,
    description = "One turn of the conversation that teaches the AI a request it could not handle (permission `tickets.update`). Send the lines so far (`assistant` and `user`); the answer is the next question, with suggested answers, or a proposal of the service and knowledge base article to create. Nothing is saved.",
    responses(
        (status = 200, description = "The next question or the proposal", body = Data<TeachReply>),
        (status = 403, description = "Missing `tickets.update` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown ticket (`ticket_not_found`)", body = ErrorEnvelope),
        (status = 503, description = "The AI is not configured (`ai_unavailable`)", body = ErrorEnvelope),
    ))]
async fn converse(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<TeachInput>,
) -> Result<Json<Data<TeachReply>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(UPDATE))?;
    let id = ticket_id(&id)?;
    let ticket = load_ticket(&ctx, id).await?;
    let knowledge = knowledge_enabled(&ctx);
    let context = context(
        &ctx,
        &ticket,
        knowledge,
        &truncate(input.gap.trim(), MAX_LINE_CHARS),
    )
    .await?;
    let output = conversation::ask(
        &ctx,
        Turn {
            task: TASK,
            about_type: TICKET,
            about_id: id.to_string(),
            system: SYSTEM,
            schema_name: "teach",
            schema: schema(),
            max_tokens: MAX_TOKENS,
            max_answers: MAX_ANSWERS,
            lines: &input.lines,
        },
        context,
    )
    .await?;
    let kind = conversation::kind(&output);
    let mut proposal = None;
    if kind == KIND_PROPOSAL {
        let mut drafted = proposal_of(&ctx, &output).await?;
        if !knowledge {
            drafted.article = ArticleDraft::default();
        }
        proposal = Some(drafted);
    }
    let options = conversation::options(&output);
    Ok(Json(Data::new(TeachReply {
        kind: kind.to_owned(),
        message: text(&output, "message"),
        options,
        proposal,
        knowledge,
    })))
}

fn joined(items: &[String]) -> Option<String> {
    let items = clean_list(items.to_vec());
    (!items.is_empty()).then(|| items.join("\n"))
}

#[utoipa::path(post, path = "/tickets/{id}/teach/apply", tag = TAG, operation_id = "tickets_teach_apply",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Ticket id")),
    request_body = Proposal,
    description = "Creates what a teaching conversation proposed (permission `tickets.update`): a new service, or the extra instructions added to an existing one, and the published knowledge base article when it has a title. The ticket then takes that service, and an autonomous agent that worked on it picks it back up about a minute later. The service and the article are saved on behalf of the person even without permission to manage services or publish articles.",
    responses(
        (status = 200, description = "What was created", body = Data<TeachResult>),
        (status = 403, description = "Missing `tickets.update` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown ticket (`ticket_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The proposal has no service name (`ticket_teach_invalid`)", body = ErrorEnvelope),
    ))]
async fn apply(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(proposal): JsonBody<Proposal>,
) -> Result<Json<Data<TeachResult>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(UPDATE))?;
    let id = ticket_id(&id)?;
    let ticket = load_ticket(&ctx, id).await?;
    let audience = if crate::ai_context::is_internal(&ticket) {
        AUDIENCE_INTERNAL
    } else {
        AUDIENCE_CUSTOMER
    };
    let user = ctx.scope.user_id().as_str().to_owned();
    let system = AccessScope::system()
        .with_enabled_modules(ctx.scope.enabled_modules().to_vec())
        .acting_as(ACTOR, user);
    let elevated = Ctx::from_state(&state, &system).await?;
    let service = &proposal.service;
    let existing = match Uuid::parse_str(proposal.existing_service_id.trim()) {
        Ok(existing) => match aphel_sdk::service_catalog::catalog(&ctx) {
            Some(catalog) => catalog.find(ctx.pool(), existing).await?,
            None => None,
        },
        Err(_) => None,
    };
    if existing.is_none() && service.name.trim().is_empty() {
        return Err(invalid("service.name", "give the service a name").into());
    }
    let team = teams(&ctx)
        .await?
        .into_iter()
        .find(|team| team.id == service.team_id.trim())
        .map(|team| team.id);
    let priority = if PRIORITIES.contains(&service.default_priority.as_str()) {
        service.default_priority.as_str()
    } else {
        "normal"
    };
    let mode = if MODES.contains(&service.execution_mode.as_str()) {
        service.execution_mode.as_str()
    } else {
        EXECUTION_ASSISTED
    };
    let knowledge = knowledge_enabled(&ctx) && !proposal.article.title.trim().is_empty();
    let mut tx = elevated.begin().await?;
    let mut pending = Vec::new();
    let (service_id, created) = match &existing {
        Some(found) => {
            let extra = service.ai_instructions.trim();
            if !extra.is_empty() {
                let instructions = match found.ai_instructions.as_deref().map(str::trim) {
                    Some(current) if !current.is_empty() => format!("{current}\n{extra}"),
                    _ => extra.to_owned(),
                };
                if let Some(commit) = elevated
                    .update_record_in_tx(
                        &mut tx,
                        SERVICE,
                        found.id,
                        json!({ "ai_instructions": instructions }),
                    )
                    .await?
                {
                    pending.push(commit);
                }
            }
            (found.id, false)
        }
        None => {
            let commit = elevated
                .create_record_in_tx(
                    &mut tx,
                    SERVICE,
                    json!({
                        "name": service.name.trim(),
                        "description": optional(&service.description),
                        "ai_instructions": optional(&service.ai_instructions),
                        "team_id": team,
                        "default_priority": priority,
                        "execution_mode": mode,
                        "required_info": joined(&service.required_info),
                        "task_templates": joined(&service.tasks),
                        "customer_requestable": false,
                        "audience": audience,
                    }),
                )
                .await?;
            let id = commit.record.record_id;
            pending.push(commit);
            (id, true)
        }
    };
    let mut article_id = None;
    if knowledge && let Some(publisher) = aphel_sdk::publication::publisher(elevated.services()) {
        let article = &proposal.article;
        let commit = elevated
            .create_record_in_tx(
                &mut tx,
                ARTICLE,
                json!({
                    "draft_title": truncate(article.title.trim(), 200),
                    "draft_summary": optional(&truncate(article.summary.trim(), 600)),
                    "draft_body": article.body.trim(),
                    "team_id": team,
                }),
            )
            .await?;
        let id = commit.record.record_id;
        pending.push(commit);
        publisher
            .publish_in_tx(
                &elevated,
                &mut tx,
                &RecordRef::new(RecordType::from_static(ARTICLE), id),
                PUBLISH_REASON,
            )
            .await?;
        article_id = Some(id.to_string());
    }
    MySqlEventPublisher::new()
        .publish(
            &mut tx,
            DomainEvent::new(
                Actor::from_scope(ctx.scope),
                aphel_sdk::ai_agents::RESUME_REQUESTED,
                chrono::Utc::now(),
            )
            .with_record(RecordRef::new(RecordType::from_static(TICKET), id))
            .with_payload(json!({ "reason": TAUGHT })),
        )
        .await?;
    tx.commit().await.map_err(AppError::from)?;
    for commit in pending {
        commit.committed(&elevated).await;
    }
    ctx.update_record(TICKET, id, json!({ "service_id": service_id.to_string() }))
        .await?;
    Ok(Json(Data::new(TeachResult {
        service_id: service_id.to_string(),
        service_created: created,
        article_id,
    })))
}

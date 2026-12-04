use serde_json::{Value, json};
use uuid::Uuid;

use crate::agents::model::{Agent, AgentInput, AgentResponse, MAX_STEPS};
use crate::agents::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::ai::AiTier;
use aphel_sdk::platform::application::query::Filter;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};

pub(crate) const INVALID_AGENT: &str = "ai_agents_invalid_agent";
pub(crate) const AGENT_NOT_FOUND: &str = "ai_agents_agent_not_found";
pub(crate) const AGENT_CHANGED: &str = "ai_agents_agent_changed";
pub(crate) const AGENT_RECORD_TYPE: &str = "ai_agents.agent";
const MAX_NAME_CHARS: usize = 120;
const MAX_INSTRUCTIONS_CHARS: usize = 4_000;
const CHAT_TIERS: [AiTier; 3] = [AiTier::Fast, AiTier::Strong, AiTier::LongContext];

pub(crate) fn not_found() -> AppError {
    AppError::not_found_code(AGENT_NOT_FOUND, "AI agent not found")
}

pub(crate) fn parse_id(id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id).map_err(|_| not_found())
}

pub(crate) fn tier_of(agent: &Agent) -> AiTier {
    AiTier::parse(&agent.tier)
        .filter(|tier| CHAT_TIERS.contains(tier))
        .unwrap_or(AiTier::Strong)
}

pub(crate) fn conditions_of(agent: &Agent) -> Option<Filter> {
    agent
        .conditions
        .clone()
        .and_then(|value| serde_json::from_value(value).ok())
}

pub(crate) async fn response(ctx: &Ctx<'_>, agent: Agent, locale: &str) -> AgentResponse {
    let record_label = ctx
        .registry()
        .require(&agent.record_type)
        .map(|definition| definition.plural_label(locale))
        .unwrap_or_else(|_| agent.record_type.clone());
    AgentResponse {
        id: agent.id.to_string(),
        name: agent.name,
        record_type: agent.record_type,
        record_label,
        instructions: agent.instructions,
        conditions: agent.conditions,
        tools: agent.tools,
        success_conditions: agent.success_conditions,
        requires_approval: agent.requires_approval,
        approval_scope: agent.approval_scope,
        max_steps: agent.max_steps,
        tier: agent.tier,
        position: agent.position,
        enabled: agent.enabled,
        version: agent.version,
    }
}

async fn validate(ctx: &Ctx<'_>, input: &AgentInput, id: Option<Uuid>) -> Result<(), AppError> {
    let mut violations = check(ctx.registry(), input);
    let name = input.name.trim();
    if violations.iter().all(|violation| violation.field != "name")
        && store::name_taken(ctx.pool(), name, id).await?
    {
        violations.push(FieldViolation::new(
            "name",
            "another agent already uses this name",
        ));
    }
    if violations.is_empty() {
        Ok(())
    } else {
        Err(AppError::invalid_fields_code(
            INVALID_AGENT,
            "invalid AI agent",
            violations,
        ))
    }
}

pub(crate) fn check(
    registry: &aphel_sdk::platform::application::fields::RecordTypeRegistry,
    input: &AgentInput,
) -> Vec<FieldViolation> {
    let mut violations = Vec::new();
    let name = input.name.trim();
    if name.is_empty() || name.chars().count() > MAX_NAME_CHARS {
        violations.push(FieldViolation::new(
            "name",
            format!("write a name with up to {MAX_NAME_CHARS} characters"),
        ));
    }
    if !registry
        .require(&input.record_type)
        .is_ok_and(|definition| definition.title_field.is_some())
    {
        violations.push(FieldViolation::new(
            "record_type",
            "choose a record type the agent will help with",
        ));
    }
    if input
        .instructions
        .as_deref()
        .is_some_and(|text| text.chars().count() > MAX_INSTRUCTIONS_CHARS)
    {
        violations.push(FieldViolation::new(
            "instructions",
            format!("write at most {MAX_INSTRUCTIONS_CHARS} characters"),
        ));
    }
    if !AiTier::parse(&input.tier).is_some_and(|tier| CHAT_TIERS.contains(&tier)) {
        violations.push(FieldViolation::new(
            "tier",
            "use fast, strong or long_context",
        ));
    }
    let available: Vec<&'static str> = aphel_sdk::platform::modules::app()
        .ai_tools()
        .iter()
        .map(|entry| entry.key)
        .collect();
    if let Some(unknown) = input
        .tools
        .iter()
        .find(|tool| !available.contains(&tool.as_str()))
    {
        violations.push(FieldViolation::new(
            "tools",
            format!("{unknown} is not a tool the AI can use; pick one from the list"),
        ));
    }
    for (field, value) in [
        ("conditions", &input.conditions),
        ("success_conditions", &input.success_conditions),
    ] {
        if let Some(conditions) = value.as_ref().filter(|value| !value.is_null())
            && serde_json::from_value::<Filter>(conditions.clone()).is_err()
        {
            violations.push(FieldViolation::new(
                field,
                "the conditions could not be read; build them again in the editor",
            ));
        }
    }
    if !crate::agents::model::APPROVAL_SCOPES.contains(&input.approval_scope.as_str()) {
        violations.push(FieldViolation::new(
            "approval_scope",
            "use writes or external",
        ));
    }
    if !(1..=MAX_STEPS).contains(&input.max_steps) {
        violations.push(FieldViolation::new(
            "max_steps",
            format!("use between 1 and {MAX_STEPS} steps"),
        ));
    }
    violations
}

pub(crate) fn snapshot(agent: Option<&Agent>) -> Value {
    agent
        .map(|agent| {
            json!({
                "name": agent.name,
                "record_type": agent.record_type,
                "instructions": agent.instructions,
                "conditions": agent.conditions,
                "tools": agent.tools,
                "success_conditions": agent.success_conditions,
                "requires_approval": agent.requires_approval,
                "approval_scope": agent.approval_scope,
                "max_steps": agent.max_steps,
                "tier": agent.tier,
                "position": agent.position,
                "enabled": agent.enabled,
            })
        })
        .unwrap_or(Value::Null)
}

async fn announce(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    event_type: &'static str,
    id: Uuid,
    before: Option<&Agent>,
    after: Option<&Agent>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(AGENT_RECORD_TYPE), id),
            event_type,
            payload: json!({ "agent_id": id.to_string() }),
            changes: vec![FieldChange::new("agent", snapshot(before), snapshot(after))],
            ip: None,
        },
    )
    .await
}

pub(crate) fn build(id: Uuid, input: AgentInput, version: u32) -> Agent {
    let mut tools = input.tools;
    tools.sort();
    tools.dedup();
    Agent {
        id,
        name: input.name.trim().to_owned(),
        record_type: input.record_type,
        instructions: input
            .instructions
            .map(|text| text.trim().to_owned())
            .filter(|text| !text.is_empty()),
        conditions: input.conditions.filter(|value| !value.is_null()),
        tools,
        success_conditions: input.success_conditions.filter(|value| !value.is_null()),
        requires_approval: input.requires_approval,
        approval_scope: input.approval_scope,
        max_steps: input.max_steps,
        tier: input.tier,
        position: input.position,
        enabled: input.enabled,
        version,
    }
}

pub(crate) async fn create(ctx: &Ctx<'_>, input: AgentInput) -> Result<Agent, AppError> {
    validate(ctx, &input, None).await?;
    let agent = build(Uuid::now_v7(), input, 1);
    let mut tx = ctx.begin().await?;
    store::insert_agent(&mut tx, &agent).await?;
    announce(
        ctx,
        &mut tx,
        "ai_agents.agent_created",
        agent.id,
        None,
        Some(&agent),
    )
    .await?;
    tx.commit().await?;
    Ok(agent)
}

pub(crate) async fn update(ctx: &Ctx<'_>, id: &str, input: AgentInput) -> Result<Agent, AppError> {
    let id = parse_id(id)?;
    let before = store::find_agent(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let version = input.version.unwrap_or(before.version);
    validate(ctx, &input, Some(id)).await?;
    let agent = build(id, input, version);
    let mut tx = ctx.begin().await?;
    if !store::update_agent(&mut tx, &agent).await? {
        return Err(AppError::conflict_code(
            AGENT_CHANGED,
            "someone changed this agent in the meantime; reload it and try again",
        ));
    }
    announce(
        ctx,
        &mut tx,
        "ai_agents.agent_updated",
        id,
        Some(&before),
        Some(&agent),
    )
    .await?;
    tx.commit().await?;
    Ok(Agent {
        version: version + 1,
        ..agent
    })
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: &str) -> Result<(), AppError> {
    let id = parse_id(id)?;
    let before = store::find_agent(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let mut tx = ctx.begin().await?;
    if !store::delete_agent(&mut tx, id).await? {
        return Err(not_found());
    }
    announce(
        ctx,
        &mut tx,
        "ai_agents.agent_deleted",
        id,
        Some(&before),
        None,
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

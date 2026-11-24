use std::collections::HashSet;

use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{Flow, FlowDefinition, FlowInput, OptionAction};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::platform::application::query::Filter;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};

pub(crate) const INVALID_FLOW: &str = "bots_invalid_flow";
pub(crate) const FLOW_NOT_FOUND: &str = "bots_flow_not_found";
pub(crate) const FLOW_CHANGED: &str = "bots_flow_changed";
pub(crate) const FLOW_RECORD_TYPE: &str = "bots.flow";
const MAX_NAME: usize = 120;
const MAX_TEXT: usize = 1_000;
const MAX_LABEL: usize = 72;
const MAX_KEY: usize = 64;
const MAX_OPTIONS: usize = 10;

pub(crate) fn not_found() -> AppError {
    AppError::not_found_code(FLOW_NOT_FOUND, "bot flow not found")
}

fn text_ok(text: &str, max: usize) -> bool {
    !text.trim().is_empty() && text.chars().count() <= max
}

fn key_ok(key: &str) -> bool {
    !key.is_empty()
        && key.len() <= MAX_KEY
        && key
            .chars()
            .all(|char| char.is_ascii_alphanumeric() || char == '_' || char == '-')
}

async fn validate(
    ctx: &Ctx<'_>,
    input: &FlowInput,
    id: Option<Uuid>,
) -> Result<Vec<Uuid>, AppError> {
    let mut violations = Vec::new();
    let mut push =
        |field: String, message: &str| violations.push(FieldViolation::new(field, message));
    let name = input.name.trim();
    if !text_ok(name, MAX_NAME) {
        push("name".into(), "write a name with up to 120 characters");
    } else if store::name_taken(ctx.pool(), name, id).await? {
        push("name".into(), "another bot already uses this name");
    }
    let mut channels = Vec::new();
    for raw in &input.channel_ids {
        match Uuid::parse_str(raw) {
            Ok(channel) => channels.push(channel),
            Err(_) => push("channel_ids".into(), "choose channels from the list"),
        }
    }
    let agents: Option<HashSet<Uuid>> = match aphel_sdk::ai_agents::conversations(ctx.services()) {
        Some(service) => Some(
            service
                .agents(ctx)
                .await?
                .into_iter()
                .map(|agent| agent.id)
                .collect(),
        ),
        None => None,
    };
    violations.extend(check_definition(&input.definition, &|id| match &agents {
        None => Some("turn on the AI agents module to talk with an agent"),
        Some(found) if !found.contains(&id) => Some("choose an active AI agent"),
        Some(_) => None,
    }));
    if violations.is_empty() {
        Ok(channels)
    } else {
        Err(AppError::invalid_fields_code(
            INVALID_FLOW,
            "invalid bot",
            violations,
        ))
    }
}

fn snapshot(flow: Option<&Flow>) -> Value {
    flow.map(|flow| {
        json!({
            "name": flow.name,
            "channel_ids": flow.channel_ids,
            "definition": flow.definition,
            "position": flow.position,
            "enabled": flow.enabled,
        })
    })
    .unwrap_or(Value::Null)
}

async fn announce(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    event_type: &'static str,
    id: Uuid,
    before: Option<&Flow>,
    after: Option<&Flow>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(FLOW_RECORD_TYPE), id),
            event_type,
            payload: json!({ "flow_id": id.to_string() }),
            changes: vec![FieldChange::new("flow", snapshot(before), snapshot(after))],
            ip: None,
        },
    )
    .await
}

pub(crate) fn clean(definition: FlowDefinition) -> FlowDefinition {
    FlowDefinition {
        greeting: definition
            .greeting
            .map(|greeting| greeting.trim().to_owned())
            .filter(|greeting| !greeting.is_empty()),
        handoff_keywords: definition
            .handoff_keywords
            .into_iter()
            .map(|keyword| keyword.trim().to_lowercase())
            .filter(|keyword| !keyword.is_empty())
            .collect(),
        profiles: definition
            .profiles
            .into_iter()
            .map(|mut profile| {
                profile.condition = profile.condition.filter(|value| !value.is_null());
                profile
            })
            .collect(),
        ..definition
    }
}

pub(crate) async fn create(ctx: &Ctx<'_>, input: FlowInput) -> Result<Flow, AppError> {
    let channels = validate(ctx, &input, None).await?;
    let flow = Flow {
        id: Uuid::now_v7(),
        name: input.name.trim().to_owned(),
        channel_ids: channels,
        definition: clean(input.definition),
        position: input.position,
        enabled: input.enabled,
        version: 1,
    };
    let mut tx = ctx.begin().await?;
    store::insert_flow(&mut tx, &flow).await?;
    announce(
        ctx,
        &mut tx,
        "bots.flow_created",
        flow.id,
        None,
        Some(&flow),
    )
    .await?;
    tx.commit().await?;
    Ok(flow)
}

pub(crate) async fn update(ctx: &Ctx<'_>, id: &str, input: FlowInput) -> Result<Flow, AppError> {
    let id = Uuid::parse_str(id).map_err(|_| not_found())?;
    let before = store::find_flow(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let channels = validate(ctx, &input, Some(id)).await?;
    let version = input.version.unwrap_or(before.version);
    let flow = Flow {
        id,
        name: input.name.trim().to_owned(),
        channel_ids: channels,
        definition: clean(input.definition),
        position: input.position,
        enabled: input.enabled,
        version,
    };
    let mut tx = ctx.begin().await?;
    if !store::update_flow(&mut tx, &flow).await? {
        return Err(AppError::conflict_code(
            FLOW_CHANGED,
            "someone changed this bot in the meantime; reload it and try again",
        ));
    }
    announce(
        ctx,
        &mut tx,
        "bots.flow_updated",
        id,
        Some(&before),
        Some(&flow),
    )
    .await?;
    tx.commit().await?;
    Ok(Flow {
        version: version + 1,
        ..flow
    })
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: &str) -> Result<(), AppError> {
    let id = Uuid::parse_str(id).map_err(|_| not_found())?;
    let before = store::find_flow(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let mut tx = ctx.begin().await?;
    if !store::delete_flow(&mut tx, id).await? {
        return Err(not_found());
    }
    announce(ctx, &mut tx, "bots.flow_deleted", id, Some(&before), None).await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) fn check_definition(
    definition: &FlowDefinition,
    agent: &dyn Fn(Uuid) -> Option<&'static str>,
) -> Vec<FieldViolation> {
    let mut violations = Vec::new();
    let mut push =
        |field: String, message: &str| violations.push(FieldViolation::new(field, message));
    if !text_ok(&definition.fallback, MAX_TEXT) {
        push(
            "definition.fallback".into(),
            "write what the bot says when it does not understand",
        );
    }
    if !text_ok(&definition.handoff_message, MAX_TEXT) {
        push(
            "definition.handoff_message".into(),
            "write what the bot says before passing to a person",
        );
    }
    if definition
        .greeting
        .as_deref()
        .is_some_and(|greeting| greeting.chars().count() > MAX_TEXT)
    {
        push(
            "definition.greeting".into(),
            "write at most 1000 characters",
        );
    }
    if !(1..=5).contains(&definition.max_misses) {
        push("definition.max_misses".into(), "use a number from 1 to 5");
    }
    if !(5..=1_440).contains(&definition.idle_minutes) {
        push(
            "definition.idle_minutes".into(),
            "use between 5 minutes and 24 hours",
        );
    }
    let menus: HashSet<&str> = definition
        .menus
        .iter()
        .map(|menu| menu.key.as_str())
        .collect();
    if definition.menus.is_empty() {
        push("definition.menus".into(), "create at least one menu");
    }
    if menus.len() != definition.menus.len() {
        push("definition.menus".into(), "two menus have the same key");
    }
    for (index, menu) in definition.menus.iter().enumerate() {
        let base = format!("definition.menus.{index}");
        if !key_ok(&menu.key) {
            push(format!("{base}.key"), "use letters, numbers, - or _");
        }
        if !text_ok(&menu.text, MAX_TEXT) {
            push(format!("{base}.text"), "write the menu message");
        }
        if menu.options.is_empty() || menu.options.len() > MAX_OPTIONS {
            push(format!("{base}.options"), "a menu has from 1 to 10 options");
        }
        let keys: HashSet<&str> = menu
            .options
            .iter()
            .map(|option| option.key.as_str())
            .collect();
        if keys.len() != menu.options.len() {
            push(format!("{base}.options"), "two options have the same key");
        }
        for (position, option) in menu.options.iter().enumerate() {
            let field = format!("{base}.options.{position}");
            if !key_ok(&option.key) {
                push(format!("{field}.key"), "use letters, numbers, - or _");
            }
            if !text_ok(&option.label, MAX_LABEL) {
                push(
                    format!("{field}.label"),
                    "write a label with up to 72 characters",
                );
            }
            match &option.action {
                OptionAction::Menu { menu: target } if !menus.contains(target.as_str()) => {
                    push(format!("{field}.action"), "choose a menu that exists");
                }
                OptionAction::Message { text, .. } if !text_ok(text, MAX_TEXT) => {
                    push(format!("{field}.action"), "write the message to send");
                }
                OptionAction::Agent { agent_id, .. } => {
                    if let Some(message) = agent(*agent_id) {
                        push(format!("{field}.action"), message);
                    }
                }
                _ => {}
            }
        }
    }
    if definition.profiles.is_empty() {
        push("definition.profiles".into(), "create at least one profile");
    }
    let profiles: HashSet<&str> = definition
        .profiles
        .iter()
        .map(|profile| profile.key.as_str())
        .collect();
    if profiles.len() != definition.profiles.len() {
        push(
            "definition.profiles".into(),
            "two profiles have the same key",
        );
    }
    for (index, profile) in definition.profiles.iter().enumerate() {
        let base = format!("definition.profiles.{index}");
        if !key_ok(&profile.key) {
            push(format!("{base}.key"), "use letters, numbers, - or _");
        }
        if !text_ok(&profile.name, MAX_LABEL) {
            push(format!("{base}.name"), "write the profile name");
        }
        if !menus.contains(profile.menu.as_str()) {
            push(
                format!("{base}.menu"),
                "choose the menu this profile starts with",
            );
        }
        if let Some(condition) = profile.condition.as_ref().filter(|value| !value.is_null())
            && serde_json::from_value::<Filter>(condition.clone()).is_err()
        {
            push(
                format!("{base}.condition"),
                "the condition could not be read; build it again",
            );
        }
    }
    violations
}

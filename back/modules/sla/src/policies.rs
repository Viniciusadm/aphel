use std::collections::{BTreeMap, BTreeSet};

use chrono::{DateTime, Utc};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{Policy, Target};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{
    Actor, AuditEntry, AuditLog, DomainEvent, EventPublisher, FieldChange, RecordRef, RecordType,
    ensure_version,
};
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::sla::METRICS;
use aphel_sdk::workflow::{StageKind, WorkflowReader, WorkflowTraits};

pub(crate) const POLICY_NOT_FOUND: &str = "sla_policy_not_found";
pub(crate) const POLICY_NAME_TAKEN: &str = "sla_policy_name_taken";
pub(crate) const TOO_MANY_POLICIES: &str = "too_many_sla_policies";
const POLICY_RECORD: RecordType = RecordType::from_static("sla.policy");
const MAX_POLICIES: i64 = 200;
const MAX_RULE_FIELDS: usize = 20;
const MAX_RULE_VALUES: usize = 100;
const MAX_TARGET_MINUTES: u32 = 525_600;

#[derive(Debug, Default)]
pub(crate) struct PolicyInput {
    pub(crate) name: Option<String>,
    pub(crate) record_type: Option<String>,
    pub(crate) match_rules: Option<BTreeMap<String, Vec<String>>>,
    pub(crate) calendar_id: Option<Option<String>>,
    pub(crate) paused_stage_ids: Option<Vec<String>>,
    pub(crate) targets: Option<Vec<Target>>,
    pub(crate) position: Option<i32>,
    pub(crate) is_active: Option<bool>,
    pub(crate) expected_updated_at: Option<DateTime<Utc>>,
}

fn not_found() -> AppError {
    AppError::not_found_code(POLICY_NOT_FOUND, "SLA policy not found")
}

fn snapshot(policy: &Policy) -> Value {
    json!({
        "name": policy.name,
        "record_type": policy.record_type,
        "match_rules": policy.match_rules,
        "calendar_id": policy.calendar_id.map(|id| id.to_string()),
        "paused_stage_ids": policy.paused_stage_ids.iter().map(ToString::to_string).collect::<Vec<_>>(),
        "targets": policy.targets,
        "position": policy.position,
        "is_active": policy.is_active,
    })
}

fn diff(before: Option<&Policy>, after: Option<&Policy>) -> Vec<FieldChange> {
    let empty = json!({});
    let old = before.map(snapshot).unwrap_or_else(|| empty.clone());
    let new = after.map(snapshot).unwrap_or(empty);
    let keys: BTreeSet<&String> = old
        .as_object()
        .into_iter()
        .chain(new.as_object())
        .flat_map(|object| object.keys())
        .collect();
    keys.into_iter()
        .filter_map(|key| {
            let from = old.get(key).cloned().unwrap_or(Value::Null);
            let to = new.get(key).cloned().unwrap_or(Value::Null);
            (from != to).then(|| FieldChange {
                field: key.clone(),
                old: from,
                new: to,
            })
        })
        .collect()
}

async fn record_change(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::transaction::Tx,
    action: &str,
    id: Uuid,
    changes: Vec<FieldChange>,
) -> Result<(), AppError> {
    let now = ctx.now();
    let actor = Actor::from_scope(ctx.scope);
    let record = RecordRef::new(POLICY_RECORD, id);
    ctx.events()
        .publish(
            tx,
            DomainEvent::new(actor.clone(), action, now)
                .with_record(record.clone())
                .with_payload(json!({ "policy_id": id.to_string() })),
        )
        .await?;
    ctx.audit()
        .record(
            tx,
            AuditEntry::new(actor, action, now)
                .with_record(record)
                .with_changes(changes),
        )
        .await
}

async fn validate(ctx: &Ctx<'_>, policy: &Policy) -> Result<(), AppError> {
    let mut violations = Vec::new();
    let mut fail =
        |field: &str, message: &str| violations.push(FieldViolation::new(field, message));
    let name_length = policy.name.chars().count();
    if name_length == 0 || name_length > 140 {
        fail("name", "must have between 1 and 140 characters");
    }
    let definition = ctx
        .registry()
        .get(&RecordType::parse(policy.record_type.clone())?);
    let staged =
        definition.is_some_and(|definition| definition.capabilities.stage_mapping().is_some());
    if !staged {
        fail("record_type", "must be a kind of record with stages");
    }
    if policy.match_rules.len() > MAX_RULE_FIELDS
        || policy
            .match_rules
            .values()
            .any(|values| values.len() > MAX_RULE_VALUES)
    {
        fail("match_rules", "too many fields or values");
    }
    if let Some(definition) = definition
        && policy.match_rules.keys().any(|field| {
            !definition
                .system_fields
                .iter()
                .any(|known| known.key.as_str() == field)
        })
    {
        fail("match_rules", "every rule must name a field of the record");
    }
    if policy.targets.is_empty() {
        fail("targets", "add at least one target");
    }
    let mut metrics = BTreeSet::new();
    for (index, target) in policy.targets.iter().enumerate() {
        let path = format!("targets.{index}");
        if !METRICS.contains(&target.metric.as_str()) || !metrics.insert(target.metric.clone()) {
            fail(&format!("{path}.metric"), "unknown or repeated metric");
        }
        if target.minutes == 0 || target.minutes > MAX_TARGET_MINUTES {
            fail(
                &format!("{path}.minutes"),
                "must be between 1 minute and 1 year",
            );
        }
        if target.warning_percent == 0
            || target.warning_percent >= target.critical_percent
            || target.critical_percent > 100
        {
            fail(
                &format!("{path}.warning_percent"),
                "attention must be above 0 and below the critical level, which is at most 100",
            );
        }
    }
    if staged {
        let workflow = WorkflowReader::of(ctx)?;
        let pipelines = workflow.list_pipelines(&policy.record_type).await?;
        let ids: Vec<Uuid> = pipelines.iter().map(|pipeline| pipeline.id).collect();
        let stages = workflow.stages_for_pipelines(&ids).await?;
        for (index, stage) in policy.paused_stage_ids.iter().enumerate() {
            if !stages
                .iter()
                .any(|known| known.id == *stage && known.kind == StageKind::Open)
            {
                fail(
                    &format!("paused_stage_ids.{index}"),
                    "must be an open stage of this kind of record",
                );
            }
        }
    }
    if violations.is_empty() {
        Ok(())
    } else {
        Err(AppError::invalid_fields("invalid SLA policy", violations))
    }
}

fn parse_ids(values: Vec<String>, field: &str) -> Result<Vec<Uuid>, AppError> {
    values
        .into_iter()
        .enumerate()
        .map(|(index, value)| {
            Uuid::parse_str(value.trim()).map_err(|_| {
                AppError::invalid_fields(
                    "invalid SLA policy",
                    vec![FieldViolation::new(
                        format!("{field}.{index}"),
                        "must be an id",
                    )],
                )
            })
        })
        .collect()
}

fn apply(policy: &mut Policy, input: PolicyInput) -> Result<(), AppError> {
    if let Some(name) = input.name {
        policy.name = name.trim().to_owned();
    }
    if let Some(record_type) = input.record_type {
        policy.record_type = record_type.trim().to_owned();
    }
    if let Some(rules) = input.match_rules {
        policy.match_rules = rules
            .into_iter()
            .map(|(field, values)| {
                let values = values
                    .into_iter()
                    .map(|value| value.trim().to_owned())
                    .filter(|value| !value.is_empty())
                    .collect::<BTreeSet<_>>()
                    .into_iter()
                    .collect();
                (field.trim().to_owned(), values)
            })
            .collect();
    }
    if let Some(calendar) = input.calendar_id {
        policy.calendar_id = match calendar
            .as_deref()
            .map(str::trim)
            .filter(|id| !id.is_empty())
        {
            Some(id) => Some(parse_ids(vec![id.to_owned()], "calendar_id")?[0]),
            None => None,
        };
    }
    if let Some(stages) = input.paused_stage_ids {
        policy.paused_stage_ids = parse_ids(stages, "paused_stage_ids")?;
    }
    if let Some(targets) = input.targets {
        policy.targets = targets;
    }
    if let Some(position) = input.position {
        policy.position = position;
    }
    if let Some(active) = input.is_active {
        policy.is_active = active;
    }
    Ok(())
}

fn require_manage(ctx: &Ctx<'_>) -> Result<(), AppError> {
    ctx.scope.require(&Permission::SETTINGS_MANAGE).map(|_| ())
}

pub(crate) async fn list(ctx: &Ctx<'_>) -> Result<Vec<Policy>, AppError> {
    require_manage(ctx)?;
    store::policies(ctx.pool()).await
}

pub(crate) async fn create(ctx: &Ctx<'_>, input: PolicyInput) -> Result<Policy, AppError> {
    require_manage(ctx)?;
    if store::count_policies(ctx.pool()).await? >= MAX_POLICIES {
        return Err(AppError::validation_code(
            TOO_MANY_POLICIES,
            format!("at most {MAX_POLICIES} SLA policies"),
        ));
    }
    let now = ctx.now();
    let mut policy = Policy {
        id: Uuid::now_v7(),
        name: String::new(),
        record_type: String::new(),
        match_rules: BTreeMap::new(),
        calendar_id: None,
        paused_stage_ids: Vec::new(),
        targets: Vec::new(),
        position: 0,
        is_active: true,
        created_at: now,
        updated_at: now,
    };
    apply(&mut policy, input)?;
    save(ctx, None, policy).await
}

pub(crate) async fn update(
    ctx: &Ctx<'_>,
    id: &str,
    input: PolicyInput,
) -> Result<Policy, AppError> {
    require_manage(ctx)?;
    let id = Uuid::parse_str(id.trim()).map_err(|_| not_found())?;
    let before = store::find_policy(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    ensure_version(input.expected_updated_at, before.updated_at)?;
    let mut policy = before.clone();
    apply(&mut policy, input)?;
    policy.updated_at = ctx.now();
    save(ctx, Some(before), policy).await
}

async fn save(ctx: &Ctx<'_>, before: Option<Policy>, policy: Policy) -> Result<Policy, AppError> {
    validate(ctx, &policy).await?;
    if store::name_taken(ctx.pool(), &policy.name, Some(policy.id)).await? {
        return Err(AppError::conflict_code(
            POLICY_NAME_TAKEN,
            "another SLA policy has this name",
        ));
    }
    let changes = diff(before.as_ref(), Some(&policy));
    let mut tx = ctx.begin().await?;
    store::save_policy(&mut tx, &policy).await?;
    let action = if before.is_some() {
        "sla_policy.updated"
    } else {
        "sla_policy.created"
    };
    record_change(ctx, &mut tx, action, policy.id, changes).await?;
    tx.commit().await?;
    Ok(policy)
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: &str) -> Result<(), AppError> {
    require_manage(ctx)?;
    let id = Uuid::parse_str(id.trim()).map_err(|_| not_found())?;
    let before = store::find_policy(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    let mut tx = ctx.begin().await?;
    if store::delete_policy(&mut tx, id).await? {
        record_change(
            ctx,
            &mut tx,
            "sla_policy.deleted",
            id,
            diff(Some(&before), None),
        )
        .await?;
    }
    tx.commit().await?;
    Ok(())
}

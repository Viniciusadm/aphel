use chrono::Utc;
use serde_json::json;
use uuid::Uuid;

use crate::knowledge::TEACH;
use crate::knowledge::model::{
    Change, KnowledgeRuleInput, KnowledgeRuleResponse, Rule, RuleChangeResponse,
    RuleSnapshotResponse, Snapshot,
};
use crate::knowledge::scopes::Labels;
use crate::knowledge::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::ai_knowledge::SCOPE_ALL;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::database::transaction::Tx;

pub(crate) const RULE_NOT_FOUND: &str = "ai_knowledge_rule_not_found";
pub(crate) const INVALID_RULE: &str = "ai_knowledge_invalid_rule";
pub(crate) const CONFIRM_SCOPE: &str = "ai_knowledge_confirm_scope";
pub(crate) const CHANGE_NOT_FOUND: &str = "ai_knowledge_change_not_found";
pub(crate) const CHANGED_SINCE: &str = "ai_knowledge_changed_since";
pub(crate) const RULE_RECORD_TYPE: &str = "ai_knowledge.rule";
pub(crate) const RULE_CHANGED: &str = "ai_knowledge.rule_changed";
pub(crate) const CREATED: &str = "created";
pub(crate) const UPDATED: &str = "updated";
pub(crate) const REMOVED: &str = "removed";
pub(crate) const RESTORED: &str = "restored";
pub(crate) const MAX_TEXT_CHARS: usize = 1_000;
const MIN_TEXT_CHARS: usize = 5;

fn not_found() -> AppError {
    AppError::not_found_code(RULE_NOT_FOUND, "the rule does not exist")
}

fn invalid(field: &str, message: impl Into<String>) -> AppError {
    AppError::invalid_fields_code(
        INVALID_RULE,
        "invalid rule",
        vec![FieldViolation::new(field, message)],
    )
}

pub(crate) fn parse_id(id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id.trim()).map_err(|_| not_found())
}

fn actor(ctx: &Ctx<'_>) -> Option<String> {
    (!ctx.scope.is_system()).then(|| ctx.scope.user_id().as_str().to_owned())
}

pub(crate) fn check(
    labels: &Labels,
    text: &str,
    scope_kind: &str,
    scope_id: &str,
) -> Result<Snapshot, AppError> {
    let text = text.trim().to_owned();
    let length = text.chars().count();
    if !(MIN_TEXT_CHARS..=MAX_TEXT_CHARS).contains(&length) {
        return Err(invalid(
            "text",
            format!("write between {MIN_TEXT_CHARS} and {MAX_TEXT_CHARS} characters"),
        ));
    }
    if scope_kind != SCOPE_ALL && labels.find(scope_kind, scope_id).is_none() {
        return Err(invalid("scope_id", "choose where the rule applies"));
    }
    Ok(Snapshot {
        text,
        scope_kind: scope_kind.to_owned(),
        scope_id: if scope_kind == SCOPE_ALL {
            String::new()
        } else {
            scope_id.to_owned()
        },
    })
}

fn checked(labels: &Labels, input: &KnowledgeRuleInput) -> Result<Snapshot, AppError> {
    let value = check(
        labels,
        &input.text,
        input.scope_kind.trim(),
        input.scope_id.as_deref().unwrap_or_default().trim(),
    )?;
    if value.scope_kind == SCOPE_ALL && !input.confirmed {
        return Err(AppError::conflict_code(
            CONFIRM_SCOPE,
            "the rule applies to every AI task; confirm it",
        ));
    }
    Ok(value)
}

struct Recorded<'a> {
    rule_id: Uuid,
    action: &'a str,
    before: Option<Snapshot>,
    after: Option<Snapshot>,
    scope_label: String,
}

async fn record(ctx: &Ctx<'_>, tx: &mut Tx, change: Recorded<'_>) -> Result<(), AppError> {
    let by = actor(ctx);
    let now = Utc::now();
    store::insert_change(
        tx,
        &Change {
            id: Uuid::now_v7(),
            rule_id: change.rule_id,
            action: change.action.to_owned(),
            before: change.before.clone(),
            after: change.after.clone(),
            changed_by: by.clone(),
            created_at: now,
        },
    )
    .await?;
    let recipients: Vec<String> = store::administrators(tx)
        .await?
        .into_iter()
        .filter(|id| by.as_deref() != Some(id.as_str()))
        .collect();
    let text = change
        .after
        .as_ref()
        .or(change.before.as_ref())
        .map(|value| value.text.clone())
        .unwrap_or_default();
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::parse(RULE_RECORD_TYPE)?, change.rule_id),
            event_type: RULE_CHANGED,
            payload: json!({
                "action": change.action,
                "text": text,
                "scope": change.scope_label,
                "recipients": recipients,
            }),
            changes: vec![FieldChange::new(
                "rule",
                json!(change.before),
                json!(change.after),
            )],
            ip: None,
        },
    )
    .await
}

fn label(labels: &Labels, value: &Snapshot) -> String {
    labels
        .describe(&value.scope_kind, &value.scope_id)
        .unwrap_or_default()
}

pub(crate) async fn source(
    ctx: &Ctx<'_>,
    record_type: Option<&str>,
    record_id: Option<&str>,
) -> Option<(String, String)> {
    let (record_type, record_id) = (record_type?, record_id?);
    aphel_sdk::records::accessible_record(
        ctx,
        record_type,
        record_id,
        aphel_sdk::records::RecordAccess::Read,
    )
    .await
    .ok()
    .map(|record| {
        (
            record.record_type.as_str().to_owned(),
            record.record_id.to_string(),
        )
    })
}

pub(crate) async fn create(
    ctx: &Ctx<'_>,
    input: KnowledgeRuleInput,
) -> Result<KnowledgeRuleResponse, AppError> {
    ctx.scope.require(&TEACH)?;
    let labels = Labels::load(ctx).await?;
    let value = checked(&labels, &input)?;
    let origin = source(
        ctx,
        input.record_type.as_deref(),
        input.record_id.as_deref(),
    )
    .await;
    let now = Utc::now();
    let rule = Rule {
        id: Uuid::now_v7(),
        text: value.text.clone(),
        scope_kind: value.scope_kind.clone(),
        scope_id: value.scope_id.clone(),
        package_key: None,
        source_record_type: origin.as_ref().map(|origin| origin.0.clone()),
        source_record_id: origin.map(|origin| origin.1),
        created_by: actor(ctx),
        updated_by: actor(ctx),
        used_count: 0,
        last_used_at: None,
        created_at: now,
        updated_at: now,
        removed: false,
    };
    let mut tx = ctx.begin().await?;
    store::insert(&mut tx, &rule).await?;
    record(
        ctx,
        &mut tx,
        Recorded {
            rule_id: rule.id,
            action: CREATED,
            before: None,
            scope_label: label(&labels, &value),
            after: Some(value),
        },
    )
    .await?;
    tx.commit().await?;
    find(ctx, rule.id).await
}

async fn existing(ctx: &Ctx<'_>, id: Uuid) -> Result<Rule, AppError> {
    store::find(ctx.pool(), id)
        .await?
        .filter(|rule| !rule.removed)
        .ok_or_else(not_found)
}

pub(crate) async fn update(
    ctx: &Ctx<'_>,
    id: &str,
    input: KnowledgeRuleInput,
) -> Result<KnowledgeRuleResponse, AppError> {
    ctx.scope.require(&TEACH)?;
    let rule = existing(ctx, parse_id(id)?).await?;
    let labels = Labels::load(ctx).await?;
    let value = checked(&labels, &input)?;
    let before = rule.snapshot();
    if before != value {
        let mut tx = ctx.begin().await?;
        store::write(&mut tx, rule.id, &value, actor(ctx).as_deref(), Utc::now()).await?;
        record(
            ctx,
            &mut tx,
            Recorded {
                rule_id: rule.id,
                action: UPDATED,
                before: Some(before),
                scope_label: label(&labels, &value),
                after: Some(value),
            },
        )
        .await?;
        tx.commit().await?;
    }
    find(ctx, rule.id).await
}

pub(crate) async fn remove(ctx: &Ctx<'_>, id: &str) -> Result<(), AppError> {
    ctx.scope.require(&TEACH)?;
    let rule = existing(ctx, parse_id(id)?).await?;
    let labels = Labels::load(ctx).await?;
    let before = rule.snapshot();
    let mut tx = ctx.begin().await?;
    store::remove(&mut tx, rule.id, actor(ctx).as_deref(), Utc::now()).await?;
    record(
        ctx,
        &mut tx,
        Recorded {
            rule_id: rule.id,
            action: REMOVED,
            scope_label: label(&labels, &before),
            before: Some(before),
            after: None,
        },
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn undo(ctx: &Ctx<'_>, change_id: &str) -> Result<(), AppError> {
    ctx.scope.require(&TEACH)?;
    let missing = || AppError::not_found_code(CHANGE_NOT_FOUND, "the change does not exist");
    let id = Uuid::parse_str(change_id.trim()).map_err(|_| missing())?;
    let change = store::find_change(ctx.pool(), id)
        .await?
        .ok_or_else(missing)?;
    if store::latest_change(ctx.pool(), change.rule_id)
        .await?
        .as_deref()
        != Some(change.id.to_string().as_str())
    {
        return Err(AppError::conflict_code(
            CHANGED_SINCE,
            "the rule changed after this; undo the latest change first",
        ));
    }
    let labels = Labels::load(ctx).await?;
    let by = actor(ctx);
    let mut tx = ctx.begin().await?;
    match &change.before {
        Some(value) => {
            store::write(&mut tx, change.rule_id, value, by.as_deref(), Utc::now()).await?
        }
        None => store::remove(&mut tx, change.rule_id, by.as_deref(), Utc::now()).await?,
    }
    let shown = change.before.as_ref().or(change.after.as_ref());
    record(
        ctx,
        &mut tx,
        Recorded {
            rule_id: change.rule_id,
            action: RESTORED,
            scope_label: shown.map(|value| label(&labels, value)).unwrap_or_default(),
            before: change.after,
            after: change.before,
        },
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

async fn responses(
    ctx: &Ctx<'_>,
    labels: &Labels,
    rules: Vec<Rule>,
) -> Result<Vec<KnowledgeRuleResponse>, AppError> {
    let people: Vec<String> = rules
        .iter()
        .flat_map(|rule| [&rule.created_by, &rule.updated_by])
        .flatten()
        .cloned()
        .collect();
    let names = store::user_names(ctx.pool(), &people).await?;
    let name = |id: &Option<String>| id.as_ref().and_then(|id| names.get(id).cloned());
    Ok(rules
        .into_iter()
        .map(|rule| {
            let described = labels.describe(&rule.scope_kind, &rule.scope_id);
            KnowledgeRuleResponse {
                id: rule.id.to_string(),
                text: rule.text,
                scope_kind: rule.scope_kind,
                scope_id: Some(rule.scope_id).filter(|id| !id.is_empty()),
                scope_missing: described.is_none(),
                scope_label: described.unwrap_or_default(),
                from_package: rule.package_key.is_some(),
                source_record_type: rule.source_record_type,
                source_record_id: rule.source_record_id,
                created_by_name: name(&rule.created_by),
                updated_by_name: name(&rule.updated_by),
                created_by: rule.created_by,
                used_count: rule.used_count,
                last_used_at: rule.last_used_at,
                created_at: rule.created_at,
                updated_at: rule.updated_at,
            }
        })
        .collect())
}

pub(crate) async fn find(ctx: &Ctx<'_>, id: Uuid) -> Result<KnowledgeRuleResponse, AppError> {
    let rule = existing(ctx, id).await?;
    let labels = Labels::load(ctx).await?;
    responses(ctx, &labels, vec![rule])
        .await?
        .pop()
        .ok_or_else(not_found)
}

pub(crate) async fn list(ctx: &Ctx<'_>) -> Result<Vec<KnowledgeRuleResponse>, AppError> {
    ctx.scope.require(&TEACH)?;
    let labels = Labels::load(ctx).await?;
    let mut rules = store::active(ctx.pool()).await?;
    rules.reverse();
    responses(ctx, &labels, rules).await
}

pub(crate) async fn changes(
    ctx: &Ctx<'_>,
    rule_id: Option<&str>,
    limit: u32,
) -> Result<Vec<RuleChangeResponse>, AppError> {
    ctx.scope.require(&TEACH)?;
    let rule_id = rule_id.map(parse_id).transpose()?;
    let found = store::changes(ctx.pool(), rule_id, limit).await?;
    let labels = Labels::load(ctx).await?;
    let people: Vec<String> = found
        .iter()
        .filter_map(|change| change.changed_by.clone())
        .collect();
    let names = store::user_names(ctx.pool(), &people).await?;
    let shown = |value: Option<Snapshot>| {
        value.map(|value| RuleSnapshotResponse {
            scope_label: label(&labels, &value),
            text: value.text,
        })
    };
    let mut seen = std::collections::BTreeSet::new();
    Ok(found
        .into_iter()
        .map(|change| RuleChangeResponse {
            can_undo: seen.insert(change.rule_id),
            id: change.id.to_string(),
            rule_id: change.rule_id.to_string(),
            action: change.action,
            before: shown(change.before),
            after: shown(change.after),
            changed_by_name: change
                .changed_by
                .as_ref()
                .and_then(|id| names.get(id).cloned()),
            created_at: change.created_at,
        })
        .collect())
}

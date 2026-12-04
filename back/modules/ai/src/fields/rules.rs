use std::collections::BTreeMap;

use serde_json::json;
use uuid::Uuid;

use crate::fields::model::{
    FieldChoice, RecordTypeChoice, Rule, RuleInput, RuleResponse, StoredRule,
};
use crate::fields::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::ai_fields::{AiFieldDefault, AiFieldKind};
use aphel_sdk::party::{ContactPointKind, PartyTraits};
use aphel_sdk::platform::application::fields::{EntityDefinition, ResolvedField};
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::fields::FieldType;

pub(crate) const INVALID_RULE: &str = "ai_fields_invalid_rule";
pub(crate) const RULE_NOT_FOUND: &str = "ai_fields_rule_not_found";
pub(crate) const RULE_RECORD_TYPE: &str = "ai_fields.rule";
const MAX_INSTRUCTIONS_CHARS: usize = 2_000;

pub(crate) fn defaults(ctx: &Ctx<'_>) -> Vec<AiFieldDefault> {
    ctx.app()
        .contributions::<AiFieldDefault>()
        .into_iter()
        .map(|item| (*item).clone())
        .collect()
}

pub(crate) async fn effective(
    ctx: &Ctx<'_>,
    record_type: Option<&str>,
) -> Result<Vec<Rule>, AppError> {
    let stored = store::rules(ctx.pool(), record_type).await?;
    let mut rules: BTreeMap<(String, String), Rule> = BTreeMap::new();
    for default in defaults(ctx)
        .into_iter()
        .filter(|default| record_type.is_none_or(|wanted| wanted == default.record_type))
        .filter(|default| ctx.registry().require(default.record_type).is_ok())
    {
        rules.insert(
            (default.record_type.to_owned(), default.field.to_owned()),
            Rule {
                record_type: default.record_type.to_owned(),
                field_key: default.field.to_owned(),
                kind: default.kind,
                instructions: default.instructions.to_owned(),
                threshold: default.threshold,
                enabled: true,
                customized: false,
                has_default: true,
            },
        );
    }
    for row in stored {
        let Some(kind) = AiFieldKind::parse(&row.kind) else {
            continue;
        };
        let key = (row.record_type.clone(), row.field_key.clone());
        let has_default = rules.contains_key(&key);
        rules.insert(
            key,
            Rule {
                record_type: row.record_type,
                field_key: row.field_key,
                kind,
                instructions: row.instructions.unwrap_or_default(),
                threshold: row.threshold,
                enabled: row.enabled,
                customized: true,
                has_default,
            },
        );
    }
    Ok(rules.into_values().collect())
}

pub(crate) async fn enabled_for(ctx: &Ctx<'_>, record_type: &str) -> Result<Vec<Rule>, AppError> {
    Ok(effective(ctx, Some(record_type))
        .await?
        .into_iter()
        .filter(|rule| rule.enabled)
        .collect())
}

pub(crate) async fn locale(ctx: &Ctx<'_>) -> String {
    ctx.organization_locale()
        .await
        .unwrap_or_else(|_| "pt-BR".to_owned())
}

pub(crate) fn entity_label(definition: &EntityDefinition, locale: &str) -> String {
    definition.plural_label(locale)
}

pub(crate) fn field_label(field: &ResolvedField, locale: &str) -> String {
    let label = field.labels.get(locale);
    if label.is_empty() {
        field.definition.label.clone()
    } else {
        label.to_owned()
    }
}

pub(crate) fn kinds_for(
    registry: &aphel_sdk::platform::application::fields::RecordTypeRegistry,
    field: &ResolvedField,
) -> Vec<AiFieldKind> {
    if field
        .system
        .as_ref()
        .is_some_and(|system| system.owner_managed)
        || field.is_hidden()
    {
        return Vec::new();
    }
    match field.definition.field_type {
        FieldType::Select | FieldType::Team => vec![AiFieldKind::Classify],
        FieldType::Record => {
            let Some(target) = field
                .definition
                .config
                .target_record_type
                .as_deref()
                .and_then(|target| registry.require(target).ok())
            else {
                return Vec::new();
            };
            let mut kinds = Vec::new();
            if target.title_field.is_some() {
                kinds.push(AiFieldKind::Classify);
            }
            if target.capabilities.contact_points().is_some_and(|points| {
                !points.identifiers().is_empty()
                    || points.fields(ContactPointKind::Email).next().is_some()
                    || points.fields(ContactPointKind::Phone).next().is_some()
            }) {
                kinds.push(AiFieldKind::Identify);
            }
            kinds
        }
        FieldType::Text
        | FieldType::LongText
        | FieldType::Number
        | FieldType::Date
        | FieldType::Email
        | FieldType::Phone
        | FieldType::Url => vec![AiFieldKind::Extract],
        _ => Vec::new(),
    }
}

pub(crate) async fn responses(ctx: &Ctx<'_>) -> Result<Vec<RuleResponse>, AppError> {
    let locale = locale(ctx).await;
    let mut out = Vec::new();
    for rule in effective(ctx, None).await? {
        let Ok(definition) = ctx.registry().require(&rule.record_type) else {
            continue;
        };
        let fields = ctx.field_set(ctx.scope, &rule.record_type).await?;
        let field_label = fields
            .active()
            .find(|field| field.key() == rule.field_key)
            .map(|field| field_label(field, &locale))
            .unwrap_or_else(|| rule.field_key.clone());
        out.push(RuleResponse {
            record_label: entity_label(definition, &locale),
            record_type: rule.record_type,
            field_key: rule.field_key,
            field_label,
            kind: rule.kind.as_str().to_owned(),
            instructions: rule.instructions,
            threshold: rule.threshold,
            enabled: rule.enabled,
            customized: rule.customized,
            has_default: rule.has_default,
        });
    }
    Ok(out)
}

pub(crate) async fn choices(ctx: &Ctx<'_>) -> Result<Vec<RecordTypeChoice>, AppError> {
    let locale = locale(ctx).await;
    let mut out = Vec::new();
    let definitions: Vec<EntityDefinition> = ctx
        .registry()
        .definitions()
        .filter(|definition| definition.title_field.is_some())
        .filter(|definition| definition.update_permission.is_some() || definition.generic_writes)
        .cloned()
        .collect();
    for definition in definitions {
        let record_type = definition.record_type.as_str();
        let Ok(fields) = ctx.field_set(ctx.scope, record_type).await else {
            continue;
        };
        let fields: Vec<FieldChoice> = fields
            .active()
            .filter_map(|field| {
                let kinds = kinds_for(ctx.registry(), field);
                (!kinds.is_empty()).then(|| FieldChoice {
                    key: field.key().to_owned(),
                    label: field_label(field, &locale),
                    kinds: kinds.iter().map(|kind| kind.as_str().to_owned()).collect(),
                })
            })
            .collect();
        if !fields.is_empty() {
            out.push(RecordTypeChoice {
                record_type: record_type.to_owned(),
                label: entity_label(&definition, &locale),
                fields,
            });
        }
    }
    out.sort_by(|left, right| left.label.cmp(&right.label));
    Ok(out)
}

fn invalid(field: &str, message: impl Into<String>) -> AppError {
    AppError::invalid_fields_code(
        INVALID_RULE,
        "invalid AI field rule",
        vec![FieldViolation::new(field, message)],
    )
}

async fn validate(ctx: &Ctx<'_>, input: &RuleInput) -> Result<AiFieldKind, AppError> {
    if ctx.registry().require(&input.record_type).is_err() {
        return Err(invalid("record_type", "choose a record type that exists"));
    }
    let fields = ctx.field_set(ctx.scope, &input.record_type).await?;
    check(ctx.registry(), &fields, input)
}

pub(crate) fn check(
    registry: &aphel_sdk::platform::application::fields::RecordTypeRegistry,
    fields: &aphel_sdk::platform::application::fields::FieldSet,
    input: &RuleInput,
) -> Result<AiFieldKind, AppError> {
    let kind = AiFieldKind::parse(&input.kind)
        .ok_or_else(|| invalid("kind", "use classify, extract or identify"))?;
    let field = fields
        .active()
        .find(|field| field.key() == input.field_key)
        .ok_or_else(|| invalid("field_key", "choose a field of this record type"))?;
    if !kinds_for(registry, field).contains(&kind) {
        return Err(invalid(
            "kind",
            "this field cannot be filled this way; choose one of the ways offered for it",
        ));
    }
    if input.threshold > 100 {
        return Err(invalid("threshold", "use a confidence between 0 and 100"));
    }
    if input
        .instructions
        .as_deref()
        .is_some_and(|text| text.chars().count() > MAX_INSTRUCTIONS_CHARS)
    {
        return Err(invalid(
            "instructions",
            format!("write at most {MAX_INSTRUCTIONS_CHARS} characters"),
        ));
    }
    Ok(kind)
}

fn snapshot(rule: Option<&Rule>) -> serde_json::Value {
    rule.map(|rule| {
        json!({
            "kind": rule.kind.as_str(),
            "instructions": rule.instructions,
            "threshold": rule.threshold,
            "enabled": rule.enabled,
        })
    })
    .unwrap_or(serde_json::Value::Null)
}

async fn current(
    ctx: &Ctx<'_>,
    record_type: &str,
    field_key: &str,
) -> Result<Option<Rule>, AppError> {
    Ok(effective(ctx, Some(record_type))
        .await?
        .into_iter()
        .find(|rule| rule.field_key == field_key))
}

async fn announce(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    event_type: &'static str,
    record_type: &str,
    field_key: &str,
    before: Option<&Rule>,
    after: Option<&Rule>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(RULE_RECORD_TYPE), Uuid::nil()),
            event_type,
            payload: json!({ "record_type": record_type, "field_key": field_key }),
            changes: vec![FieldChange::new(
                format!("{record_type}.{field_key}"),
                snapshot(before),
                snapshot(after),
            )],
            ip: None,
        },
    )
    .await
}

pub(crate) async fn save(ctx: &Ctx<'_>, input: RuleInput) -> Result<(), AppError> {
    let kind = validate(ctx, &input).await?;
    let before = current(ctx, &input.record_type, &input.field_key).await?;
    let instructions = input
        .instructions
        .map(|text| text.trim().to_owned())
        .filter(|text| !text.is_empty());
    let stored = StoredRule {
        id: Uuid::now_v7(),
        record_type: input.record_type.clone(),
        field_key: input.field_key.clone(),
        kind: kind.as_str().to_owned(),
        instructions: instructions.clone(),
        threshold: input.threshold,
        enabled: input.enabled,
    };
    let after = Rule {
        record_type: input.record_type.clone(),
        field_key: input.field_key.clone(),
        kind,
        instructions: instructions.unwrap_or_default(),
        threshold: input.threshold,
        enabled: input.enabled,
        customized: true,
        has_default: before.as_ref().is_some_and(|rule| rule.has_default),
    };
    let mut tx = ctx.begin().await?;
    store::upsert_rule(&mut tx, &stored).await?;
    announce(
        ctx,
        &mut tx,
        "ai_fields.rule_saved",
        &input.record_type,
        &input.field_key,
        before.as_ref(),
        Some(&after),
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn reset(
    ctx: &Ctx<'_>,
    record_type: &str,
    field_key: &str,
) -> Result<(), AppError> {
    let before = current(ctx, record_type, field_key).await?;
    let mut tx = ctx.begin().await?;
    if !store::delete_rule(&mut tx, record_type, field_key).await? {
        return Err(AppError::not_found_code(
            RULE_NOT_FOUND,
            "this field has no custom AI rule",
        ));
    }
    let after = defaults(ctx)
        .into_iter()
        .find(|default| default.record_type == record_type && default.field == field_key)
        .map(|default| Rule {
            record_type: record_type.to_owned(),
            field_key: field_key.to_owned(),
            kind: default.kind,
            instructions: default.instructions.to_owned(),
            threshold: default.threshold,
            enabled: true,
            customized: false,
            has_default: true,
        });
    announce(
        ctx,
        &mut tx,
        "ai_fields.rule_reset",
        record_type,
        field_key,
        before.as_ref(),
        after.as_ref(),
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

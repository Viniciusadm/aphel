use std::collections::{BTreeMap, HashSet};

use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::fields::model::{
    DECISION_ACCEPTED, DECISION_DISMISSED, DECISION_SUGGESTED, Decision, DecisionResponse,
};
use crate::fields::rules::{self, field_label};
use crate::fields::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::ai::{title_of, truncate};
use aphel_sdk::ai_fields::OWN_REVIEW;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::records::{RecordAccess, accessible_record};

pub(crate) const DECISION_NOT_FOUND: &str = "ai_fields_decision_not_found";
pub(crate) const DECISION_CLOSED: &str = "ai_fields_decision_closed";
pub(crate) const DECISION_EMPTY: &str = "ai_fields_decision_empty";
const SCAN_BATCH: u64 = 100;
const MAX_SCANNED: u64 = 2_000;
const MAX_INPUT_CHARS: usize = 8_000;

struct Labels {
    locale: String,
    fields: BTreeMap<String, BTreeMap<String, String>>,
}

impl Labels {
    async fn new(ctx: &Ctx<'_>) -> Self {
        Self {
            locale: rules::locale(ctx).await,
            fields: BTreeMap::new(),
        }
    }

    async fn field(&mut self, ctx: &Ctx<'_>, record_type: &str, field_key: &str) -> String {
        if !self.fields.contains_key(record_type) {
            let labels = match ctx.field_set(ctx.scope, record_type).await {
                Ok(fields) => fields
                    .active()
                    .map(|field| (field.key().to_owned(), field_label(field, &self.locale)))
                    .collect(),
                Err(_) => BTreeMap::new(),
            };
            self.fields.insert(record_type.to_owned(), labels);
        }
        self.fields
            .get(record_type)
            .and_then(|labels| labels.get(field_key))
            .cloned()
            .unwrap_or_else(|| field_key.to_owned())
    }
}

async fn response(
    ctx: &Ctx<'_>,
    labels: &mut Labels,
    decision: Decision,
    record_label: Option<String>,
) -> DecisionResponse {
    let field_label = labels
        .field(ctx, &decision.record_type, &decision.field_key)
        .await;
    DecisionResponse {
        id: decision.id.to_string(),
        record_type: decision.record_type,
        record_id: decision.record_id.to_string(),
        record_label,
        field_key: decision.field_key,
        field_label,
        kind: decision.kind,
        value: decision.value,
        value_label: decision.value_label,
        confidence: decision.confidence,
        threshold: decision.threshold,
        rationale: decision.rationale,
        input_text: None,
        status: decision.status,
        model: decision.model,
        call_id: decision.call_id,
        resolved_at: decision.resolved_at,
        created_at: decision.created_at,
    }
}

async fn readable_label(ctx: &Ctx<'_>, decision: &Decision) -> Option<Option<String>> {
    match ctx
        .load_record(&decision.record_type, decision.record_id)
        .await
    {
        Ok(Some(record)) => Some(title_of(ctx, &decision.record_type, &record)),
        _ => None,
    }
}

pub(crate) async fn suggestions(
    ctx: &Ctx<'_>,
    record_type: Option<&str>,
    limit: u64,
) -> Result<Vec<DecisionResponse>, AppError> {
    let mut labels = Labels::new(ctx).await;
    let mut out = Vec::new();
    let mut offset = 0;
    let mut own_review: BTreeMap<String, bool> = BTreeMap::new();
    let mut inputs: BTreeMap<Uuid, Option<String>> = BTreeMap::new();
    while (out.len() as u64) < limit && offset < MAX_SCANNED {
        let batch = store::decisions_with_status(
            ctx.pool(),
            DECISION_SUGGESTED,
            record_type,
            offset,
            SCAN_BATCH,
        )
        .await?;
        let count = batch.len() as u64;
        for decision in batch {
            if (out.len() as u64) == limit {
                break;
            }
            let reviewed_elsewhere = *own_review
                .entry(decision.record_type.clone())
                .or_insert_with(|| {
                    ctx.registry()
                        .require(&decision.record_type)
                        .is_ok_and(|definition| definition.capabilities.has_trait(OWN_REVIEW))
                });
            if reviewed_elsewhere {
                continue;
            }
            let Some(record_label) = readable_label(ctx, &decision).await else {
                continue;
            };
            let input_text = match inputs.get(&decision.run_id) {
                Some(text) => text.clone(),
                None => {
                    let text = store::input_text_of(ctx.pool(), decision.run_id)
                        .await?
                        .map(|text| truncate(text.trim(), MAX_INPUT_CHARS))
                        .filter(|text| !text.is_empty());
                    inputs.insert(decision.run_id, text.clone());
                    text
                }
            };
            let mut item = response(ctx, &mut labels, decision, record_label).await;
            item.input_text = input_text;
            out.push(item);
        }
        offset += SCAN_BATCH;
        if count < SCAN_BATCH {
            break;
        }
    }
    Ok(out)
}

pub(crate) async fn of_record(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: &str,
) -> Result<Vec<DecisionResponse>, AppError> {
    let record = accessible_record(ctx, record_type, record_id, RecordAccess::Read).await?;
    let mut labels = Labels::new(ctx).await;
    let mut seen = HashSet::new();
    let mut out = Vec::new();
    for decision in store::record_decisions(ctx.pool(), record_type, record.record_id).await? {
        if seen.insert(decision.field_key.clone()) {
            out.push(response(ctx, &mut labels, decision, None).await);
        }
    }
    Ok(out)
}

async fn open(ctx: &Ctx<'_>, id: &str) -> Result<Decision, AppError> {
    let not_found = || AppError::not_found_code(DECISION_NOT_FOUND, "AI suggestion not found");
    let id = Uuid::parse_str(id).map_err(|_| not_found())?;
    let decision = store::find_decision(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    accessible_record(
        ctx,
        &decision.record_type,
        &decision.record_id.to_string(),
        RecordAccess::Update,
    )
    .await
    .map_err(|_| not_found())?;
    if decision.status != DECISION_SUGGESTED {
        return Err(AppError::conflict_code(
            DECISION_CLOSED,
            "this AI suggestion was already handled; reload the page to see the current value",
        ));
    }
    Ok(decision)
}

pub(crate) async fn accept(ctx: &Ctx<'_>, id: &str) -> Result<DecisionResponse, AppError> {
    let decision = open(ctx, id).await?;
    let Some(value) = decision.value.clone() else {
        return Err(AppError::invalid_fields_code(
            DECISION_EMPTY,
            "the AI did not find a value",
            vec![FieldViolation::new(
                &decision.field_key,
                "choose the value yourself in the record",
            )],
        ));
    };
    let mut values = Map::new();
    values.insert(decision.field_key.clone(), value);
    ctx.update_record(
        &decision.record_type,
        decision.record_id,
        Value::Object(values),
    )
    .await?;
    let mut updated = store::find_decision(ctx.pool(), decision.id)
        .await?
        .unwrap_or(decision);
    if updated.status == DECISION_SUGGESTED {
        let now = ctx.now();
        let user = ctx.scope.user_id().as_str().to_owned();
        let mut tx = ctx.begin().await?;
        if store::resolve_decision(
            &mut tx,
            updated.id,
            DECISION_SUGGESTED,
            DECISION_ACCEPTED,
            Some(&user),
            now,
        )
        .await?
        {
            publish_mutation(
                ctx.events(),
                ctx.audit(),
                &mut tx,
                ctx.scope,
                now,
                RecordMutation {
                    record: RecordRef::new(
                        RecordType::parse(&updated.record_type)?,
                        updated.record_id,
                    ),
                    event_type: "ai_fields.suggestion_accepted",
                    payload: json!({ "decision_id": updated.id.to_string(), "field": updated.field_key }),
                    changes: vec![FieldChange::new(
                        updated.field_key.clone(),
                        json!({ "value": updated.value_label, "status": DECISION_SUGGESTED }),
                        json!({ "status": DECISION_ACCEPTED }),
                    )],
                    ip: None,
                },
            )
            .await?;
            updated.status = DECISION_ACCEPTED.to_owned();
            updated.resolved_at = Some(now);
            updated.resolved_by = Some(user);
        }
        tx.commit().await?;
    }
    let mut labels = Labels::new(ctx).await;
    Ok(response(ctx, &mut labels, updated, None).await)
}

pub(crate) async fn dismiss(ctx: &Ctx<'_>, id: &str) -> Result<DecisionResponse, AppError> {
    let decision = open(ctx, id).await?;
    let now = ctx.now();
    let user = ctx.scope.user_id().as_str().to_owned();
    let mut tx = ctx.begin().await?;
    store::resolve_decision(
        &mut tx,
        decision.id,
        DECISION_SUGGESTED,
        DECISION_DISMISSED,
        Some(&user),
        now,
    )
    .await?;
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        &mut tx,
        ctx.scope,
        now,
        RecordMutation {
            record: RecordRef::new(
                RecordType::parse(&decision.record_type)?,
                decision.record_id,
            ),
            event_type: "ai_fields.suggestion_dismissed",
            payload: json!({ "decision_id": decision.id.to_string(), "field": decision.field_key }),
            changes: vec![FieldChange::new(
                decision.field_key.clone(),
                json!({ "value": decision.value_label, "status": DECISION_SUGGESTED }),
                json!({ "status": DECISION_DISMISSED }),
            )],
            ip: None,
        },
    )
    .await?;
    tx.commit().await?;
    let mut labels = Labels::new(ctx).await;
    Ok(response(
        ctx,
        &mut labels,
        Decision {
            status: DECISION_DISMISSED.to_owned(),
            resolved_at: Some(now),
            resolved_by: Some(user),
            ..decision
        },
        None,
    )
    .await)
}

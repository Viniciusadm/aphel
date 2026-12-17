use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::fields::model::{
    EXAMPLE_APPROVED, EXAMPLE_PENDING, EXAMPLE_REJECTED, EXAMPLE_STATUSES, Example, ExampleInput,
    ExampleResponse, Rule,
};
use crate::fields::options;
use crate::fields::rules::{self, entity_label, field_label};
use crate::fields::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::ai::{AiVectorGroup, AiVectorItem, AiVectorSource, truncate};
use aphel_sdk::ai_fields::EXAMPLES_TASK;
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::RecordScopeFilter;

pub(crate) const EXAMPLE_NOT_FOUND: &str = "ai_fields_example_not_found";
pub(crate) const EXAMPLE_CHANGED: &str = "ai_fields_example_changed";
pub(crate) const INVALID_EXAMPLE: &str = "ai_fields_invalid_example";
pub(crate) const EXAMPLE_RECORD_TYPE: &str = "ai_fields.example";
pub(crate) const COLLECTION: &str = "ai_fields.examples";
const CANDIDATES: u64 = 200;
const IN_PROMPT: usize = 5;
const MAX_NOTE_CHARS: usize = 500;
const MAX_INDEXED_CHARS: usize = 2_000;

async fn embeddings_ready(ctx: &Ctx<'_>) -> bool {
    match aphel_sdk::ai::gateway(ctx) {
        Ok(gateway) => gateway.is_routed(ctx, EXAMPLES_TASK).await.unwrap_or(false),
        Err(_) => false,
    }
}

pub(crate) async fn similar(ctx: &Ctx<'_>, rule: &Rule, text: &str) -> Vec<Example> {
    let approved =
        match store::approved_examples(ctx.pool(), &rule.record_type, &rule.field_key, CANDIDATES)
            .await
        {
            Ok(found) => found,
            Err(error) => {
                tracing::warn!(%error, "AI field examples could not be read");
                return Vec::new();
            }
        };
    if approved.len() > IN_PROMPT && embeddings_ready(ctx).await {
        let ids: Vec<String> = approved
            .iter()
            .map(|example| example.id.to_string())
            .collect();
        let nearest = match aphel_sdk::ai::vector_index(ctx) {
            Ok(index) => {
                index
                    .nearest(ctx, EXAMPLES_TASK, COLLECTION, text, IN_PROMPT, Some(&ids))
                    .await
            }
            Err(error) => Err(error),
        };
        match nearest {
            Ok(matches) if !matches.is_empty() => {
                return matches
                    .iter()
                    .filter_map(|found| {
                        approved
                            .iter()
                            .find(|example| example.id.to_string() == found.group)
                            .cloned()
                    })
                    .collect();
            }
            Ok(_) => {}
            Err(error) => {
                tracing::info!(%error, "similar AI field examples by meaning are unavailable, using the latest ones");
            }
        }
    }
    approved.into_iter().take(IN_PROMPT).collect()
}

fn group(example: &Example) -> AiVectorGroup {
    AiVectorGroup {
        group: example.id.to_string(),
        items: vec![AiVectorItem {
            item_id: "text".to_owned(),
            text: truncate(&example.input_text, MAX_INDEXED_CHARS),
        }],
    }
}

async fn reindex(ctx: &Ctx<'_>, example: &Example) {
    if !embeddings_ready(ctx).await {
        return;
    }
    let Ok(index) = aphel_sdk::ai::vector_index(ctx) else {
        return;
    };
    let result = if example.status == EXAMPLE_APPROVED {
        index
            .replace(ctx, EXAMPLES_TASK, COLLECTION, group(example))
            .await
    } else {
        index.remove(ctx, COLLECTION, &example.id.to_string()).await
    };
    if let Err(error) = result {
        tracing::warn!(%error, example = %example.id, "AI field example could not be indexed");
    }
}

pub(crate) struct ExampleVectors;

#[async_trait]
impl AiVectorSource for ExampleVectors {
    fn collection(&self) -> &'static str {
        COLLECTION
    }

    fn task(&self) -> &'static str {
        EXAMPLES_TASK
    }

    async fn groups(&self, ctx: &Ctx<'_>) -> Result<Vec<AiVectorGroup>, AppError> {
        let mut groups = Vec::new();
        let mut offset = 0;
        loop {
            let (items, total) =
                store::examples(ctx.pool(), EXAMPLE_APPROVED, offset, CANDIDATES).await?;
            groups.extend(items.iter().map(group));
            offset += CANDIDATES;
            if offset >= total {
                break;
            }
        }
        Ok(groups)
    }
}

fn snapshot(example: &Example) -> Value {
    json!({
        "correct_value": example.correct_value,
        "correct_label": example.correct_label,
        "note": example.note,
        "status": example.status,
    })
}

async fn announce(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    event_type: &'static str,
    before: Option<&Example>,
    after: &Example,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(EXAMPLE_RECORD_TYPE), after.id),
            event_type,
            payload: json!({
                "record_type": after.record_type,
                "field_key": after.field_key,
                "version": after.version,
            }),
            changes: vec![FieldChange::new(
                "example",
                before.map(snapshot).unwrap_or(Value::Null),
                snapshot(after),
            )],
            ip: None,
        },
    )
    .await
}

pub(crate) async fn create(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    example: &Example,
) -> Result<(), AppError> {
    store::insert_example(tx, example).await?;
    announce(ctx, tx, "ai_fields.example_created", None, example).await
}

async fn load(ctx: &Ctx<'_>, id: &str) -> Result<Example, AppError> {
    let not_found = || AppError::not_found_code(EXAMPLE_NOT_FOUND, "example not found");
    let id = Uuid::parse_str(id).map_err(|_| not_found())?;
    let example = store::find_example(ctx.pool(), id)
        .await?
        .ok_or_else(not_found)?;
    if !visible(ctx, &example).await {
        return Err(not_found());
    }
    Ok(example)
}

async fn visible(ctx: &Ctx<'_>, example: &Example) -> bool {
    let Ok(definition) = ctx.registry().require(&example.record_type) else {
        return ctx.scope.is_system();
    };
    match ctx.scope.filter_for(&definition.read_permission) {
        Some(RecordScopeFilter::Organization) => true,
        Some(_) => match example
            .record_id
            .as_deref()
            .and_then(|id| Uuid::parse_str(id).ok())
        {
            Some(id) => matches!(ctx.load_record(&example.record_type, id).await, Ok(Some(_))),
            None => false,
        },
        None => false,
    }
}

pub(crate) async fn list(
    ctx: &Ctx<'_>,
    status: &str,
    offset: u64,
    limit: u64,
) -> Result<(Vec<Example>, u64), AppError> {
    let mut page = Vec::new();
    let mut seen = 0;
    let mut scanned = 0;
    loop {
        let (items, total) = store::examples(ctx.pool(), status, scanned, CANDIDATES).await?;
        for example in items {
            if !visible(ctx, &example).await {
                continue;
            }
            if seen >= offset && (page.len() as u64) < limit {
                page.push(example);
            }
            seen += 1;
        }
        scanned += CANDIDATES;
        if scanned >= total {
            return Ok((page, seen));
        }
    }
}

async fn save(
    ctx: &Ctx<'_>,
    before: &Example,
    after: Example,
    event_type: &'static str,
) -> Result<Example, AppError> {
    let mut tx = ctx.begin().await?;
    if !store::save_example(&mut tx, &after).await? {
        return Err(AppError::conflict_code(
            EXAMPLE_CHANGED,
            "someone changed this example in the meantime; reload it and try again",
        ));
    }
    let saved = Example {
        version: after.version + 1,
        ..after
    };
    announce(ctx, &mut tx, event_type, Some(before), &saved).await?;
    tx.commit().await?;
    reindex(ctx, &saved).await;
    Ok(saved)
}

fn check_version(example: &Example, version: u32) -> Result<(), AppError> {
    if example.version != version {
        return Err(AppError::conflict_code(
            EXAMPLE_CHANGED,
            "someone changed this example in the meantime; reload it and try again",
        ));
    }
    Ok(())
}

pub(crate) async fn edit(
    ctx: &Ctx<'_>,
    id: &str,
    input: ExampleInput,
) -> Result<Example, AppError> {
    let before = load(ctx, id).await?;
    check_version(&before, input.version)?;
    let note = input
        .note
        .map(|note| note.trim().to_owned())
        .filter(|note| !note.is_empty());
    if note
        .as_deref()
        .is_some_and(|note| note.chars().count() > MAX_NOTE_CHARS)
    {
        return Err(AppError::invalid_fields_code(
            INVALID_EXAMPLE,
            "invalid example",
            vec![FieldViolation::new(
                "note",
                format!("write at most {MAX_NOTE_CHARS} characters"),
            )],
        ));
    }
    let mut after = before.clone();
    after.note = note;
    if let Some(value) = input.correct_value.filter(|value| !value.is_null()) {
        after.correct_label = correct_label(ctx, &before, &value).await?;
        after.correct_value = Some(value);
    }
    save(ctx, &before, after, "ai_fields.example_updated").await
}

async fn correct_label(
    ctx: &Ctx<'_>,
    example: &Example,
    value: &Value,
) -> Result<Option<String>, AppError> {
    let rule = rules::effective(ctx, Some(&example.record_type))
        .await?
        .into_iter()
        .find(|rule| rule.field_key == example.field_key);
    let Some(rule) = rule else {
        return Ok(value.as_str().map(str::to_owned));
    };
    let locale = rules::locale(ctx).await;
    let fields = ctx.field_set(ctx.scope, &example.record_type).await?;
    let targets = options::targets(ctx, &fields, &[rule], &locale).await?;
    let Some(target) = targets.first() else {
        return Ok(value.as_str().map(str::to_owned));
    };
    if !target.choices.is_empty() && value.as_str().is_none_or(|id| target.choice(id).is_none()) {
        return Err(AppError::invalid_fields_code(
            INVALID_EXAMPLE,
            "invalid example",
            vec![FieldViolation::new(
                "correct_value",
                "choose one of the options of this field",
            )],
        ));
    }
    Ok(options::label_for(ctx, target, value).await)
}

pub(crate) async fn review(
    ctx: &Ctx<'_>,
    id: &str,
    version: u32,
    approve: bool,
) -> Result<Example, AppError> {
    let before = load(ctx, id).await?;
    check_version(&before, version)?;
    if approve && before.correct_value.is_none() {
        return Err(AppError::invalid_fields_code(
            INVALID_EXAMPLE,
            "invalid example",
            vec![FieldViolation::new(
                "correct_value",
                "set the correct value before approving",
            )],
        ));
    }
    let mut after = before.clone();
    after.status = if approve {
        EXAMPLE_APPROVED
    } else {
        EXAMPLE_REJECTED
    }
    .to_owned();
    after.reviewed_by = (!ctx.scope.is_system()).then(|| ctx.scope.user_id().as_str().to_owned());
    after.reviewed_at = Some(ctx.now());
    let event = if approve {
        "ai_fields.example_approved"
    } else {
        "ai_fields.example_rejected"
    };
    save(ctx, &before, after, event).await
}

pub(crate) fn valid_status(status: &str) -> Result<&str, AppError> {
    EXAMPLE_STATUSES
        .iter()
        .copied()
        .find(|known| *known == status)
        .ok_or_else(|| {
            AppError::invalid_fields_code(
                INVALID_EXAMPLE,
                "invalid example filter",
                vec![FieldViolation::new(
                    "status",
                    format!("use {EXAMPLE_PENDING}, {EXAMPLE_APPROVED} or {EXAMPLE_REJECTED}"),
                )],
            )
        })
}

pub(crate) async fn response(ctx: &Ctx<'_>, example: Example, locale: &str) -> ExampleResponse {
    let definition = ctx.registry().require(&example.record_type).ok().cloned();
    let field_label = match ctx.field_set(ctx.scope, &example.record_type).await {
        Ok(fields) => fields
            .active()
            .find(|field| field.key() == example.field_key)
            .map(|field| field_label(field, locale)),
        Err(_) => None,
    };
    ExampleResponse {
        id: example.id.to_string(),
        record_id: example.record_id.clone(),
        record_label: definition
            .as_ref()
            .map(|definition| entity_label(definition, locale))
            .unwrap_or_else(|| example.record_type.clone()),
        record_type: example.record_type,
        field_label: field_label.unwrap_or_else(|| example.field_key.clone()),
        field_key: example.field_key,
        input_text: example.input_text,
        ai_value: example.ai_value,
        ai_label: example.ai_label,
        correct_value: example.correct_value,
        correct_label: example.correct_label,
        note: example.note,
        status: example.status,
        version: example.version,
        created_by: example.created_by,
        reviewed_by: example.reviewed_by,
        reviewed_at: example.reviewed_at,
        created_at: example.created_at,
        updated_at: example.updated_at,
    }
}

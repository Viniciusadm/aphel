use std::collections::{HashMap, HashSet};
use std::sync::Mutex;

use async_trait::async_trait;
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::config::AiSettings;
use crate::records;
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{
    AiContextDepth, AiContextRequest, AiDataPolicy, AiRecordContext, AiRecordContexts, AiSourceRef,
    label_of, truncate,
};

pub(crate) const RECORD_NOT_FOUND: &str = "ai_record_not_found";
pub(crate) const UNSUPPORTED_RECORD_TYPE: &str = "ai_unsupported_record_type";

const MAX_CONTEXT_CHARS: usize = 30_000;
const MAX_TEXT_CHARS: usize = 1_000;
const PEOPLE_KEYS: [&str; 3] = ["owner", "contact", "author"];
const NAME_PARTS: [&str; 2] = ["first_name", "last_name"];
const SKIPPED_KEYS: [&str; 4] = ["id", "created_by", "possible_duplicates", "links"];

#[derive(Clone)]
pub(crate) struct FieldPolicy {
    blocked: HashSet<String>,
    allowed_custom: HashSet<String>,
    include_personal: bool,
}

impl FieldPolicy {
    pub(crate) async fn load(
        ctx: &Ctx<'_>,
        record_type: &str,
        include_personal: bool,
    ) -> Result<Self, AppError> {
        let fields = records::fields(ctx, record_type).await?;
        let mut blocked = HashSet::new();
        let mut allowed_custom = HashSet::new();
        for field in fields {
            let excluded = field.sensitive || (!include_personal && field.personal);
            match (field.custom, excluded) {
                (true, false) => {
                    allowed_custom.insert(field.key);
                }
                (false, true) => {
                    blocked.insert(field.key);
                }
                _ => {}
            }
        }
        if NAME_PARTS.iter().any(|part| blocked.contains(*part)) {
            blocked.insert("name".to_owned());
        }
        let references: Vec<String> = blocked
            .iter()
            .filter_map(|key| key.strip_suffix("_id").map(str::to_owned))
            .collect();
        blocked.extend(references);
        Ok(Self {
            blocked,
            allowed_custom,
            include_personal,
        })
    }

    pub(crate) fn sanitize(&self, value: &Value) -> Value {
        let Some(object) = value.as_object() else {
            return Value::Null;
        };
        let mut clean = Map::new();
        for (key, value) in object {
            if SKIPPED_KEYS.contains(&key.as_str())
                || key.ends_with("_id")
                || self.blocked.contains(key)
                || (!self.include_personal && PEOPLE_KEYS.contains(&key.as_str()))
            {
                continue;
            }
            let cleaned = if key == "custom_fields" {
                self.custom_fields(value)
            } else {
                compact(value)
            };
            if !is_empty(&cleaned) {
                clean.insert(key.clone(), cleaned);
            }
        }
        Value::Object(clean)
    }

    fn custom_fields(&self, value: &Value) -> Value {
        let Some(object) = value.as_object() else {
            return Value::Null;
        };
        Value::Object(
            object
                .iter()
                .filter(|(key, _)| self.allowed_custom.contains(*key))
                .map(|(key, value)| (key.clone(), compact(value)))
                .filter(|(_, value)| !is_empty(value))
                .collect(),
        )
    }
}

struct PolicyCache {
    include_personal: bool,
    policies: Mutex<HashMap<String, Option<FieldPolicy>>>,
}

impl PolicyCache {
    fn new(include_personal: bool) -> Self {
        Self {
            include_personal,
            policies: Mutex::new(HashMap::new()),
        }
    }

    async fn policy(&self, ctx: &Ctx<'_>, record_type: &str) -> Option<FieldPolicy> {
        if let Some(found) = self
            .policies
            .lock()
            .ok()
            .and_then(|policies| policies.get(record_type).cloned())
        {
            return found;
        }
        let loaded = FieldPolicy::load(ctx, record_type, self.include_personal)
            .await
            .ok();
        if let Ok(mut policies) = self.policies.lock() {
            policies.insert(record_type.to_owned(), loaded.clone());
        }
        loaded
    }
}

#[async_trait]
impl AiDataPolicy for PolicyCache {
    async fn clean(&self, ctx: &Ctx<'_>, record_type: &str, value: &Value) -> Value {
        match self.policy(ctx, record_type).await {
            Some(policy) => policy.sanitize(value),
            None => Value::Null,
        }
    }
}

fn compact(value: &Value) -> Value {
    match value {
        Value::Object(_) => label_of(value).map(Value::String).unwrap_or(Value::Null),
        Value::Array(items) => Value::Array(
            items
                .iter()
                .map(compact)
                .filter(|item| !is_empty(item))
                .collect(),
        ),
        Value::String(text) => Value::String(truncate(text, MAX_TEXT_CHARS)),
        other => other.clone(),
    }
}

fn is_empty(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::String(text) => text.trim().is_empty(),
        Value::Array(items) => items.is_empty(),
        Value::Object(object) => object.is_empty(),
        _ => false,
    }
}

pub(crate) fn ensure_context_type(ctx: &Ctx<'_>, record_type: &str) -> Result<(), AppError> {
    if ctx
        .registry()
        .definitions()
        .any(|entity| entity.record_type.as_str() == record_type && entity.title_field.is_some())
    {
        Ok(())
    } else {
        Err(AppError::validation_code(
            UNSUPPORTED_RECORD_TYPE,
            "record_type must name a registered entity with a title",
        ))
    }
}

pub(crate) fn record_not_found() -> AppError {
    AppError::not_found_code(RECORD_NOT_FOUND, "record not found")
}

fn entity_label(ctx: &Ctx<'_>, record_type: &str) -> String {
    ctx.registry()
        .require(record_type)
        .map(|definition| definition.plural_label("en"))
        .unwrap_or_else(|_| record_type.to_owned())
}

pub(crate) async fn build(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: &str,
    include_personal: bool,
    depth: AiContextDepth,
) -> Result<AiRecordContext, AppError> {
    ensure_context_type(ctx, record_type)?;
    let id = Uuid::parse_str(record_id).map_err(|_| record_not_found())?;
    let record = records::load(ctx, record_type, id)
        .await?
        .ok_or_else(record_not_found)?;
    let policy = PolicyCache::new(include_personal);
    let label = aphel_sdk::ai::title_of(ctx, record_type, &record);
    let entity_label = entity_label(ctx, record_type);
    let mut sources = vec![AiSourceRef {
        record_type: record_type.to_owned(),
        record_id: id.to_string(),
        label: label.clone(),
    }];
    let values = policy.clean(ctx, record_type, &record).await;
    let mut context = Map::new();
    context.insert("record_type".to_owned(), json!(entity_label));
    context.insert("record".to_owned(), values.clone());
    if depth == AiContextDepth::Full {
        let request = AiContextRequest {
            record_type,
            record_id: id,
            values: &record,
            include_personal,
            policy: &policy,
        };
        for source in aphel_sdk::ai::context_sources(ctx) {
            if !source.applies_to(record_type) {
                continue;
            }
            match source.sections(ctx, &request).await {
                Ok(sections) => {
                    for section in sections {
                        let empty = section.is_empty();
                        sources.extend(section.sources);
                        if !empty {
                            context.insert(section.key, section.data);
                        }
                    }
                }
                Err(error) => {
                    tracing::warn!(source = source.key(), %record_type, %error, "AI context source failed, leaving its section out");
                }
            }
        }
    }
    let text = serde_json::to_string(&Value::Object(context))
        .map_err(|error| AppError::Internal(error.to_string()))?;
    Ok(AiRecordContext {
        record_type: record_type.to_owned(),
        record_id: id.to_string(),
        label,
        entity_label,
        text: truncate(&text, MAX_CONTEXT_CHARS),
        values,
        sources,
    })
}

pub(crate) struct Contexts;

#[async_trait]
impl AiRecordContexts for Contexts {
    async fn build(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record_id: &str,
        depth: AiContextDepth,
    ) -> Result<AiRecordContext, AppError> {
        let settings = AiSettings::load(ctx).await?;
        build(
            ctx,
            record_type,
            record_id,
            settings.send_personal_data,
            depth,
        )
        .await
    }
}

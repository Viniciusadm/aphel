use std::sync::Arc;

use serde::Deserialize;
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::texts::Texts;
use crate::values::{self, Fields, Members};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiTool, truncate};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::fields::EntityDefinition;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    ArchivedFilter, Filter, FilterCondition, FilterOperator, RecordQuery,
};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::modules::operations::{Effect, OperationEntry};

pub(crate) const MAX_RESULT_CHARS: usize = 8_000;
const SEARCH_LIMIT: u64 = 20;
const SEARCH_FIELDS: usize = 6;
pub(crate) const UPDATE_RECORD: &str = "update_record";

pub(crate) struct Proposal {
    pub(crate) tool: String,
    pub(crate) input: Value,
    pub(crate) summary: String,
}

pub(crate) enum Outcome {
    Result(Value),
    Confirm(Proposal),
}

pub(crate) struct Toolbox {
    operations: Vec<Arc<OperationEntry>>,
}

fn name_of(key: &str) -> String {
    key.replace('.', "__")
}

fn object_schema(properties: Value, required: &[&str]) -> Value {
    json!({"type": "object", "properties": properties, "required": required})
}

fn input<T: for<'de> Deserialize<'de>>(value: Value) -> Result<T, AppError> {
    serde_json::from_value(value).map_err(|error| AppError::Validation(error.to_string()))
}

#[derive(Deserialize)]
struct TypeInput {
    record_type: String,
}

#[derive(Deserialize)]
struct RecordInput {
    record_type: String,
    id: String,
}

#[derive(Deserialize)]
struct ConditionInput {
    field: String,
    operator: String,
    #[serde(default)]
    value: Value,
}

#[derive(Deserialize)]
struct SearchInput {
    record_type: String,
    #[serde(default)]
    text: Option<String>,
    #[serde(default)]
    conditions: Vec<ConditionInput>,
    #[serde(default)]
    fields: Vec<String>,
    #[serde(default)]
    limit: Option<u64>,
}

#[derive(Deserialize)]
pub(crate) struct UpdateInput {
    pub(crate) record_type: String,
    pub(crate) id: String,
    pub(crate) changes: Map<String, Value>,
}

impl Toolbox {
    pub(crate) fn new(ctx: &Ctx<'_>) -> Self {
        Self {
            operations: ctx
                .app()
                .ai_tools()
                .into_iter()
                .filter(|entry| !entry.spec.expose.party)
                .filter(|entry| {
                    entry.spec.permission.is_none_or(|permission| {
                        aphel_sdk::platform::domain::access::Permission::parse(permission)
                            .is_ok_and(|permission| ctx.scope.require(&permission).is_ok())
                    })
                })
                .collect(),
        }
    }

    pub(crate) fn definitions(&self) -> Vec<AiTool> {
        let mut tools = vec![
            AiTool {
                name: "list_record_types".to_owned(),
                description: "Lists the kinds of records the user can read (companies, contacts, deals, custom objects...), with the key to use in the other tools".to_owned(),
                input_schema: object_schema(json!({}), &[]),
            },
            AiTool {
                name: "describe_fields".to_owned(),
                description: "Lists the fields of a kind of record: key, label, type, options of select fields and whether the user can change it. Call it before filtering or changing records of that kind".to_owned(),
                input_schema: object_schema(
                    json!({"record_type": {"type": "string"}}),
                    &["record_type"],
                ),
            },
            AiTool {
                name: "search_records".to_owned(),
                description: "Finds records of one kind. `text` searches names and documents (CNPJ/CPF with or without punctuation). `conditions` filter by field key with an operator (eq, neq, contains, in, not_in, is_empty, is_not_empty, gt, gte, lt, lte, between); select options may be given by label and checkboxes as true/false. `fields` picks up to 6 field keys to show. Returns at most 20 records and the total".to_owned(),
                input_schema: object_schema(
                    json!({
                        "record_type": {"type": "string"},
                        "text": {"type": "string"},
                        "conditions": {"type": "array", "items": {"type": "object", "properties": {
                            "field": {"type": "string"},
                            "operator": {"type": "string"},
                            "value": {}
                        }, "required": ["field", "operator"]}},
                        "fields": {"type": "array", "items": {"type": "string"}},
                        "limit": {"type": "integer", "minimum": 1, "maximum": 20}
                    }),
                    &["record_type"],
                ),
            },
            AiTool {
                name: "get_record".to_owned(),
                description: "Reads one record with every field the user can see, by label".to_owned(),
                input_schema: object_schema(
                    json!({"record_type": {"type": "string"}, "id": {"type": "string"}}),
                    &["record_type", "id"],
                ),
            },
            AiTool {
                name: UPDATE_RECORD.to_owned(),
                description: "Changes fields of one record. `changes` maps field keys to new values (select by label, checkbox as true/false, dates as DD/MM/YYYY, users by name or email, null to clear). Nothing is saved until the user confirms the summary this tool sends; tell the user to confirm with the buttons".to_owned(),
                input_schema: object_schema(
                    json!({
                        "record_type": {"type": "string"},
                        "id": {"type": "string"},
                        "changes": {"type": "object"}
                    }),
                    &["record_type", "id", "changes"],
                ),
            },
        ];
        tools.extend(self.operations.iter().map(|entry| {
            AiTool {
                name: name_of(entry.key),
                description: entry.spec.description.to_owned(),
                input_schema: entry
                    .spec
                    .input_schema
                    .clone()
                    .unwrap_or_else(|| json!({"type": "object"})),
            }
        }));
        tools
    }

    fn operation(&self, name: &str) -> Option<&Arc<OperationEntry>> {
        self.operations
            .iter()
            .find(|entry| name_of(entry.key) == name || entry.key == name)
    }

    pub(crate) async fn run(
        &self,
        ctx: &Ctx<'_>,
        members: &Members,
        texts: &Texts,
        locale: &str,
        name: &str,
        arguments: Value,
    ) -> Result<Outcome, AppError> {
        match name {
            "list_record_types" => Ok(Outcome::Result(record_types(ctx, locale))),
            "describe_fields" => {
                let request: TypeInput = input(arguments)?;
                let definition = readable_type(ctx, &request.record_type)?;
                let fields = Fields::of(&ctx.field_set(ctx.scope, &definition.key).await?);
                Ok(Outcome::Result(json!({
                    "record_type": definition.key,
                    "fields": fields.items.iter().map(values::FieldInfo::describe).collect::<Vec<_>>(),
                })))
            }
            "search_records" => search(ctx, members, input(arguments)?)
                .await
                .map(Outcome::Result),
            "get_record" => {
                let request: RecordInput = input(arguments)?;
                let definition = readable_type(ctx, &request.record_type)?;
                let id = record_id(&request.id)?;
                let record = ctx
                    .load_record(&definition.key, id)
                    .await?
                    .ok_or_else(|| AppError::NotFound("record not found".to_owned()))?;
                let fields = Fields::of(&ctx.field_set(ctx.scope, &definition.key).await?);
                Ok(Outcome::Result(json!({
                    "id": id,
                    "title": title(definition, &record),
                    "values": values::readable(&fields, &record, None, members),
                })))
            }
            UPDATE_RECORD => propose_update(ctx, members, texts, input(arguments)?)
                .await
                .map(Outcome::Confirm),
            other => {
                let entry = self.operation(other).ok_or_else(|| {
                    AppError::Validation(format!("there is no tool called {other}"))
                })?;
                if entry.spec.effect == Effect::Read {
                    return entry.call(ctx, arguments).await.map(Outcome::Result);
                }
                Ok(Outcome::Confirm(Proposal {
                    tool: entry.key.to_owned(),
                    summary: format!(
                        "{}\n{}",
                        texts
                            .run_tool
                            .replace("{tool}", &operation_label(entry, locale)),
                        truncate(&pretty(&arguments), 1500)
                    ),
                    input: arguments,
                }))
            }
        }
    }

    pub(crate) async fn execute(
        &self,
        ctx: &Ctx<'_>,
        members: &Members,
        tool: &str,
        arguments: Value,
    ) -> Result<Value, AppError> {
        if tool == UPDATE_RECORD {
            return apply_update(ctx, members, input(arguments)?).await;
        }
        let entry = ctx
            .app()
            .ai_tools()
            .into_iter()
            .find(|entry| entry.key == tool && !entry.spec.expose.party)
            .ok_or_else(|| {
                AppError::Validation(format!("the tool {tool} is no longer available"))
            })?;
        entry.call(ctx, arguments).await
    }
}

fn pretty(value: &Value) -> String {
    match value {
        Value::Object(map) => map
            .iter()
            .map(|(key, value)| match value {
                Value::String(text) => format!("{key}: {text}"),
                other => format!("{key}: {other}"),
            })
            .collect::<Vec<_>>()
            .join("\n"),
        other => other.to_string(),
    }
}

fn operation_label(entry: &OperationEntry, locale: &str) -> String {
    entry
        .spec
        .labels
        .as_ref()
        .map(|labels| labels.get(locale).to_owned())
        .filter(|label| !label.is_empty())
        .unwrap_or_else(|| entry.spec.description.to_owned())
}

fn enabled_type(ctx: &Ctx<'_>, definition: &EntityDefinition) -> bool {
    ctx.app()
        .record_contributions()
        .iter()
        .find(|entry| entry.registers.as_ref() == Some(&definition.record_type))
        .is_none_or(|entry| ctx.app().is_enabled(entry.module))
}

fn record_types(ctx: &Ctx<'_>, locale: &str) -> Value {
    let mut types: Vec<Value> = ctx
        .registry()
        .definitions()
        .filter(|definition| {
            enabled_type(ctx, definition) && ctx.scope.require(&definition.read_permission).is_ok()
        })
        .map(|definition| {
            json!({
                "record_type": definition.key,
                "name": definition.plural_label(locale),
                "can_update": definition
                    .update_permission
                    .as_ref()
                    .is_some_and(|permission| ctx.scope.require(permission).is_ok()),
            })
        })
        .collect();
    types.sort_by(|left, right| left["name"].as_str().cmp(&right["name"].as_str()));
    json!({ "record_types": types })
}

fn readable_type<'a>(
    ctx: &'a Ctx<'_>,
    record_type: &str,
) -> Result<&'a EntityDefinition, AppError> {
    let definition = ctx
        .registry()
        .definitions()
        .find(|definition| {
            definition.key == record_type.trim()
                || definition.record_type.as_str() == record_type.trim()
        })
        .ok_or_else(|| {
            AppError::Validation(format!(
                "unknown record type {record_type}; call list_record_types"
            ))
        })?;
    if !enabled_type(ctx, definition) {
        return Err(AppError::Validation(format!(
            "unknown record type {record_type}; call list_record_types"
        )));
    }
    ctx.scope.require(&definition.read_permission)?;
    Ok(definition)
}

fn record_id(id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id.trim()).map_err(|_| {
        AppError::Validation("id must be the record id returned by search_records".to_owned())
    })
}

fn title(definition: &EntityDefinition, record: &Value) -> Value {
    definition
        .title_field
        .as_deref()
        .and_then(|key| record.get(key))
        .or_else(|| {
            ["name", "title", "display_name"]
                .iter()
                .find_map(|key| record.get(*key))
        })
        .cloned()
        .unwrap_or(Value::Null)
}

fn operator(text: &str) -> Result<FilterOperator, AppError> {
    serde_json::from_value(Value::String(text.trim().to_lowercase()))
        .map_err(|_| AppError::Validation(format!("unknown operator {text}")))
}

fn condition_value(
    field: &values::FieldInfo,
    operator: FilterOperator,
    value: Value,
    members: &Members,
) -> Result<Value, AppError> {
    let wrong = |error: String| AppError::Validation(format!("{}: {error}", field.label));
    let convert = |value: &Value| -> Result<Value, AppError> {
        match field.kind {
            FieldType::Select
            | FieldType::MultiSelect
            | FieldType::Checkbox
            | FieldType::User
            | FieldType::Date => {
                let single = values::FieldInfo {
                    kind: if field.kind == FieldType::MultiSelect {
                        FieldType::Select
                    } else {
                        field.kind
                    },
                    ..field.clone()
                };
                values::coerce(&single, value, members).map_err(wrong)
            }
            _ => Ok(value.clone()),
        }
    };
    match (operator.value_kind().as_str(), &value) {
        ("none", _) => Ok(Value::Null),
        ("list" | "pair", Value::Array(items)) => Ok(Value::Array(
            items.iter().map(convert).collect::<Result<_, _>>()?,
        )),
        ("list", other) => Ok(Value::Array(vec![convert(other)?])),
        (_, other) => convert(other),
    }
}

async fn query(
    ctx: &Ctx<'_>,
    record_type: &str,
    search: Option<String>,
    filter: Option<Filter>,
    limit: u64,
) -> Result<(Vec<Value>, u64), AppError> {
    let listing = ctx
        .list_records(
            record_type,
            RecordQuery {
                filter,
                search,
                archived: ArchivedFilter::Exclude,
                window: ListWindow { offset: 0, limit },
                ..RecordQuery::default()
            },
        )
        .await?;
    Ok((listing.items, listing.total))
}

async fn search(ctx: &Ctx<'_>, members: &Members, request: SearchInput) -> Result<Value, AppError> {
    let definition = readable_type(ctx, &request.record_type)?;
    let fields = Fields::of(&ctx.field_set(ctx.scope, &definition.key).await?);
    let mut conditions = Vec::new();
    for condition in request.conditions {
        let field = fields
            .find(&condition.field)
            .filter(|field| field.filterable)
            .ok_or_else(|| {
                AppError::Validation(format!(
                    "{} is not a field that can be filtered; call describe_fields",
                    condition.field
                ))
            })?;
        let operator = operator(&condition.operator)?;
        conditions.push(Filter::Condition(FilterCondition {
            field: field.key.clone(),
            operator,
            value: condition_value(field, operator, condition.value, members)?,
        }));
    }
    let filter = (!conditions.is_empty()).then(|| Filter::and(conditions));
    let limit = request.limit.unwrap_or(SEARCH_LIMIT).clamp(1, SEARCH_LIMIT);
    let text = request
        .text
        .map(|text| text.trim().to_owned())
        .filter(|text| !text.is_empty());
    let (mut items, mut total) =
        query(ctx, &definition.key, text.clone(), filter.clone(), limit).await?;
    if total == 0
        && let Some(text) = &text
    {
        let digits: String = text.chars().filter(char::is_ascii_digit).collect();
        if digits.len() >= 5 && digits != *text {
            (items, total) = query(ctx, &definition.key, Some(digits), filter, limit).await?;
        }
    }
    let wanted: Vec<String> = request
        .fields
        .iter()
        .filter_map(|key| fields.find(key).map(|field| field.key.clone()))
        .take(SEARCH_FIELDS)
        .collect();
    Ok(json!({
        "total": total,
        "records": items.iter().map(|record| json!({
            "id": record.get("id").cloned().unwrap_or(Value::Null),
            "title": title(definition, record),
            "values": if wanted.is_empty() { Map::new() } else { values::readable(&fields, record, Some(&wanted), members) },
        })).collect::<Vec<_>>(),
    }))
}

struct Planned {
    body: Map<String, Value>,
    lines: Vec<String>,
    record_title: String,
}

async fn plan_update(
    ctx: &Ctx<'_>,
    members: &Members,
    texts: &Texts,
    request: &UpdateInput,
) -> Result<(String, Uuid, Planned), AppError> {
    let definition = readable_type(ctx, &request.record_type)?;
    let id = record_id(&request.id)?;
    let record = ctx
        .load_record(&definition.key, id)
        .await?
        .ok_or_else(|| AppError::NotFound("record not found".to_owned()))?;
    let fields = Fields::of(&ctx.field_set(ctx.scope, &definition.key).await?);
    if request.changes.is_empty() {
        return Err(AppError::Validation("changes is empty".to_owned()));
    }
    let mut body = Map::new();
    let mut custom = Map::new();
    let mut lines = Vec::new();
    let mut problems = Vec::new();
    for (key, value) in &request.changes {
        if fields.is_sensitive(key) {
            problems.push(format!(
                "{key}: this field holds sensitive data and can only be changed in Aphel"
            ));
            continue;
        }
        let Some(field) = fields.find(key) else {
            problems.push(format!(
                "{key}: unknown field or not visible to the user; call describe_fields"
            ));
            continue;
        };
        if !field.editable {
            problems.push(format!(
                "{}: the user cannot change this field",
                field.label
            ));
            continue;
        }
        let new_value = match values::coerce(field, value, members) {
            Ok(new_value) => new_value,
            Err(error) => {
                problems.push(format!("{}: {error}", field.label));
                continue;
            }
        };
        let old_value = values::current(field, &record);
        if old_value == new_value {
            continue;
        }
        lines.push(format!(
            "• {}: {} → {}",
            field.label,
            values::shown(field, &old_value, members, texts),
            values::shown(field, &new_value, members, texts)
        ));
        if field.custom {
            custom.insert(field.key.clone(), new_value);
        } else {
            body.insert(field.key.clone(), new_value);
        }
    }
    if !problems.is_empty() {
        return Err(AppError::Validation(problems.join("; ")));
    }
    if !custom.is_empty() {
        body.insert("custom_fields".to_owned(), Value::Object(custom));
    }
    let record_title = match title(definition, &record) {
        Value::String(text) => text,
        Value::Null => id.to_string(),
        other => other.to_string(),
    };
    Ok((
        definition.key.clone(),
        id,
        Planned {
            body,
            lines,
            record_title,
        },
    ))
}

async fn propose_update(
    ctx: &Ctx<'_>,
    members: &Members,
    texts: &Texts,
    request: UpdateInput,
) -> Result<Proposal, AppError> {
    let (record_type, id, planned) = plan_update(ctx, members, texts, &request).await?;
    if planned.lines.is_empty() {
        return Err(AppError::Validation(
            "every value is already the one asked for; nothing to change".to_owned(),
        ));
    }
    Ok(Proposal {
        tool: UPDATE_RECORD.to_owned(),
        summary: format!(
            "{}\n{}",
            texts
                .change_record
                .replace("{record}", &planned.record_title),
            planned.lines.join("\n")
        ),
        input: json!({
            "record_type": record_type,
            "id": id.to_string(),
            "changes": request.changes,
        }),
    })
}

async fn apply_update(
    ctx: &Ctx<'_>,
    members: &Members,
    request: UpdateInput,
) -> Result<Value, AppError> {
    let texts = crate::texts::texts("en");
    let (record_type, id, planned) = plan_update(ctx, members, texts, &request).await?;
    if planned.body.is_empty() {
        return Ok(json!({"changed": false}));
    }
    ctx.update_record(&record_type, id, Value::Object(planned.body))
        .await?;
    Ok(json!({"changed": true}))
}

pub(crate) fn error_text(error: &AppError) -> String {
    let details = match error {
        AppError::InvalidFields { fields, .. } | AppError::CodedFields { fields, .. }
            if !fields.is_empty() =>
        {
            format!(
                " ({})",
                fields
                    .iter()
                    .map(|violation| format!("{}: {}", violation.field, violation.message))
                    .collect::<Vec<_>>()
                    .join("; ")
            )
        }
        AppError::CodedDetails { details, .. } if !details.is_null() => format!(" ({details})"),
        _ => String::new(),
    };
    truncate(&format!("{error}{details}"), MAX_RESULT_CHARS)
}

pub(crate) fn result_text(result: &Result<Value, AppError>) -> (String, bool) {
    match result {
        Ok(value) => (truncate(&value.to_string(), MAX_RESULT_CHARS), false),
        Err(error) => (format!("The tool failed: {}", error_text(error)), true),
    }
}

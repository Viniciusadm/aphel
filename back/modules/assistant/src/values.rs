use std::collections::HashMap;

use chrono::NaiveDate;
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::store::Member;
use aphel_sdk::platform::application::fields::{FieldSet, raw_from_json};
use aphel_sdk::platform::domain::fields::{FieldDefinition, FieldType, validate_value};
use aphel_sdk::text::normalize_name;

const TRUE_WORDS: &[&str] = &["sim", "s", "yes", "y", "true", "verdadeiro", "marcado", "x"];
const FALSE_WORDS: &[&str] = &["nao", "n", "no", "false", "falso", "desmarcado"];
const DATE_FORMATS: &[&str] = &["%Y-%m-%d", "%d/%m/%Y", "%d-%m-%Y", "%d.%m.%Y"];

#[derive(Debug, Clone)]
pub(crate) struct FieldInfo {
    pub(crate) key: String,
    pub(crate) label: String,
    pub(crate) kind: FieldType,
    pub(crate) custom: bool,
    pub(crate) editable: bool,
    pub(crate) filterable: bool,
    pub(crate) definition: FieldDefinition,
}

impl FieldInfo {
    pub(crate) fn options(&self) -> Vec<(&str, &str)> {
        self.definition
            .options
            .iter()
            .filter(|option| option.is_active)
            .map(|option| (option.value.as_str(), option.label.as_str()))
            .collect()
    }

    pub(crate) fn describe(&self) -> Value {
        let mut item = json!({
            "key": self.key,
            "label": self.label,
            "type": self.kind.as_str(),
            "editable": self.editable,
        });
        let options = self.options();
        if !options.is_empty() {
            item["options"] = json!(
                options
                    .iter()
                    .map(|(value, label)| json!({"value": value, "label": label}))
                    .collect::<Vec<_>>()
            );
        }
        if self.definition.is_required {
            item["required"] = json!(true);
        }
        item
    }
}

pub(crate) struct Fields {
    pub(crate) items: Vec<FieldInfo>,
    pub(crate) sensitive: Vec<String>,
}

impl Fields {
    pub(crate) fn of(set: &FieldSet) -> Self {
        let mut items = Vec::new();
        let mut sensitive = Vec::new();
        for field in set.active() {
            let key = field.key().to_owned();
            let is_sensitive = field.definition.is_sensitive
                || field.system.as_ref().is_some_and(|system| system.sensitive);
            if is_sensitive {
                sensitive.push(key);
                continue;
            }
            let system_writable = field.system.as_ref().is_none_or(|system| {
                system.writable && system.computed.is_none() && !system.owner_managed
            });
            items.push(FieldInfo {
                key,
                label: field.definition.label.clone(),
                kind: field.definition.field_type.base_type(),
                custom: !field.is_system(),
                editable: field.is_editable() && system_writable,
                filterable: field.filterable(),
                definition: field.definition.clone(),
            });
        }
        Self { items, sensitive }
    }

    pub(crate) fn find(&self, key: &str) -> Option<&FieldInfo> {
        let wanted = normalize_name(key);
        self.items
            .iter()
            .find(|field| field.key == key)
            .or_else(|| {
                self.items
                    .iter()
                    .find(|field| normalize_name(&field.label) == wanted)
            })
    }

    pub(crate) fn is_sensitive(&self, key: &str) -> bool {
        self.sensitive.iter().any(|sensitive| sensitive == key)
    }
}

pub(crate) struct Members {
    names: HashMap<String, String>,
    all: Vec<Member>,
}

impl Members {
    pub(crate) fn new(all: Vec<Member>) -> Self {
        Self {
            names: all
                .iter()
                .map(|member| (member.id.clone(), member.name.clone()))
                .collect(),
            all,
        }
    }

    pub(crate) fn name(&self, id: &str) -> Option<&str> {
        self.names.get(id).map(String::as_str)
    }

    fn resolve(&self, text: &str) -> Result<String, String> {
        let text = text.trim();
        if Uuid::parse_str(text).is_ok() && self.names.contains_key(text) {
            return Ok(text.to_owned());
        }
        if text.contains('@') {
            return self
                .all
                .iter()
                .find(|member| member.email.eq_ignore_ascii_case(text))
                .map(|member| member.id.clone())
                .ok_or_else(|| format!("no active member has the email {text}"));
        }
        let wanted = normalize_name(text);
        let found: Vec<&Member> = self
            .all
            .iter()
            .filter(|member| {
                let name = normalize_name(&member.name);
                name == wanted || name.split(' ').next() == Some(wanted.as_str())
            })
            .collect();
        match found.as_slice() {
            [member] => Ok(member.id.clone()),
            [] => Err(format!("no active member is called {text}")),
            _ => Err(format!(
                "more than one member matches {text}: {}",
                found
                    .iter()
                    .map(|member| member.name.as_str())
                    .collect::<Vec<_>>()
                    .join(", ")
            )),
        }
    }
}

pub(crate) fn display(field: &FieldInfo, value: &Value, members: &Members) -> Value {
    let label_of = |value: &Value| -> Value {
        value
            .as_str()
            .and_then(|raw| {
                field
                    .options()
                    .into_iter()
                    .find(|(option, _)| *option == raw)
                    .map(|(_, label)| Value::String(label.to_owned()))
            })
            .unwrap_or_else(|| value.clone())
    };
    match (&field.kind, value) {
        (_, Value::Null) => Value::Null,
        (FieldType::Select, _) => label_of(value),
        (FieldType::MultiSelect, Value::Array(items)) => {
            Value::Array(items.iter().map(label_of).collect())
        }
        (FieldType::User, Value::String(id)) => members
            .name(id)
            .map(|name| Value::String(name.to_owned()))
            .unwrap_or_else(|| value.clone()),
        _ => value.clone(),
    }
}

pub(crate) fn readable(
    fields: &Fields,
    record: &Value,
    wanted: Option<&[String]>,
    members: &Members,
) -> Map<String, Value> {
    let custom = record.get("custom_fields").and_then(Value::as_object);
    let mut out = Map::new();
    for field in &fields.items {
        if let Some(wanted) = wanted
            && !wanted.iter().any(|key| key == &field.key)
        {
            continue;
        }
        let value = if field.custom {
            custom.and_then(|values| values.get(&field.key))
        } else {
            record.get(&field.key)
        };
        let Some(value) = value.filter(|value| !value.is_null()) else {
            continue;
        };
        if matches!(value, Value::String(text) if text.is_empty()) {
            continue;
        }
        out.insert(field.label.clone(), display(field, value, members));
    }
    out
}

pub(crate) fn current(field: &FieldInfo, record: &Value) -> Value {
    if field.custom {
        record
            .get("custom_fields")
            .and_then(|values| values.get(&field.key))
            .cloned()
            .unwrap_or(Value::Null)
    } else {
        record.get(&field.key).cloned().unwrap_or(Value::Null)
    }
}

fn parse_bool(value: &Value) -> Result<bool, String> {
    match value {
        Value::Bool(flag) => Ok(*flag),
        Value::String(text) => {
            let normalized = normalize_name(text);
            if TRUE_WORDS.contains(&normalized.as_str()) {
                Ok(true)
            } else if FALSE_WORDS.contains(&normalized.as_str()) {
                Ok(false)
            } else {
                Err("must be yes or no".to_owned())
            }
        }
        _ => Err("must be yes or no".to_owned()),
    }
}

fn text_of(value: &Value) -> Result<String, String> {
    match value {
        Value::String(text) => Ok(text.trim().to_owned()),
        Value::Number(number) => Ok(number.to_string()),
        Value::Bool(flag) => Ok(flag.to_string()),
        _ => Err("must be text".to_owned()),
    }
}

fn parse_number(value: &Value) -> Result<String, String> {
    if let Value::Number(number) = value {
        return Ok(number.to_string());
    }
    let text = text_of(value)?;
    let cleaned: String = text
        .chars()
        .filter(|character| character.is_ascii_digit() || matches!(character, '.' | ',' | '-'))
        .collect();
    let normalized = match (cleaned.rfind('.'), cleaned.rfind(',')) {
        (Some(dot), Some(comma)) if comma > dot => cleaned.replace('.', "").replace(',', "."),
        (Some(_), Some(_)) => cleaned.replace(',', ""),
        (None, Some(_)) => cleaned.replace(',', "."),
        _ => cleaned,
    };
    normalized
        .parse::<f64>()
        .map(|_| normalized.clone())
        .map_err(|_| "must be a number".to_owned())
}

fn parse_date(value: &Value) -> Result<String, String> {
    let text = text_of(value)?;
    let date_part = text.split(['T', ' ']).next().unwrap_or(&text);
    DATE_FORMATS
        .iter()
        .find_map(|format| NaiveDate::parse_from_str(date_part, format).ok())
        .map(|date| date.format("%Y-%m-%d").to_string())
        .ok_or_else(|| "must be a date such as 31/12/2026".to_owned())
}

fn match_option(field: &FieldInfo, value: &Value) -> Result<String, String> {
    let text = text_of(value)?;
    let wanted = normalize_name(&text);
    let options = field.options();
    options
        .iter()
        .find(|(option, label)| *option == text || normalize_name(label) == wanted)
        .map(|(option, _)| (*option).to_owned())
        .ok_or_else(|| {
            format!(
                "must be one of: {}",
                options
                    .iter()
                    .map(|(_, label)| *label)
                    .collect::<Vec<_>>()
                    .join(", ")
            )
        })
}

pub(crate) fn coerce(field: &FieldInfo, input: &Value, members: &Members) -> Result<Value, String> {
    let blank = match input {
        Value::Null => true,
        Value::String(text) => text.trim().is_empty(),
        _ => false,
    };
    let value = if blank {
        if field.kind == FieldType::Checkbox {
            Value::Bool(false)
        } else {
            Value::Null
        }
    } else {
        match field.kind {
            FieldType::Checkbox => Value::Bool(parse_bool(input)?),
            FieldType::Number | FieldType::Currency => Value::String(parse_number(input)?),
            FieldType::Date => Value::String(parse_date(input)?),
            FieldType::Select => Value::String(match_option(field, input)?),
            FieldType::MultiSelect => {
                let items: Vec<Value> = match input {
                    Value::Array(items) => items.clone(),
                    other => text_of(other)?
                        .split([';', ','])
                        .map(|item| Value::String(item.trim().to_owned()))
                        .filter(|item| item.as_str().is_some_and(|text| !text.is_empty()))
                        .collect(),
                };
                Value::Array(
                    items
                        .iter()
                        .map(|item| match_option(field, item).map(Value::String))
                        .collect::<Result<_, _>>()?,
                )
            }
            FieldType::User => Value::String(members.resolve(&text_of(input)?)?),
            FieldType::Text
            | FieldType::LongText
            | FieldType::Document
            | FieldType::Email
            | FieldType::Url
            | FieldType::Phone => Value::String(text_of(input)?),
            _ => return Err("this kind of field can only be changed in Aphel".to_owned()),
        }
    };
    if value.is_null() && field.definition.is_required {
        return Err("is required".to_owned());
    }
    if !value.is_null() {
        let raw = raw_from_json(&value).ok_or_else(|| "has an unsupported value".to_owned())?;
        validate_value(&field.definition, &raw).map_err(|error| error.message())?;
    }
    Ok(value)
}

pub(crate) fn shown(
    field: &FieldInfo,
    value: &Value,
    members: &Members,
    texts: &crate::texts::Texts,
) -> String {
    match display(field, value, members) {
        Value::Null => texts.empty.to_owned(),
        Value::Bool(true) => texts.yes.to_owned(),
        Value::Bool(false) => texts.no.to_owned(),
        Value::String(text) if text.is_empty() => texts.empty.to_owned(),
        Value::String(text) => text,
        Value::Array(items) => items
            .iter()
            .map(|item| {
                item.as_str()
                    .map_or_else(|| item.to_string(), str::to_owned)
            })
            .collect::<Vec<_>>()
            .join(", "),
        other => other.to_string(),
    }
}

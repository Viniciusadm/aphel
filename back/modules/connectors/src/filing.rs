use std::collections::BTreeMap;

use chrono::{DateTime, Datelike, NaiveDate, Utc};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{Filing, Folder};
use aphel_kernel::Ctx;
use aphel_sdk::connectors::{IntakeFiling, IntakeStatus};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    ArchivedFilter, Filter, FilterOperator, RecordQuery,
};

const MAX_VALUE_CHARS: usize = 120;
const MODIFIERS: [&str; 3] = ["digits", "upper", "lower"];
const FORBIDDEN: [char; 9] = ['<', '>', ':', '"', '/', '\\', '|', '?', '*'];

pub(crate) struct Resolved {
    pub(crate) root: String,
    pub(crate) target: String,
}

struct Placeholder<'a> {
    key: &'a str,
    modifiers: Vec<&'a str>,
}

enum Part<'a> {
    Text(&'a str),
    Value(Placeholder<'a>),
}

fn parse(template: &str) -> Result<Vec<Part<'_>>, String> {
    let mut parts = Vec::new();
    let mut rest = template;
    while let Some(start) = rest.find('{') {
        if start > 0 {
            parts.push(Part::Text(&rest[..start]));
        }
        let after = &rest[start + 1..];
        let end = after
            .find('}')
            .ok_or_else(|| "a { is not closed".to_owned())?;
        let mut pieces = after[..end].split('|').map(str::trim);
        let key = pieces.next().unwrap_or_default();
        let modifiers: Vec<&str> = pieces.collect();
        let valid_key = key
            .strip_prefix("owner.")
            .unwrap_or(key)
            .chars()
            .all(|character| character.is_ascii_alphanumeric() || character == '_');
        if key.is_empty() || key == "owner." || !valid_key {
            return Err(format!("{{{key}}} is not a valid placeholder"));
        }
        if let Some(unknown) = modifiers
            .iter()
            .find(|modifier| !MODIFIERS.contains(modifier))
        {
            return Err(format!(
                "|{unknown} is not known; use |digits, |upper or |lower"
            ));
        }
        parts.push(Part::Value(Placeholder { key, modifiers }));
        rest = &after[end + 1..];
    }
    if rest.contains('}') {
        return Err("a } has no matching {".to_owned());
    }
    if !rest.is_empty() {
        parts.push(Part::Text(rest));
    }
    Ok(parts)
}

fn segments(path: &str) -> Vec<&str> {
    path.split(['/', '\\'])
        .filter(|segment| !segment.is_empty())
        .collect()
}

fn is_absolute(path: &str) -> bool {
    let bytes = path.as_bytes();
    path.starts_with('/')
        || path.starts_with("\\\\")
        || (bytes.len() >= 3
            && bytes[0].is_ascii_alphabetic()
            && bytes[1] == b':'
            && (bytes[2] == b'\\' || bytes[2] == b'/'))
}

fn normalized(path: &str) -> String {
    let mut text = path.replace('\\', "/").to_lowercase();
    while text.ends_with('/') && text.len() > 1 {
        text.pop();
    }
    text
}

fn within(path: &str, root: &str) -> bool {
    let (path, root) = (normalized(path), normalized(root));
    path == root || path.starts_with(&format!("{}/", root.trim_end_matches('/')))
}

pub(crate) fn check_template(template: &str) -> Result<(), String> {
    if is_absolute(template) {
        return Err("write the path inside the destination folder, without the drive".to_owned());
    }
    let parts = segments(template);
    if parts.is_empty() {
        return Err("write the path of the file inside the destination folder".to_owned());
    }
    if parts
        .iter()
        .any(|segment| segment.trim() == ".." || segment.trim() == ".")
    {
        return Err("cannot use . or .. in the path".to_owned());
    }
    parse(template).map(|_| ())
}

pub(crate) fn check_root(root: &str) -> Result<(), String> {
    if !is_absolute(root) {
        return Err(
            "write the full path on the agent's computer, for example D:\\Clientes".to_owned(),
        );
    }
    if segments(root)
        .iter()
        .any(|segment| segment.trim() == ".." || segment.trim() == ".")
    {
        return Err("cannot use . or .. in the path".to_owned());
    }
    Ok(())
}

pub(crate) fn loops_back(folder_path: &str, include_subfolders: bool, filing: &Filing) -> bool {
    if !within(&filing.root, folder_path) {
        return false;
    }
    if include_subfolders {
        return true;
    }
    normalized(&filing.root) == normalized(folder_path)
        && [&filing.accepted, &filing.unaccepted]
            .into_iter()
            .flatten()
            .any(|template| segments(template).len() < 2)
}

fn clean(value: &str) -> String {
    let replaced: String = value
        .chars()
        .map(|character| {
            if character.is_control() || FORBIDDEN.contains(&character) {
                '-'
            } else {
                character
            }
        })
        .collect();
    replaced
        .trim()
        .trim_end_matches(['.', ' '])
        .chars()
        .take(MAX_VALUE_CHARS)
        .collect::<String>()
        .trim()
        .to_owned()
}

fn apply(value: String, modifiers: &[&str]) -> String {
    modifiers
        .iter()
        .fold(value, |value, modifier| match *modifier {
            "digits" => value.chars().filter(char::is_ascii_digit).collect(),
            "upper" => value.to_uppercase(),
            "lower" => value.to_lowercase(),
            _ => value,
        })
}

fn text_of(value: &Value) -> Option<String> {
    match value {
        Value::String(text) => Some(text.clone()),
        Value::Number(number) => Some(number.to_string()),
        Value::Bool(flag) => Some(flag.to_string()),
        Value::Object(object) => ["label", "name", "value"]
            .iter()
            .find_map(|key| object.get(*key).and_then(text_of)),
        _ => None,
    }
}

fn field(record: &Value, name: &str) -> Option<String> {
    [
        record.get(name),
        record.get("values").and_then(|values| values.get(name)),
        record
            .get("custom_fields")
            .and_then(|values| values.get(name)),
    ]
    .into_iter()
    .flatten()
    .find_map(text_of)
}

async fn owner_record(ctx: &Ctx<'_>, record_type: &str, id: &str) -> Option<Value> {
    let uuid = Uuid::parse_str(id).ok()?;
    if let Ok(Some(record)) = ctx.load_record(record_type, uuid).await {
        return Some(record);
    }
    let listing = aphel_sdk::record_context::list(
        ctx,
        record_type,
        RecordQuery {
            filter: Some(Filter::condition("id", FilterOperator::Eq, json!(id))),
            archived: ArchivedFilter::Include,
            window: ListWindow {
                offset: 0,
                limit: 1,
            },
            ..RecordQuery::default()
        },
    )
    .await
    .ok()?;
    listing.items.into_iter().next()
}

fn extension_of(name: &str) -> Option<&str> {
    name.rsplit_once('.')
        .map(|(_, extension)| extension)
        .filter(|extension| !extension.is_empty() && !extension.contains(['/', '\\']))
}

pub(crate) async fn resolve(
    ctx: &Ctx<'_>,
    folder: &Folder,
    status: IntakeStatus,
    original: &str,
    filing: Option<&IntakeFiling>,
    received_at: DateTime<Utc>,
) -> Result<Option<Resolved>, String> {
    let Some(config) = &folder.filing else {
        return Ok(None);
    };
    let template = match status {
        IntakeStatus::Accepted => config.accepted.as_deref(),
        IntakeStatus::Pending | IntakeStatus::Rejected => config.unaccepted.as_deref(),
    };
    let Some(template) = template.filter(|template| !template.trim().is_empty()) else {
        return Ok(None);
    };
    let filing = filing.cloned().unwrap_or_default();
    let name = filing
        .name
        .clone()
        .filter(|name| !name.trim().is_empty())
        .unwrap_or_else(|| original.to_owned());
    let date = filing
        .date
        .as_deref()
        .and_then(|date| NaiveDate::parse_from_str(date.get(..10).unwrap_or(date), "%Y-%m-%d").ok())
        .unwrap_or_else(|| received_at.date_naive());
    let mut values: BTreeMap<String, String> = filing.values.clone();
    values.insert("name".to_owned(), name);
    values.insert("original".to_owned(), original.to_owned());
    values.insert(
        "extension".to_owned(),
        extension_of(original).unwrap_or_default().to_lowercase(),
    );
    values.insert("year".to_owned(), format!("{:04}", date.year()));
    values.insert("month".to_owned(), format!("{:02}", date.month()));
    values.insert("day".to_owned(), format!("{:02}", date.day()));
    let mut owner: Option<Option<Value>> = None;
    let mut resolved_segments = Vec::new();
    for segment in segments(template) {
        let mut text = String::new();
        for part in parse(segment)? {
            match part {
                Part::Text(literal) => text.push_str(literal),
                Part::Value(placeholder) => {
                    let raw = match placeholder.key.strip_prefix("owner.") {
                        Some(field_name) => {
                            if owner.is_none() {
                                owner = Some(match (&filing.owner_type, &filing.owner_id) {
                                    (Some(record_type), Some(id)) => {
                                        owner_record(ctx, record_type, id).await
                                    }
                                    _ => None,
                                });
                            }
                            owner
                                .as_ref()
                                .and_then(Option::as_ref)
                                .and_then(|record| field(record, field_name))
                        }
                        None => values.get(placeholder.key).cloned(),
                    };
                    let value = clean(&apply(raw.unwrap_or_default(), &placeholder.modifiers));
                    if value.is_empty() {
                        return Err(format!(
                            "{{{}}} has no value for this file",
                            placeholder.key
                        ));
                    }
                    text.push_str(&value);
                }
            }
        }
        let text = clean(&text);
        if text.is_empty() || text == "." || text == ".." {
            return Err("the destination has an empty folder or file name".to_owned());
        }
        resolved_segments.push(text);
    }
    if let (Some(last), Some(extension)) = (resolved_segments.last_mut(), extension_of(original))
        && !last
            .to_lowercase()
            .ends_with(&format!(".{}", extension.to_lowercase()))
    {
        last.push('.');
        last.push_str(extension);
    }
    let separator = if config.root.contains('\\') {
        "\\"
    } else {
        "/"
    };
    let root = config.root.trim_end_matches(['/', '\\']).to_owned();
    let target = format!("{root}{separator}{}", resolved_segments.join(separator));
    if !within(&target, &config.root) {
        return Err("the destination is outside the destination folder".to_owned());
    }
    if within(&target, &folder.path) && folder.include_subfolders {
        return Err("the destination is inside the watched folder".to_owned());
    }
    Ok(Some(Resolved {
        root: config.root.clone(),
        target,
    }))
}

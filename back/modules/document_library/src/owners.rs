use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::Ctx;
use aphel_sdk::party::directory::{PartyLookup, PartyQuery, find_parties};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    ArchivedFilter, Filter, FilterOperator, RecordQuery,
};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};

use crate::model::OwnerRule;
use crate::recognize::compile;
use crate::vocabulary::Vocabulary;

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Owner {
    pub(crate) record: RecordRef,
    pub(crate) found_by: String,
}

fn candidates(value: &str) -> Vec<String> {
    let trimmed = value.trim().to_owned();
    let mut values = vec![trimmed.clone()];
    if trimmed.chars().all(|character| character.is_ascii_digit()) {
        let stripped = trimmed.trim_start_matches('0');
        let stripped = if stripped.is_empty() { "0" } else { stripped };
        for value in [stripped.to_owned(), format!("{stripped:0>6}")] {
            if !values.contains(&value) {
                values.push(value);
            }
        }
    }
    values
}

pub(crate) fn path_value(rule: &OwnerRule, path: &str) -> Option<String> {
    let regex = compile(&rule.pattern).ok()?;
    let found = regex.captures(path)?;
    found
        .name("value")
        .or_else(|| found.get(1))
        .map(|matched| matched.as_str().trim().to_owned())
        .filter(|value| !value.is_empty())
}

pub(crate) async fn by_field(
    ctx: &Ctx<'_>,
    record_type: &str,
    field: &str,
    value: &str,
) -> Result<Vec<Uuid>, AppError> {
    let listing = aphel_sdk::record_context::list(
        ctx,
        record_type,
        RecordQuery {
            filter: Some(Filter::condition(
                field,
                FilterOperator::In,
                json!(candidates(value)),
            )),
            archived: ArchivedFilter::Exclude,
            window: ListWindow {
                offset: 0,
                limit: 2,
            },
            ..RecordQuery::default()
        },
    )
    .await?;
    Ok(listing
        .items
        .iter()
        .filter_map(|record| {
            record
                .get("id")
                .and_then(Value::as_str)
                .and_then(|id| Uuid::parse_str(id).ok())
        })
        .collect())
}

pub(crate) async fn from_path(
    ctx: &Ctx<'_>,
    rules: &[OwnerRule],
    path: &str,
) -> Result<Option<Owner>, AppError> {
    for rule in rules {
        let Some(value) = path_value(rule, path) else {
            continue;
        };
        let Ok(record_type) = RecordType::parse(rule.record_type.clone()) else {
            continue;
        };
        let found = by_field(ctx, &rule.record_type, &rule.field, &value).await?;
        if let [id] = found.as_slice() {
            return Ok(Some(Owner {
                record: RecordRef::new(record_type, *id),
                found_by: format!("{} {value}", rule.field),
            }));
        }
    }
    Ok(None)
}

pub(crate) async fn from_identifiers(
    ctx: &Ctx<'_>,
    vocabulary: &Vocabulary,
    identifiers: &[String],
    record_types: &[String],
) -> Result<Option<Owner>, AppError> {
    for identifier in identifiers {
        let Some(scheme) = vocabulary.scheme_of(identifier) else {
            continue;
        };
        let mut query = PartyQuery::new(PartyLookup::Identifier {
            scheme: scheme.to_owned(),
            values: vec![identifier.clone()],
        });
        for record_type in record_types {
            if let Ok(record_type) = RecordType::parse(record_type.clone()) {
                query = query.of_type(record_type);
            }
        }
        let found = find_parties(ctx, &query).await?;
        if let Some(first) = found.first() {
            return Ok(Some(Owner {
                record: first.record.clone(),
                found_by: identifier.clone(),
            }));
        }
    }
    Ok(None)
}

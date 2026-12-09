use std::collections::BTreeSet;

use aphel_kernel::application::fields::{CustomFieldPorts, FieldSet};
use aphel_kernel::application::organization_admin::ListWindow;
use aphel_kernel::application::query::{
    ArchivedFilter, Filter, FilterOperator, RecordQuery, RecordQueryEngine, SortSpec,
};
use aphel_kernel::application::shared::{RecordRef, RecordType};
use aphel_kernel::database::Db;
use aphel_kernel::domain::access::AccessScope;
use aphel_kernel::domain::fields::{TextMask, normalize_phone};
use aphel_kernel::infrastructure::query::MySqlRecordQueryPorts;
use aphel_kernel::records::ChangedRecord;
use serde_json::{Value, json};
use uuid::Uuid;

use super::{ContactPointKind, PartyTraits};
use crate::{AppError, Ctx, FieldViolation};

pub const IDENTIFIER_TAKEN: &str = "party_identifier_taken";
pub const CPF: &str = "cpf";
pub const CNPJ: &str = "cnpj";

const BATCH: usize = 100;
const PAGE: u64 = 1000;
const BRAZIL_PREFIX: &str = "+55";

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PartyLookup {
    Email(Vec<String>),
    Phone(Vec<String>),
    Identifier { scheme: String, values: Vec<String> },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PartyQuery {
    pub lookup: PartyLookup,
    pub record_types: Option<Vec<RecordType>>,
    pub include_archived: bool,
}

impl PartyQuery {
    pub fn new(lookup: PartyLookup) -> Self {
        Self {
            lookup,
            record_types: None,
            include_archived: false,
        }
    }

    pub fn of_type(mut self, record_type: RecordType) -> Self {
        self.record_types
            .get_or_insert_with(Vec::new)
            .push(record_type);
        self
    }

    pub fn excluding_archived(mut self, exclude: bool) -> Self {
        self.include_archived = !exclude;
        self
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PartyMatch {
    pub record: RecordRef,
    pub field: String,
    pub value: String,
}

pub fn identifier_mask(scheme: &str) -> Option<TextMask> {
    match scheme {
        CPF => Some(TextMask::Cpf),
        CNPJ => Some(TextMask::Cnpj),
        _ => None,
    }
}

pub fn normalize_identifier(scheme: &str, value: &str) -> Option<String> {
    match identifier_mask(scheme) {
        Some(mask) => mask.normalize(value).ok(),
        None => {
            let code: String = value
                .chars()
                .filter(char::is_ascii_alphanumeric)
                .map(|character| character.to_ascii_uppercase())
                .collect();
            (!code.is_empty()).then_some(code)
        }
    }
}

fn brazil_mobile_without_nine(raw: &str) -> Option<String> {
    let digits: String = raw.chars().filter(char::is_ascii_digit).collect();
    let national = digits.strip_prefix("55")?;
    let (area, local) = national.split_at(national.len().min(2));
    (area.len() == 2 && local.len() == 8 && local.starts_with(['6', '7', '8', '9']))
        .then(|| format!("{BRAZIL_PREFIX}{area}9{local}"))
        .and_then(|phone| normalize_phone(&phone, "BR").ok())
}

pub fn phone_variants(raw: &str) -> Vec<String> {
    let Ok(phone) = normalize_phone(raw, "BR") else {
        return brazil_mobile_without_nine(raw)
            .map(|phone| {
                let mut variants = vec![phone.clone()];
                if let Some(national) = phone.strip_prefix(BRAZIL_PREFIX) {
                    variants.push(format!(
                        "{BRAZIL_PREFIX}{}{}",
                        &national[..2],
                        &national[3..]
                    ));
                }
                variants
            })
            .unwrap_or_default();
    };
    let mut variants = vec![phone.clone()];
    if let Some(national) = phone.strip_prefix(BRAZIL_PREFIX) {
        let (area, local) = national.split_at(national.len().min(2));
        match local.len() {
            8 if local.starts_with(['6', '7', '8', '9']) => {
                variants.push(format!("{BRAZIL_PREFIX}{area}9{local}"));
            }
            9 if local.starts_with('9') => {
                variants.push(format!("{BRAZIL_PREFIX}{area}{}", &local[1..]));
            }
            _ => {}
        }
    }
    variants
}

fn lookup_values(lookup: &PartyLookup) -> Vec<String> {
    let values: BTreeSet<String> = match lookup {
        PartyLookup::Email(values) => values
            .iter()
            .map(|value| value.trim().to_lowercase())
            .filter(|value| value.contains('@'))
            .collect(),
        PartyLookup::Phone(values) => values
            .iter()
            .flat_map(|value| phone_variants(value))
            .collect(),
        PartyLookup::Identifier { scheme, values } => values
            .iter()
            .filter_map(|value| normalize_identifier(scheme, value))
            .collect(),
    };
    values.into_iter().collect()
}

fn fields_for(
    lookup: &PartyLookup,
    capabilities: &aphel_kernel::application::fields::EntityTraits,
) -> Vec<String> {
    let Some(points) = capabilities.contact_points() else {
        return Vec::new();
    };
    match lookup {
        PartyLookup::Email(_) => points
            .fields(ContactPointKind::Email)
            .map(str::to_owned)
            .collect(),
        PartyLookup::Phone(_) => points
            .fields(ContactPointKind::Phone)
            .map(str::to_owned)
            .collect(),
        PartyLookup::Identifier { scheme, .. } => points
            .identifier_fields(scheme)
            .map(str::to_owned)
            .collect(),
    }
}

fn matches(lookup: &PartyLookup, stored: &str, wanted: &str) -> bool {
    match lookup {
        PartyLookup::Email(_) => stored.eq_ignore_ascii_case(wanted),
        PartyLookup::Phone(_) => stored == wanted,
        PartyLookup::Identifier { scheme, .. } => {
            normalize_identifier(scheme, stored).as_deref() == Some(wanted)
        }
    }
}

pub async fn find_parties(ctx: &Ctx<'_>, query: &PartyQuery) -> Result<Vec<PartyMatch>, AppError> {
    let values = lookup_values(&query.lookup);
    if values.is_empty() {
        return Ok(Vec::new());
    }
    let mut found = Vec::new();
    let definitions: Vec<_> = ctx
        .registry()
        .definitions()
        .filter(|definition| {
            query.record_types.as_ref().is_none_or(|types| {
                types
                    .iter()
                    .any(|record_type| record_type == &definition.record_type)
            })
        })
        .collect();
    for definition in definitions {
        if ctx.scope.scope_for(&definition.read_permission).is_none() {
            continue;
        }
        let visible =
            FieldSet::for_scope(ctx.fields().definitions(), definition, ctx.scope).await?;
        let fields: Vec<String> = fields_for(&query.lookup, &definition.capabilities)
            .into_iter()
            .filter(|field| !visible.is_hidden(field))
            .collect();
        if fields.is_empty() {
            continue;
        }
        for batch in values.chunks(BATCH) {
            let filter = Filter::or(
                fields
                    .iter()
                    .map(|field| Filter::condition(field, FilterOperator::In, json!(batch)))
                    .collect(),
            );
            let mut offset = 0;
            loop {
                let listing = crate::record_context::list(
                    ctx,
                    definition.record_type.as_str(),
                    RecordQuery {
                        filter: Some(filter.clone()),
                        sort: vec![SortSpec::asc("created_at"), SortSpec::asc("id")],
                        archived: if query.include_archived {
                            ArchivedFilter::Include
                        } else {
                            ArchivedFilter::Exclude
                        },
                        window: ListWindow {
                            offset,
                            limit: PAGE,
                        },
                        ..RecordQuery::default()
                    },
                )
                .await?;
                let count = listing.items.len() as u64;
                for record in &listing.items {
                    let Some(id) = record
                        .get("id")
                        .and_then(Value::as_str)
                        .and_then(|id| Uuid::parse_str(id).ok())
                    else {
                        continue;
                    };
                    for field in &fields {
                        let Some(stored) = record.get(field).and_then(Value::as_str) else {
                            continue;
                        };
                        if let Some(wanted) = batch
                            .iter()
                            .find(|wanted| matches(&query.lookup, stored, wanted))
                        {
                            found.push(PartyMatch {
                                record: RecordRef::new(definition.record_type.clone(), id),
                                field: field.clone(),
                                value: wanted.clone(),
                            });
                        }
                    }
                }
                if count < PAGE {
                    break;
                }
                offset += PAGE;
            }
        }
    }
    Ok(found)
}

pub async fn find_party(ctx: &Ctx<'_>, query: &PartyQuery) -> Result<Option<RecordRef>, AppError> {
    Ok(find_parties(ctx, query)
        .await?
        .into_iter()
        .next()
        .map(|found| found.record))
}

pub async fn ensure_unique_identifiers(pool: &Db, changed: &ChangedRecord) -> Result<(), AppError> {
    let Some(definition) = changed.registry.get(&changed.record_type) else {
        return Ok(());
    };
    let Some(points) = definition.capabilities.contact_points() else {
        return Ok(());
    };
    let ports = MySqlRecordQueryPorts::new(pool.clone(), changed.registry.clone());
    let engine = RecordQueryEngine::new(&ports);
    let system = AccessScope::system();
    let mut violations = Vec::new();
    for identifier in points.identifiers() {
        if !changed
            .changes
            .iter()
            .any(|change| change.field == identifier.field)
        {
            continue;
        }
        let Some(value) = changed
            .values
            .get(&identifier.field)
            .and_then(Value::as_str)
            .and_then(|value| normalize_identifier(&identifier.scheme, value))
        else {
            continue;
        };
        let others = engine
            .query(
                &system,
                changed.record_type.as_str(),
                RecordQuery {
                    filter: Some(Filter::and(vec![
                        Filter::condition(&identifier.field, FilterOperator::Eq, json!(value)),
                        Filter::condition(
                            "id",
                            FilterOperator::Neq,
                            json!(changed.record.record_id.to_string()),
                        ),
                    ])),
                    archived: ArchivedFilter::Include,
                    window: ListWindow {
                        offset: 0,
                        limit: 1,
                    },
                    ..RecordQuery::default()
                },
            )
            .await?;
        if !others.items.is_empty() {
            violations.push(FieldViolation::new(
                identifier.field.clone(),
                format!(
                    "another record already has this {}",
                    identifier.scheme.to_uppercase()
                ),
            ));
        }
    }
    if violations.is_empty() {
        return Ok(());
    }
    Err(AppError::invalid_fields_code(
        IDENTIFIER_TAKEN,
        "another record already has this identifier",
        violations,
    ))
}

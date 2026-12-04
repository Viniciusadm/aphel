use serde_json::Value;
use uuid::Uuid;

use crate::fields::model::Rule;
use crate::fields::rules::field_label;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{title_of, truncate};
use aphel_sdk::ai_fields::AiFieldKind;
use aphel_sdk::party::{ContactPointKind, PartyTraits};
use aphel_sdk::platform::application::directory::DirectoryUseCases;
use aphel_sdk::platform::application::fields::FieldSet;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{ArchivedFilter, RecordQuery};
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::platform::infrastructure::repositories::mysql_directory::MySqlUserDirectory;

const MAX_CHOICES: u64 = 200;
const MAX_DESCRIPTION_CHARS: usize = 400;
pub(crate) const EMAIL_SCHEME: &str = "email";
pub(crate) const PHONE_SCHEME: &str = "phone";

#[derive(Debug, Clone)]
pub(crate) struct Choice {
    pub(crate) id: String,
    pub(crate) label: String,
    pub(crate) description: Option<String>,
}

#[derive(Debug, Clone)]
pub(crate) struct Identify {
    pub(crate) record_type: String,
    pub(crate) schemes: Vec<String>,
}

#[derive(Debug, Clone)]
pub(crate) struct Target {
    pub(crate) rule: Rule,
    pub(crate) label: String,
    pub(crate) field_type: FieldType,
    pub(crate) choices: Vec<Choice>,
    pub(crate) identify: Option<Identify>,
}

impl Target {
    pub(crate) fn choice(&self, id: &str) -> Option<&Choice> {
        self.choices.iter().find(|choice| choice.id == id)
    }
}

fn describe(record: &Value, fields: &[String]) -> Option<String> {
    let parts: Vec<String> = fields
        .iter()
        .filter_map(|field| record.get(field).and_then(Value::as_str))
        .map(str::trim)
        .filter(|text| !text.is_empty())
        .map(|text| truncate(text, MAX_DESCRIPTION_CHARS))
        .collect();
    (!parts.is_empty()).then(|| parts.join(" | "))
}

async fn record_choices(ctx: &Ctx<'_>, target: &str) -> Result<Vec<Choice>, AppError> {
    let definition = ctx.registry().require(target)?.clone();
    let free_text = definition.capabilities.free_text_fields.clone();
    let listing = ctx
        .list_records(
            target,
            RecordQuery {
                archived: ArchivedFilter::Exclude,
                window: ListWindow {
                    offset: 0,
                    limit: MAX_CHOICES,
                },
                ..RecordQuery::default()
            },
        )
        .await?;
    Ok(listing
        .items
        .iter()
        .filter_map(|record| {
            let id = record.get("id").and_then(Value::as_str)?.to_owned();
            let label = title_of(ctx, target, record)?;
            Some(Choice {
                id,
                label,
                description: describe(record, &free_text),
            })
        })
        .collect())
}

async fn team_choices(ctx: &Ctx<'_>) -> Result<Vec<Choice>, AppError> {
    Ok(
        DirectoryUseCases::new(MySqlUserDirectory::new(ctx.pool().clone()))
            .list_teams()
            .await?
            .into_iter()
            .map(|team| Choice {
                id: team.id,
                label: team.name,
                description: None,
            })
            .collect(),
    )
}

fn identify_of(ctx: &Ctx<'_>, target: &str) -> Option<Identify> {
    let definition = ctx.registry().require(target).ok()?;
    let points = definition.capabilities.contact_points()?;
    let mut schemes: Vec<String> = points
        .identifiers()
        .iter()
        .map(|identifier| identifier.scheme.clone())
        .collect();
    if points.fields(ContactPointKind::Email).next().is_some() {
        schemes.push(EMAIL_SCHEME.to_owned());
    }
    if points.fields(ContactPointKind::Phone).next().is_some() {
        schemes.push(PHONE_SCHEME.to_owned());
    }
    schemes.dedup();
    (!schemes.is_empty()).then(|| Identify {
        record_type: target.to_owned(),
        schemes,
    })
}

pub(crate) async fn targets(
    ctx: &Ctx<'_>,
    fields: &FieldSet,
    rules: &[Rule],
    locale: &str,
) -> Result<Vec<Target>, AppError> {
    let mut out = Vec::new();
    for rule in rules {
        let Some(field) = fields.active().find(|field| field.key() == rule.field_key) else {
            continue;
        };
        let target_type = field.definition.config.target_record_type.clone();
        let mut target = Target {
            rule: rule.clone(),
            label: field_label(field, locale),
            field_type: field.definition.field_type,
            choices: Vec::new(),
            identify: None,
        };
        match (rule.kind, field.definition.field_type) {
            (AiFieldKind::Classify, FieldType::Select) => {
                target.choices = field
                    .definition
                    .options
                    .iter()
                    .filter(|option| option.is_active)
                    .map(|option| Choice {
                        id: option.value.clone(),
                        label: option.label.clone(),
                        description: None,
                    })
                    .collect();
            }
            (AiFieldKind::Classify, FieldType::Team) => {
                target.choices = team_choices(ctx).await?;
            }
            (AiFieldKind::Classify, FieldType::Record) => {
                let Some(record_type) = target_type else {
                    continue;
                };
                target.choices = record_choices(ctx, &record_type).await?;
            }
            (AiFieldKind::Identify, FieldType::Record) => {
                let Some(identify) = target_type
                    .as_deref()
                    .and_then(|target| identify_of(ctx, target))
                else {
                    continue;
                };
                target.identify = Some(identify);
            }
            (AiFieldKind::Extract, _) => {}
            _ => continue,
        }
        if rule.kind == AiFieldKind::Classify && target.choices.is_empty() {
            continue;
        }
        out.push(target);
    }
    Ok(out)
}

pub(crate) async fn label_for(ctx: &Ctx<'_>, target: &Target, value: &Value) -> Option<String> {
    let text = match value {
        Value::String(text) => text.clone(),
        Value::Number(number) => return Some(number.to_string()),
        _ => return None,
    };
    if let Some(choice) = target.choice(&text) {
        return Some(choice.label.clone());
    }
    if let Some(identify) = &target.identify
        && let Ok(id) = Uuid::parse_str(&text)
    {
        return ctx
            .load_record(&identify.record_type, id)
            .await
            .ok()
            .flatten()
            .and_then(|record| title_of(ctx, &identify.record_type, &record));
    }
    Some(text)
}

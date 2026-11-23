use crate::application::fields::{EntityDefinition, SystemField};
use crate::domain::fields::{FieldConfig, FieldType};
use crate::errors::AppError;

pub fn field(
    key: &str,
    label: impl Into<crate::application::fields::LocalizedLabels>,
    field_type: FieldType,
) -> Result<SystemField, AppError> {
    SystemField::new(key, label, field_type, key)
}

pub fn record_field(
    key: &str,
    label: impl Into<crate::application::fields::LocalizedLabels>,
    target: &str,
) -> Result<SystemField, AppError> {
    Ok(
        field(key, label, FieldType::Record)?.with_config(FieldConfig {
            target_record_type: Some(target.to_owned()),
            ..FieldConfig::default()
        }),
    )
}

pub fn timestamps() -> Result<Vec<SystemField>, AppError> {
    Ok(vec![
        field(
            "created_at",
            crate::labels("Created at"),
            FieldType::DateTime,
        )?
        .read_only(),
        field(
            "updated_at",
            crate::labels("Updated at"),
            FieldType::DateTime,
        )?
        .read_only(),
    ])
}

pub const PRIORITY_LOW: &str = "low";
pub const PRIORITY_NORMAL: &str = "normal";
pub const PRIORITY_HIGH: &str = "high";
pub const PRIORITY_URGENT: &str = "urgent";
pub const PRIORITIES: [&str; 4] = [
    PRIORITY_LOW,
    PRIORITY_NORMAL,
    PRIORITY_HIGH,
    PRIORITY_URGENT,
];

pub fn priority_field(
    key: &str,
    label: Option<super::LocalizedLabels>,
) -> Result<SystemField, AppError> {
    Ok(field(
        key,
        label.unwrap_or_else(|| crate::labels("Priority")),
        FieldType::Select,
    )?
    .with_option(PRIORITY_LOW, crate::labels("Low"), Some("#6e7781"))
    .with_option(PRIORITY_NORMAL, crate::labels("Normal"), Some("#1f6feb"))
    .with_option(PRIORITY_HIGH, crate::labels("High"), Some("#bf8700"))
    .with_option(PRIORITY_URGENT, crate::labels("Urgent"), Some("#cf222e")))
}

pub fn with_fields(definition: EntityDefinition, fields: Vec<SystemField>) -> EntityDefinition {
    fields
        .into_iter()
        .fold(definition, EntityDefinition::system_field)
}

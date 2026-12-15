use std::collections::HashMap;

use serde_json::Value;
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::{ConfigReferenceKind, record_reference_kind, reference_keys};
use aphel_sdk::platform::application::fields::RecordTypeRegistry;
use aphel_sdk::platform::database::Db;

pub(crate) type ReferenceFields = Vec<(String, ConfigReferenceKind)>;

pub(crate) fn reference_fields(
    registry: &RecordTypeRegistry,
    record_type: &str,
) -> ReferenceFields {
    registry
        .require(record_type)
        .map(|definition| {
            definition
                .system_fields
                .iter()
                .filter_map(|field| {
                    let target = field.config.target_record_type.as_deref()?;
                    Some((
                        field.key.as_str().to_owned(),
                        record_reference_kind(target)?,
                    ))
                })
                .collect()
        })
        .unwrap_or_default()
}

#[derive(Default)]
pub(crate) struct KeyIndex {
    keys: HashMap<ConfigReferenceKind, HashMap<Uuid, String>>,
}

impl KeyIndex {
    pub(crate) async fn load(pool: &Db, kinds: Vec<ConfigReferenceKind>) -> Result<Self, AppError> {
        let mut index = Self::default();
        let mut kinds = kinds;
        kinds.sort_by_key(|kind| kind.key());
        kinds.dedup();
        for kind in kinds {
            let keys = reference_keys(pool, kind).await?;
            index.keys.insert(kind, keys);
        }
        Ok(index)
    }

    pub(crate) fn key_of(&self, kind: ConfigReferenceKind, id: &str) -> Option<String> {
        let id = Uuid::parse_str(id).ok()?;
        self.keys.get(&kind)?.get(&id).cloned()
    }

    pub(crate) fn id_of(&self, kind: ConfigReferenceKind, key: &str) -> Option<Uuid> {
        self.keys
            .get(&kind)?
            .iter()
            .find(|(_, known)| known.as_str() == key)
            .map(|(id, _)| *id)
    }
}

pub(crate) fn is_id(value: &str) -> bool {
    Uuid::parse_str(value).is_ok()
}

pub(crate) fn rewrite(
    value: &mut Value,
    fields: &ReferenceFields,
    translate: &mut dyn FnMut(ConfigReferenceKind, &str) -> Option<String>,
) {
    match value {
        Value::Array(items) => {
            for item in items {
                rewrite(item, fields, translate);
            }
        }
        Value::Object(map) => {
            let kind = map
                .get("field")
                .and_then(Value::as_str)
                .and_then(|field| fields.iter().find(|(key, _)| key == field))
                .map(|(_, kind)| *kind);
            for (key, child) in map.iter_mut() {
                match (key.as_str(), kind) {
                    ("value", Some(kind)) => translate_value(child, kind, translate),
                    ("value", None) => {}
                    _ => rewrite(child, fields, translate),
                }
            }
        }
        _ => {}
    }
}

fn translate_value(
    value: &mut Value,
    kind: ConfigReferenceKind,
    translate: &mut dyn FnMut(ConfigReferenceKind, &str) -> Option<String>,
) {
    match value {
        Value::String(text) => {
            if let Some(translated) = translate(kind, text) {
                *text = translated;
            }
        }
        Value::Array(items) => {
            for item in items {
                translate_value(item, kind, translate);
            }
        }
        _ => {}
    }
}

use std::sync::Arc;

use serde_json::{Value, json};

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::fields::{
    DRAFT_PREFIX, EntityDeclaration, EntityDefinition, LocalizedLabels,
};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::records::GenericRecordHandler;

pub(crate) const ARTICLE: &str = "knowledge.article";
pub(crate) const READ: &str = "knowledge.article.read";
pub(crate) const CREATE: &str = "knowledge.article.create";
pub(crate) const UPDATE: &str = "knowledge.article.update";
pub(crate) const DELETE: &str = "knowledge.article.delete";
pub(crate) const PUBLISH: &str = "knowledge.publish";
pub(crate) const STATE_FIELD: &str = "publication_state";
pub(crate) const PUBLISHED: &str = "published";
const FIELD_LABELS: [(&str, &str); 4] = [
    ("title", "Title"),
    ("summary", "Summary"),
    ("body", "Content"),
    ("team_id", "Responsible team"),
];

pub(crate) fn labels(key: &str) -> LocalizedLabels {
    LocalizedLabels::from_catalog(include_str!("../locales/labels.json"), key)
}

fn declaration() -> Result<EntityDeclaration, AppError> {
    serde_json::from_value(json!({
        "key": "article",
        "label": "Article",
        "label_plural": "Articles",
        "icon": "book-open",
        "storage": "managed",
        "owner_enabled": false,
        "permission_scope": "organization",
        "title_field": "title",
        "fields": [
            { "key": "title", "label": "Title", "type": "text", "required": true, "searchable": true,
              "max_length": 200, "published_by": "publication" },
            { "key": "summary", "label": "Summary", "type": "long_text", "searchable": true,
              "max_length": 600, "published_by": "publication" },
            { "key": "body", "label": "Content", "type": "long_text", "searchable": true,
              "max_length": 65535, "published_by": "publication" },
            { "key": "team_id", "label": "Responsible team", "type": "team" }
        ]
    }))
    .map_err(|error| AppError::Configuration(format!("knowledge article declaration: {error}")))
}

pub(crate) fn definition() -> Result<EntityDefinition, AppError> {
    let mut definition = declaration()?
        .definition(ARTICLE, Permission::from_static(READ))?
        .team_column("team_id")
        .with_trait("ui.plural_labels", labels("Articles"))
        .with_trait("ui.primary_type", ())
        .with_trait("ui.singular_labels", labels("Article"))
        .handler(Arc::new(GenericRecordHandler::new(
            RecordType::from_static(ARTICLE),
        )));
    definition.capabilities = definition.capabilities.clone().web_path("knowledge");
    for field in &mut definition.system_fields {
        let key = field.key.as_str();
        let base = key.strip_prefix(DRAFT_PREFIX).unwrap_or(key);
        if let Some((_, label)) = FIELD_LABELS.iter().find(|(field, _)| *field == base) {
            field.labels = labels(label);
        }
    }
    Ok(definition)
}

pub(crate) struct PublishedText {
    pub(crate) title: String,
    pub(crate) summary: String,
    pub(crate) body: String,
}

fn text(values: &Value, key: &str) -> String {
    values
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_owned()
}

pub(crate) fn published(values: &Value) -> Option<PublishedText> {
    if values.get(STATE_FIELD).and_then(Value::as_str) != Some(PUBLISHED) {
        return None;
    }
    Some(PublishedText {
        title: text(values, "title"),
        summary: text(values, "summary"),
        body: text(values, "body"),
    })
}

impl PublishedText {
    pub(crate) fn chunks(&self) -> Vec<String> {
        crate::chunks::chunks(&self.title, &self.summary, &self.body)
    }
}

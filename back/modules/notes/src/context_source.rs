use crate::domain::ListNotesQuery;
use crate::http::NoteResponse;
use aphel_kernel::{Ctx, errors::AppError};
use aphel_sdk::ai::{
    AiContextRequest, AiContextSection, AiContextSource, label_of, source_of, truncate,
};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use serde_json::{Map, Value, json};

const NOTE: &str = "notes.note";
const LIMIT: u64 = 10;
const MAX_BODY_CHARS: usize = 600;

pub(crate) struct ContextSource;

#[async_trait::async_trait]
impl AiContextSource for ContextSource {
    fn key(&self) -> &'static str {
        "notes.recent"
    }

    fn applies_to(&self, record_type: &str) -> bool {
        record_type != NOTE
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError> {
        let listing = crate::service::list(
            ctx,
            ListNotesQuery {
                record_type: request.record_type.to_owned(),
                record_id: request.record_id.to_string(),
                parent_id: None,
            },
            ListWindow {
                offset: 0,
                limit: LIMIT,
            },
        )
        .await?;
        let mut notes = Vec::new();
        let mut sources = Vec::new();
        for note in listing.items {
            let item = serde_json::to_value(NoteResponse::from(note))
                .map_err(|error| AppError::Internal(error.to_string()))?;
            let mut entry = Map::new();
            entry.insert(
                "date".to_owned(),
                item.get("created_at").cloned().unwrap_or(Value::Null),
            );
            if request.include_personal
                && let Some(author) = item.get("author").and_then(label_of)
            {
                entry.insert("author".to_owned(), json!(author));
            }
            entry.insert(
                "body".to_owned(),
                json!(truncate(
                    item.get("body").and_then(Value::as_str).unwrap_or_default(),
                    MAX_BODY_CHARS
                )),
            );
            if let Some(mut source) = source_of(NOTE, &item) {
                source.label = None;
                sources.push(source);
            }
            notes.push(Value::Object(entry));
        }
        Ok(vec![
            AiContextSection::new("recent_notes", Value::Array(notes)).with_sources(sources),
        ])
    }
}

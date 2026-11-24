use crate::domain::ListActivitiesQuery;
use crate::http::ActivityResponse;
use aphel_kernel::{Ctx, errors::AppError};
use aphel_sdk::ai::{AiContextRequest, AiContextSection, AiContextSource, source_of, truncate};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::RecordQuery;
use aphel_sdk::platform::application::shared::RecordType;
use serde_json::{Map, Value, json};

const TASK: &str = "tasks.task";
const LIMIT: u64 = 10;
const MAX_DESCRIPTION_CHARS: usize = 400;
const KEYS: [&str; 6] = [
    "title",
    "tasks.type",
    "status",
    "priority",
    "due_at",
    "completed_at",
];

pub(crate) struct ContextSource;

#[async_trait::async_trait]
impl AiContextSource for ContextSource {
    fn key(&self) -> &'static str {
        "tasks.recent"
    }

    fn applies_to(&self, record_type: &str) -> bool {
        record_type != TASK
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError> {
        let listing = crate::service::list(
            ctx,
            ListActivitiesQuery {
                record_type: Some(request.record_type.to_owned()),
                record_id: Some(request.record_id.to_string()),
                my_open: false,
                query: RecordQuery {
                    window: ListWindow {
                        offset: 0,
                        limit: LIMIT,
                    },
                    ..RecordQuery::default()
                },
            },
        )
        .await?;
        let items: Vec<ActivityResponse> = listing.items.into_iter().map(Into::into).collect();
        let items = ctx
            .redacted_items(ctx.scope, &RecordType::from_static(TASK), items)
            .await?;
        let mut tasks = Vec::new();
        let mut sources = Vec::new();
        for item in items {
            let mut projected: Map<String, Value> = KEYS
                .iter()
                .filter_map(|key| {
                    item.get(*key)
                        .map(|value| ((*key).to_owned(), value.clone()))
                })
                .collect();
            if let Some(description) = item.get("description").and_then(Value::as_str) {
                projected.insert(
                    "description".to_owned(),
                    json!(truncate(description, MAX_DESCRIPTION_CHARS)),
                );
            }
            sources.extend(source_of(TASK, &item));
            tasks.push(
                request
                    .policy
                    .clean(ctx, TASK, &Value::Object(projected))
                    .await,
            );
        }
        Ok(vec![
            AiContextSection::new("recent_activities", Value::Array(tasks)).with_sources(sources),
        ])
    }
}

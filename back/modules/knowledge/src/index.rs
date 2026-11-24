use std::sync::Arc;

use async_trait::async_trait;
use serde_json::json;
use uuid::Uuid;

use crate::article::{ARTICLE, PUBLISHED, STATE_FIELD, published};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiVectorGroup, AiVectorItem, AiVectorSource};
use aphel_sdk::module::WorkerEnv;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    Filter, FilterOperator, RecordQuery, RecordQueryEngine,
};
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer};
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const COLLECTION: &str = "knowledge";
pub(crate) const EMBED_TASK: &str = "knowledge.embeddings";
const CONSUMER: &str = "knowledge.index";
const PAGE: u64 = 200;

pub(crate) async fn ready(ctx: &Ctx<'_>) -> Result<bool, AppError> {
    match aphel_sdk::ai::gateway(ctx) {
        Ok(gateway) => gateway.is_routed(ctx, EMBED_TASK).await,
        Err(_) => Ok(false),
    }
}

fn group(id: Uuid, chunks: Vec<String>) -> AiVectorGroup {
    AiVectorGroup {
        group: id.to_string(),
        items: chunks
            .into_iter()
            .enumerate()
            .map(|(index, text)| AiVectorItem {
                item_id: index.to_string(),
                text,
            })
            .collect(),
    }
}

pub(crate) async fn sync(ctx: &Ctx<'_>, id: Uuid) -> Result<(), AppError> {
    if !ready(ctx).await? {
        return Ok(());
    }
    let index = aphel_sdk::ai::vector_index(ctx)?;
    let text = ctx
        .load_record(ARTICLE, id)
        .await?
        .as_ref()
        .and_then(published);
    match text {
        Some(text) => {
            index
                .replace(ctx, EMBED_TASK, COLLECTION, group(id, text.chunks()))
                .await
        }
        None => index.remove(ctx, COLLECTION, &id.to_string()).await,
    }
}

pub(crate) struct IndexConsumer {
    env: WorkerEnv,
}

impl IndexConsumer {
    pub(crate) fn shared(env: WorkerEnv) -> Arc<dyn EventConsumer> {
        Arc::new(Self { env })
    }
}

#[async_trait]
impl EventConsumer for IndexConsumer {
    fn name(&self) -> &str {
        CONSUMER
    }

    fn accepts(&self, event_type: &str) -> bool {
        event_type == aphel_contract_publication::ACTIVATED
            || event_type == aphel_contract_publication::WITHDRAWN
            || event_type.starts_with("knowledge.article.")
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let Some(record) = &event.record else {
            return Ok(());
        };
        if record.record_type.as_str() != ARTICLE {
            return Ok(());
        }
        let scope = AccessScope::system();
        let ctx = self.env.ctx(&scope).await?;
        sync(&ctx, record.record_id).await
    }
}

pub(crate) struct ArticleVectors;

#[async_trait]
impl AiVectorSource for ArticleVectors {
    fn collection(&self) -> &'static str {
        COLLECTION
    }

    fn task(&self) -> &'static str {
        EMBED_TASK
    }

    async fn groups(&self, ctx: &Ctx<'_>) -> Result<Vec<AiVectorGroup>, AppError> {
        let query = ctx.query();
        let engine = RecordQueryEngine::new(&query);
        let mut groups = Vec::new();
        let mut offset = 0;
        loop {
            let listing = engine
                .query(
                    ctx.scope,
                    ARTICLE,
                    RecordQuery {
                        filter: Some(Filter::condition(
                            STATE_FIELD,
                            FilterOperator::Eq,
                            json!(PUBLISHED),
                        )),
                        window: ListWindow {
                            offset,
                            limit: PAGE,
                        },
                        ..RecordQuery::default()
                    },
                )
                .await?;
            let count = listing.items.len() as u64;
            for id in listing.items {
                if let Some(text) = ctx
                    .load_record(ARTICLE, id)
                    .await?
                    .as_ref()
                    .and_then(published)
                {
                    groups.push(group(id, text.chunks()));
                }
            }
            offset += PAGE;
            if count < PAGE {
                break;
            }
        }
        Ok(groups)
    }
}

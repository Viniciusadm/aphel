use std::collections::{HashMap, HashSet};

use async_trait::async_trait;
use serde_json::{Value, json};

use crate::gateway::Gateway;
use crate::vector_store::{self, NewVector};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{
    AiCallOptions, AiGateway, AiVectorGroup, AiVectorIndex, AiVectorItem, AiVectorMatch,
};
use aphel_sdk::module::WorkerEnv;
use aphel_sdk::platform::application::files::sha256_hex;
use aphel_sdk::platform::application::shared::{Job, JobContext, JobHandler};
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const INVALID_VECTOR_ITEM: &str = "ai_invalid_vector_item";
pub(crate) const REINDEX_JOB: &str = "ai.reindex_vectors";
const BATCH: usize = 64;
const MAX_KEY_CHARS: usize = 100;
const MAX_RESULTS: usize = 50;

fn invalid(message: impl Into<String>) -> AppError {
    AppError::validation_code(INVALID_VECTOR_ITEM, message)
}

fn check_key(name: &str, value: &str) -> Result<(), AppError> {
    if value.trim().is_empty() || value.chars().count() > MAX_KEY_CHARS {
        return Err(invalid(format!(
            "{name} must have between 1 and {MAX_KEY_CHARS} characters"
        )));
    }
    Ok(())
}

fn normalized(mut vector: Vec<f32>) -> Vec<f32> {
    let norm = vector.iter().map(|value| value * value).sum::<f32>().sqrt();
    if norm > 0.0 {
        for value in &mut vector {
            *value /= norm;
        }
    }
    vector
}

fn dot(left: &[f32], right: &[f32]) -> f32 {
    if left.len() != right.len() {
        return f32::MIN;
    }
    left.iter().zip(right).map(|(a, b)| a * b).sum()
}

async fn embed_all(
    ctx: &Ctx<'_>,
    task: &str,
    texts: Vec<String>,
) -> Result<(String, Vec<Vec<f32>>), AppError> {
    let mut model = String::new();
    let mut vectors = Vec::with_capacity(texts.len());
    for chunk in texts.chunks(BATCH) {
        let embeddings = Gateway
            .embed(ctx, AiCallOptions::task(task), chunk.to_vec())
            .await?;
        if embeddings.vectors.len() != chunk.len() {
            return Err(AppError::unavailable_code(
                crate::gateway::INVALID_RESPONSE,
                "the embedding model returned a different number of vectors",
            ));
        }
        model = embeddings.model;
        vectors.extend(embeddings.vectors.into_iter().map(normalized));
    }
    Ok((model, vectors))
}

pub(crate) async fn replace_group(
    ctx: &Ctx<'_>,
    task: &str,
    collection: &str,
    group: AiVectorGroup,
    force: bool,
) -> Result<(), AppError> {
    check_key("collection", collection)?;
    check_key("group", &group.group)?;
    let mut seen = HashSet::new();
    let items: Vec<AiVectorItem> = group
        .items
        .into_iter()
        .filter(|item| !item.text.trim().is_empty())
        .filter(|item| seen.insert(item.item_id.clone()))
        .collect();
    for item in &items {
        check_key("item_id", &item.item_id)?;
    }
    if items.is_empty() {
        return vector_store::remove_group(ctx.pool(), collection, &group.group).await;
    }
    let stored: HashMap<String, (String, String)> =
        vector_store::group_items(ctx.pool(), collection, &group.group)
            .await?
            .into_iter()
            .map(|item| (item.item_id, (item.model, item.text_hash)))
            .collect();
    let hashes: Vec<String> = items
        .iter()
        .map(|item| sha256_hex(item.text.as_bytes()))
        .collect();
    let unchanged = |index: usize| {
        !force
            && stored
                .get(&items[index].item_id)
                .is_some_and(|(_, hash)| *hash == hashes[index])
    };
    let mut pending: Vec<usize> = (0..items.len())
        .filter(|index| !unchanged(*index))
        .collect();
    let keep: Vec<String> = items.iter().map(|item| item.item_id.clone()).collect();
    if pending.is_empty() {
        return vector_store::save_group(ctx.pool(), collection, &group.group, "", &keep, &[])
            .await;
    }
    let (model, mut vectors) = embed_all(
        ctx,
        task,
        pending
            .iter()
            .map(|index| items[*index].text.clone())
            .collect(),
    )
    .await?;
    let stale: Vec<usize> = (0..items.len())
        .filter(|index| unchanged(*index))
        .filter(|index| {
            stored
                .get(&items[*index].item_id)
                .is_some_and(|(stored_model, _)| *stored_model != model)
        })
        .collect();
    if !stale.is_empty() {
        let (_, more) = embed_all(
            ctx,
            task,
            stale
                .iter()
                .map(|index| items[*index].text.clone())
                .collect(),
        )
        .await?;
        pending.extend(stale);
        vectors.extend(more);
    }
    let rows: Vec<NewVector<'_>> = pending
        .iter()
        .zip(&vectors)
        .map(|(index, vector)| NewVector {
            item_id: &items[*index].item_id,
            text_hash: &hashes[*index],
            vector,
        })
        .collect();
    vector_store::save_group(ctx.pool(), collection, &group.group, &model, &keep, &rows).await
}

pub(crate) struct Index;

#[async_trait]
impl AiVectorIndex for Index {
    async fn replace(
        &self,
        ctx: &Ctx<'_>,
        task: &str,
        collection: &str,
        group: AiVectorGroup,
    ) -> Result<(), AppError> {
        replace_group(ctx, task, collection, group, false).await
    }

    async fn remove(&self, ctx: &Ctx<'_>, collection: &str, group: &str) -> Result<(), AppError> {
        vector_store::remove_group(ctx.pool(), collection, group).await
    }

    async fn nearest(
        &self,
        ctx: &Ctx<'_>,
        task: &str,
        collection: &str,
        query: &str,
        limit: usize,
        groups: Option<&[String]>,
    ) -> Result<Vec<AiVectorMatch>, AppError> {
        if query.trim().is_empty() || limit == 0 {
            return Ok(Vec::new());
        }
        let (model, vectors) = embed_all(ctx, task, vec![query.to_owned()]).await?;
        let Some(query) = vectors.into_iter().next() else {
            return Ok(Vec::new());
        };
        let mut matches: Vec<AiVectorMatch> =
            vector_store::vectors(ctx.pool(), collection, &model, groups)
                .await?
                .into_iter()
                .map(|stored| AiVectorMatch {
                    score: dot(&query, &stored.vector),
                    group: stored.group_id,
                    item_id: stored.item_id,
                })
                .filter(|found| found.score > 0.0)
                .collect();
        matches.sort_by(|left, right| right.score.total_cmp(&left.score));
        matches.truncate(limit.min(MAX_RESULTS));
        Ok(matches)
    }
}

pub(crate) fn reindex_job() -> Job {
    Job::new(REINDEX_JOB, json!({})).with_unique_key(REINDEX_JOB)
}

pub(crate) struct Reindex {
    env: WorkerEnv,
}

impl Reindex {
    pub(crate) fn new(env: WorkerEnv) -> Self {
        Self { env }
    }
}

#[async_trait]
impl JobHandler for Reindex {
    fn kind(&self) -> &str {
        REINDEX_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let scope = AccessScope::system();
        let ctx = self.env.ctx(&scope).await?;
        for source in aphel_sdk::ai::vector_sources(&ctx) {
            if !Gateway.is_routed(&ctx, source.task()).await? {
                continue;
            }
            for group in source.groups(&ctx).await? {
                replace_group(&ctx, source.task(), source.collection(), group, true).await?;
            }
        }
        Ok(())
    }
}

use std::collections::HashSet;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use utoipa::ToSchema;
use uuid::Uuid;

use crate::article::{ARTICLE, PublishedText, READ, published};
use crate::index::{COLLECTION, EMBED_TASK, ready};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::ai::truncate;
use aphel_sdk::ai_knowledge::{KnowledgeUse, PROCEDURE};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::Permission;

pub(crate) const INVALID_QUERY: &str = "knowledge_invalid_query";
const MIN_QUERY_CHARS: usize = 2;
const MAX_QUERY_CHARS: usize = 500;
const DEFAULT_LIMIT: u32 = 5;
const MAX_LIMIT: u32 = 10;
const MAX_EXCERPT_CHARS: usize = 1_500;
const MEANING: &str = "meaning";
const TEXT: &str = "text";
const MIN_WORD_CHARS: usize = 4;
const MAX_WORDS: usize = 8;

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct SearchInput {
    #[schema(example = "como emitir a segunda via do boleto")]
    pub(crate) query: String,
    #[serde(default)]
    #[schema(example = 5)]
    pub(crate) limit: Option<u32>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct SearchItem {
    pub(crate) article_id: String,
    pub(crate) title: String,
    pub(crate) excerpt: String,
    pub(crate) score: f64,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct SearchOutput {
    #[schema(example = "meaning")]
    pub(crate) mode: String,
    pub(crate) items: Vec<SearchItem>,
}

pub(crate) fn input_schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "query": { "type": "string", "minLength": MIN_QUERY_CHARS, "maxLength": MAX_QUERY_CHARS,
                       "description": "What to look for, in the words of the question" },
            "limit": { "type": "integer", "minimum": 1, "maximum": MAX_LIMIT }
        },
        "required": ["query"],
        "additionalProperties": false
    })
}

pub(crate) fn output_schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "mode": { "type": "string", "enum": [MEANING, TEXT] },
            "items": {
                "type": "array",
                "items": {
                    "type": "object",
                    "properties": {
                        "article_id": { "type": "string" },
                        "title": { "type": "string" },
                        "excerpt": { "type": "string" },
                        "score": { "type": "number" }
                    }
                }
            }
        }
    })
}

fn validate(input: &SearchInput) -> Result<(String, usize), AppError> {
    let query = input.query.trim().to_owned();
    let length = query.chars().count();
    if !(MIN_QUERY_CHARS..=MAX_QUERY_CHARS).contains(&length) {
        return Err(AppError::invalid_fields_code(
            INVALID_QUERY,
            "invalid knowledge base search",
            vec![FieldViolation::new(
                "query",
                format!("write between {MIN_QUERY_CHARS} and {MAX_QUERY_CHARS} characters"),
            )],
        ));
    }
    let limit = input.limit.unwrap_or(DEFAULT_LIMIT);
    if !(1..=MAX_LIMIT).contains(&limit) {
        return Err(AppError::invalid_fields_code(
            INVALID_QUERY,
            "invalid knowledge base search",
            vec![FieldViolation::new(
                "limit",
                format!("must be between 1 and {MAX_LIMIT}"),
            )],
        ));
    }
    Ok((query, limit as usize))
}

async fn readable(ctx: &Ctx<'_>, id: Uuid) -> Result<Option<PublishedText>, AppError> {
    match ctx.load_record(ARTICLE, id).await {
        Ok(found) => Ok(found.as_ref().and_then(published)),
        Err(AppError::NotFound(_) | AppError::Forbidden(_)) => Ok(None),
        Err(error) => Err(error),
    }
}

async fn by_meaning(ctx: &Ctx<'_>, query: &str, limit: usize) -> Result<Vec<SearchItem>, AppError> {
    let index = aphel_sdk::ai::vector_index(ctx)?;
    let matches = index
        .nearest(ctx, EMBED_TASK, COLLECTION, query, limit * 4, None)
        .await?;
    let mut seen = HashSet::new();
    let mut items = Vec::new();
    for found in matches {
        if items.len() == limit || !seen.insert(found.group.clone()) {
            continue;
        }
        let Ok(id) = Uuid::parse_str(&found.group) else {
            continue;
        };
        let Some(text) = readable(ctx, id).await? else {
            continue;
        };
        let chunk = found
            .item_id
            .parse::<usize>()
            .ok()
            .and_then(|index| text.chunks().into_iter().nth(index))
            .unwrap_or_else(|| text.summary.clone());
        items.push(SearchItem {
            article_id: found.group,
            title: text.title,
            excerpt: truncate(&chunk, MAX_EXCERPT_CHARS),
            score: f64::from(found.score),
        });
    }
    Ok(items)
}

async fn find_text(
    search: &dyn aphel_sdk::search::SearchQuery,
    ctx: &Ctx<'_>,
    query: &str,
    limit: u32,
) -> Result<Vec<aphel_sdk::search::SearchMatch>, AppError> {
    match search.find(ctx, ARTICLE, query, limit).await {
        Ok(found) => Ok(found),
        Err(AppError::InvalidFields { .. } | AppError::Validation(_)) => Ok(Vec::new()),
        Err(error) => Err(error),
    }
}

async fn by_words(
    search: &dyn aphel_sdk::search::SearchQuery,
    ctx: &Ctx<'_>,
    query: &str,
    limit: u32,
) -> Result<Vec<aphel_sdk::search::SearchMatch>, AppError> {
    let mut words: Vec<String> = query
        .split(|character: char| !character.is_alphanumeric())
        .filter(|word| word.chars().count() >= MIN_WORD_CHARS)
        .map(str::to_lowercase)
        .collect();
    words.dedup();
    if words.len() < 2 {
        return Ok(Vec::new());
    }
    let mut tally: Vec<(aphel_sdk::search::SearchMatch, usize)> = Vec::new();
    for word in words.iter().take(MAX_WORDS) {
        for hit in find_text(search, ctx, word, limit).await? {
            match tally
                .iter_mut()
                .find(|(seen, _)| seen.record_id == hit.record_id)
            {
                Some((seen, count)) => {
                    seen.score += hit.score;
                    *count += 1;
                }
                None => tally.push((hit, 1)),
            }
        }
    }
    tally.sort_by(|(left, left_count), (right, right_count)| {
        right_count
            .cmp(left_count)
            .then(right.score.total_cmp(&left.score))
    });
    Ok(tally
        .into_iter()
        .take(usize::try_from(limit).unwrap_or(usize::MAX))
        .map(|(hit, _)| hit)
        .collect())
}

async fn by_text(ctx: &Ctx<'_>, query: &str, limit: usize) -> Result<Vec<SearchItem>, AppError> {
    let Some(search) = aphel_sdk::search::query(ctx) else {
        return Ok(Vec::new());
    };
    let wanted = u32::try_from(limit * 2).unwrap_or(u32::MAX);
    let mut found = find_text(search.as_ref(), ctx, query, wanted).await?;
    if found.is_empty() {
        found = by_words(search.as_ref(), ctx, query, wanted).await?;
    }
    let mut items = Vec::new();
    for hit in found {
        if items.len() == limit {
            break;
        }
        let Some(text) = readable(ctx, hit.record_id).await? else {
            continue;
        };
        let excerpt = if text.summary.trim().is_empty() {
            text.body.clone()
        } else {
            format!("{}\n\n{}", text.summary.trim(), text.body)
        };
        items.push(SearchItem {
            article_id: hit.record_id.to_string(),
            title: text.title,
            excerpt: truncate(&excerpt, MAX_EXCERPT_CHARS),
            score: hit.score,
        });
    }
    Ok(items)
}

pub(crate) async fn search(ctx: &Ctx<'_>, input: SearchInput) -> Result<SearchOutput, AppError> {
    ctx.scope.record_filter(&Permission::from_static(READ))?;
    let (query, limit) = validate(&input)?;
    if ready(ctx).await? {
        match by_meaning(ctx, &query, limit).await {
            Ok(items) if !items.is_empty() => {
                return Ok(SearchOutput {
                    mode: MEANING.to_owned(),
                    items,
                });
            }
            Ok(_) => {}
            Err(error) => {
                tracing::warn!(%error, "knowledge search by meaning failed, using text search");
            }
        }
    }
    Ok(SearchOutput {
        mode: TEXT.to_owned(),
        items: by_text(ctx, &query, limit).await?,
    })
}

pub(crate) async fn for_tool(ctx: &Ctx<'_>, input: SearchInput) -> Result<SearchOutput, AppError> {
    let output = search(ctx, input).await?;
    let uses: Vec<KnowledgeUse> = output
        .items
        .iter()
        .map(|item| KnowledgeUse {
            kind: PROCEDURE,
            id: item.article_id.clone(),
            title: item.title.clone(),
        })
        .collect();
    aphel_sdk::ai_knowledge::note_use(ctx, "", &uses).await;
    Ok(output)
}

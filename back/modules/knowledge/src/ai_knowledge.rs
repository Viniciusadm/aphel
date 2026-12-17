use async_trait::async_trait;
use serde_json::Value;

use crate::article::{ARTICLE, READ, published};
use crate::search::{self, SearchInput};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::truncate;
use aphel_sdk::ai_knowledge::{KnowledgeItem, KnowledgeSource, PROCEDURE};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::RecordQuery;
use aphel_sdk::platform::domain::access::Permission;

const ORIGIN: &str = "article";
const MAX_TEXT_CHARS: usize = 600;
const MAX_QUERY_CHARS: usize = 480;
const PAGE: u64 = 100;

fn path(id: &str) -> Option<String> {
    Some(format!("/knowledge/{id}"))
}

pub(crate) struct Articles;

#[async_trait]
impl KnowledgeSource for Articles {
    async fn items(&self, ctx: &Ctx<'_>, limit: usize) -> Result<Vec<KnowledgeItem>, AppError> {
        if ctx
            .scope
            .record_filter(&Permission::from_static(READ))
            .is_err()
        {
            return Ok(Vec::new());
        }
        let mut items = Vec::new();
        let mut offset = 0;
        loop {
            let page = ctx
                .list_records(
                    ARTICLE,
                    RecordQuery {
                        window: ListWindow {
                            offset,
                            limit: PAGE,
                        },
                        ..RecordQuery::default()
                    },
                )
                .await?;
            let count = page.items.len() as u64;
            for record in &page.items {
                let (Some(id), Some(text)) =
                    (record.get("id").and_then(Value::as_str), published(record))
                else {
                    continue;
                };
                items.push(KnowledgeItem {
                    kind: PROCEDURE,
                    origin: ORIGIN,
                    id: id.to_owned(),
                    title: text.title,
                    text: truncate(
                        if text.summary.trim().is_empty() {
                            &text.body
                        } else {
                            &text.summary
                        },
                        MAX_TEXT_CHARS,
                    ),
                    scope: None,
                    updated_at: record
                        .get("updated_at")
                        .and_then(Value::as_str)
                        .and_then(|at| chrono::DateTime::parse_from_rfc3339(at).ok())
                        .map(|at| at.to_utc()),
                    path: path(id),
                });
            }
            offset += PAGE;
            if count < PAGE || items.len() >= limit {
                items.truncate(limit);
                return Ok(items);
            }
        }
    }

    async fn for_message(
        &self,
        ctx: &Ctx<'_>,
        message: &str,
        limit: usize,
    ) -> Result<Vec<KnowledgeItem>, AppError> {
        let query: String = message
            .split_whitespace()
            .collect::<Vec<_>>()
            .join(" ")
            .chars()
            .take(MAX_QUERY_CHARS)
            .collect();
        if query.chars().count() < 2 {
            return Ok(Vec::new());
        }
        Ok(search::search(
            ctx,
            SearchInput {
                query,
                limit: u32::try_from(limit).ok(),
            },
        )
        .await?
        .items
        .into_iter()
        .map(|item| KnowledgeItem {
            kind: PROCEDURE,
            origin: ORIGIN,
            path: path(&item.article_id),
            id: item.article_id,
            title: item.title,
            text: truncate(&item.excerpt, MAX_TEXT_CHARS),
            scope: None,
            updated_at: None,
        })
        .collect())
    }
}

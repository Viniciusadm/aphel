use crate::application::{MAX_LIMIT, SearchRequest, SearchUseCases};
use crate::infrastructure::MySqlSearchPorts;
use aphel_kernel::errors::AppError;
use aphel_sdk::search::{SearchMatch, SearchQuery};

pub(crate) struct Query;

#[async_trait::async_trait]
impl SearchQuery for Query {
    async fn find(
        &self,
        ctx: &aphel_kernel::Ctx<'_>,
        record_type: &str,
        query: &str,
        limit: u32,
    ) -> Result<Vec<SearchMatch>, AppError> {
        let result = SearchUseCases::new(MySqlSearchPorts::new(
            ctx.pool().clone(),
            ctx.registry().clone(),
        ))
        .search(
            ctx.scope,
            SearchRequest {
                q: query.to_owned(),
                types: Some(record_type.to_owned()),
                limit: Some(limit.clamp(1, MAX_LIMIT)),
            },
        )
        .await?;
        Ok(result
            .groups
            .into_iter()
            .flat_map(|group| group.items)
            .map(|hit| SearchMatch {
                record_id: hit.id,
                title: hit.title,
                score: hit.score,
            })
            .collect())
    }
}

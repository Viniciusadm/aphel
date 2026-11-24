use axum::Json;
use axum::extract::{Query, State};
use serde::Deserialize;
use utoipa::IntoParams;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::search::{self, SearchInput, SearchOutput};
use aphel_kernel::Ctx;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::AuthContext;
use aphel_sdk::platform::api::state::AppState;

pub(crate) const TAG: &str = "knowledge";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new().routes(routes!(search_articles))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct SearchParams {
    q: String,
    limit: Option<u32>,
}

#[utoipa::path(
    get,
    path = "/knowledge/search",
    tag = TAG,
    operation_id = "knowledge_search",
    security(("session_cookie" = [])),
    params(SearchParams),
    responses(
        (status = 200, description = "Published articles the person can read, closest in meaning to the question when AI embeddings are set up (`mode: meaning`), otherwise by words (`mode: text`)", body = Data<SearchOutput>),
        (status = 403, description = "Missing `knowledge.article.read` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Question too short or too long, or limit out of range (`knowledge_invalid_query`)", body = ErrorEnvelope),
    )
)]
async fn search_articles(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(params): Query<SearchParams>,
) -> Result<Json<Data<SearchOutput>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let output = search::search(
        &ctx,
        SearchInput {
            query: params.q,
            limit: params.limit,
        },
    )
    .await?;
    Ok(Json(Data::new(output)))
}

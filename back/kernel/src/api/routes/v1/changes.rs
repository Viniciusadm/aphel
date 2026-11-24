use axum::Json;
use axum::extract::rejection::QueryRejection;
use axum::extract::{Query, State};
use axum::http::HeaderMap;
use axum::response::Response;
use serde::Deserialize;
use utoipa::IntoParams;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;

use crate::api::dto::common::ErrorEnvelope;
use crate::api::error::ApiError;
use crate::api::extractors::AuthContext;
use crate::api::state::AppState;
use crate::application::shared::{
    CHANGES_MAX_PAGE as MAX_PAGE, ChangeFilter, ChangesPage, MAX_EVENT_PREFIXES,
};
use crate::domain::access::AccessScope;
use crate::errors::AppError;
use crate::infrastructure::events::{
    change_page as page, change_stream, current_change_seq as current_seq,
};

pub const TAG: &str = "changes";

pub fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_changes))
        .routes(routes!(stream_changes))
}

#[derive(Debug, Default, Deserialize, IntoParams)]
#[into_params(parameter_in = Query)]
pub struct ChangesParams {
    #[param(example = "deals.deal,custom.ticket")]
    pub record_types: Option<String>,
    #[param(example = "message.,conversation.")]
    pub events: Option<String>,
    #[serde(default)]
    pub since: Option<u64>,
    pub limit: Option<u32>,
}

fn list(value: Option<&str>) -> Vec<String> {
    value
        .unwrap_or_default()
        .split(',')
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
        .collect()
}

impl ChangesParams {
    fn filter(&self, scope: &AccessScope) -> Result<ChangeFilter, AppError> {
        let event_prefixes = list(self.events.as_deref());
        let valid = event_prefixes.len() <= MAX_EVENT_PREFIXES
            && event_prefixes.iter().all(|prefix| {
                prefix.len() <= 100
                    && prefix.chars().all(|character| {
                        character.is_ascii_lowercase()
                            || character.is_ascii_digit()
                            || matches!(character, '.' | '_')
                    })
            });
        if !valid {
            return Err(AppError::Validation(format!(
                "events must be at most {MAX_EVENT_PREFIXES} lowercase event type prefixes"
            )));
        }
        Ok(ChangeFilter {
            record_types: list(self.record_types.as_deref()),
            event_prefixes,
            audience: Some(scope.user_id().as_str().to_owned()),
        })
    }
}

async fn start(state: &AppState, since: Option<u64>) -> Result<u64, AppError> {
    match since {
        Some(since) => Ok(since),
        None => current_seq(&state.db()?).await,
    }
}

#[utoipa::path(
    get,
    path = "/changes",
    tag = TAG,
    operation_id = "changes_list",
    security(("session_cookie" = [])),
    params(ChangesParams),
    responses(
        (status = 200, description = "Changes after `since` (records written, deleted or restored and other domain events; `events` keeps only event types starting with one of up to 10 comma-separated prefixes, combined with `record_types` by OR; changes addressed to one user reach only that user), oldest first, up to `limit` (default and maximum 500). Only changes of records the caller can read are returned; values are never included, so clients fetch the record again. Without `since`, the page is empty and `next` is the current position. `reset` means the feed was pruned past `since` (24 hours of retention) and the client should reload", body = ChangesPage),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid parameters (`validation_error`)", body = ErrorEnvelope),
    )
)]
async fn list_changes(
    State(state): State<AppState>,
    tenant: AuthContext,
    query: Result<Query<ChangesParams>, QueryRejection>,
) -> Result<Json<ChangesPage>, ApiError> {
    let Query(params) = query.map_err(|rejection| AppError::Validation(rejection.body_text()))?;
    let since = start(&state, params.since).await?;
    let pool = state.db()?;
    let registry = state.registry().await?;
    Ok(Json(
        page(
            &pool,
            &registry,
            &tenant.scope,
            &params.filter(&tenant.scope)?,
            since,
            params.limit.unwrap_or(MAX_PAGE),
        )
        .await?,
    ))
}

#[utoipa::path(
    get,
    path = "/changes/stream",
    tag = TAG,
    operation_id = "changes_stream",
    security(("session_cookie" = [])),
    description = "The change feed as Server-Sent Events: each entry is an event `change` with the JSON of one item of `GET /changes` and `id` = `seq`; `reset` asks the client to reload. Starts at `since`, the `Last-Event-ID` header or the current position. The server closes the stream after 5 minutes; `EventSource` reconnects with `Last-Event-ID`.",
    params(ChangesParams),
    responses(
        (status = 200, description = "text/event-stream of changes"),
        (status = 401, description = "Missing or invalid credentials (`unauthorized`, `invalid_api_token`)", body = ErrorEnvelope),
    )
)]
async fn stream_changes(
    State(state): State<AppState>,
    tenant: AuthContext,
    headers: HeaderMap,
    query: Result<Query<ChangesParams>, QueryRejection>,
) -> Result<Response, ApiError> {
    let Query(params) = query.map_err(|rejection| AppError::Validation(rejection.body_text()))?;
    let resumed = headers
        .get("last-event-id")
        .and_then(|value| value.to_str().ok())
        .and_then(|value| value.parse::<u64>().ok());
    let since = start(&state, resumed.or(params.since)).await?;
    Ok(change_stream(
        state.db()?,
        state.registry().await?,
        tenant.scope.clone(),
        params.filter(&tenant.scope)?,
        since,
    ))
}

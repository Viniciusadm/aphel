use std::sync::Arc;
use std::time::{Duration, Instant};

use axum::response::sse::{Event, KeepAlive, Sse};
use axum::response::{IntoResponse, Response};
use futures::StreamExt;
use sqlx::MySqlPool;

use crate::application::fields::RecordTypeRegistry;
use crate::application::shared::ChangeFilter;
use crate::domain::access::AccessScope;

pub const STREAM_POLL: Duration = Duration::from_secs(1);
pub const STREAM_LIFETIME: Duration = Duration::from_secs(300);
const STREAM_BATCH: u32 = 200;

pub fn change_stream(
    pool: MySqlPool,
    registry: Arc<RecordTypeRegistry>,
    scope: AccessScope,
    filter: ChangeFilter,
    since: u64,
) -> Response {
    let started = Instant::now();
    let shared = Arc::new((pool, registry, scope, filter));
    let stream = futures::stream::unfold((since, true), move |(cursor, first)| {
        let shared = shared.clone();
        async move {
            if started.elapsed() > STREAM_LIFETIME {
                return None;
            }
            if !first {
                tokio::time::sleep(STREAM_POLL).await;
            }
            let (pool, registry, scope, filter) = &*shared;
            let (next, events) =
                match super::change_page(pool, registry, scope, filter, cursor, STREAM_BATCH).await
                {
                    Ok(page) => {
                        let mut events = Vec::with_capacity(page.data.len() + 1);
                        if page.reset {
                            events.push(Event::default().event("reset").data("{}"));
                        }
                        for change in &page.data {
                            events.push(
                                Event::default()
                                    .event("change")
                                    .id(change.seq.to_string())
                                    .data(serde_json::to_string(change).unwrap_or_default()),
                            );
                        }
                        (page.next, events)
                    }
                    Err(error) => (
                        cursor,
                        vec![Event::default().event("error").data(error.client_message())],
                    ),
                };
            Some((
                futures::stream::iter(events.into_iter().map(Ok::<_, std::convert::Infallible>)),
                (next, false),
            ))
        }
    })
    .flatten();
    Sse::new(stream)
        .keep_alive(KeepAlive::default())
        .into_response()
}

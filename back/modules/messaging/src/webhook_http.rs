use std::collections::BTreeMap;
use std::sync::LazyLock;
use std::time::Duration;

use axum::Json;
use axum::body::Bytes;
use axum::extract::{Path, Query, State};
use axum::http::{HeaderMap, HeaderValue, header};
use axum::response::{IntoResponse, Response};
use serde::Serialize;
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::store::{self, StoredChannel};
use crate::{TAG, channels, intake};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{
    ChannelContext, ChannelCredentials, ChannelError, MessagingChannel, WEBHOOK_UNSUPPORTED,
    WebhookRequest, channel_provider,
};
use aphel_sdk::platform::api::dto::common::ErrorEnvelope;
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::rate_limit::SharedRateLimiter;
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::domain::access::AccessScope;

const WEBHOOK_UNKNOWN: &str = "messaging_webhook_unknown";
const WEBHOOK_REJECTED: &str = "messaging_webhook_rejected";
const WEBHOOK_FAILED: &str = "messaging_webhook_failed";

static LIMITER: LazyLock<SharedRateLimiter> =
    LazyLock::new(|| SharedRateLimiter::new("messaging.webhook", 600, Duration::from_secs(60)));

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new().routes(routes!(verify, receive))
}

#[derive(Serialize, ToSchema)]
struct WebhookResult {
    queued: usize,
    statuses: usize,
}

fn unknown() -> AppError {
    AppError::not_found_code(WEBHOOK_UNKNOWN, "unknown webhook")
}

fn rejected(error: ChannelError) -> AppError {
    if error.code == WEBHOOK_UNSUPPORTED {
        return unknown();
    }
    if error.permanent {
        AppError::unauthorized_code(WEBHOOK_REJECTED, error.message)
    } else {
        AppError::unavailable_code(WEBHOOK_FAILED, error.message)
    }
}

struct Target {
    channel: StoredChannel,
    provider: std::sync::Arc<dyn MessagingChannel>,
    credentials: ChannelCredentials,
}

impl Target {
    fn context(&self) -> ChannelContext<'_> {
        ChannelContext {
            channel_id: self.channel.id,
            config: &self.channel.config,
            credentials: &self.credentials,
        }
    }
}

async fn target(ctx: &Ctx<'_>, id: &str) -> Result<Target, AppError> {
    let id = Uuid::parse_str(id.trim()).map_err(|_| unknown())?;
    LIMITER
        .check(&id.to_string(), "too many webhook calls, wait a minute")
        .await?;
    let channel = store::find_channel(ctx.pool(), id)
        .await?
        .filter(|channel| channel.is_active)
        .ok_or_else(unknown)?;
    let provider = channel_provider(channel.kind.as_str()).map_err(|_| unknown())?;
    if provider.source().is_some() {
        return Err(unknown());
    }
    let credentials = channels::load_credentials(ctx, &channel).await?;
    Ok(Target {
        channel,
        provider,
        credentials,
    })
}

#[utoipa::path(
    get,
    path = "/public/messaging/channels/{channel_id}/webhook",
    tag = TAG,
    operation_id = "messaging_webhook_verify",
    summary = "Confirm a channel webhook",
    description = "Called by the channel's provider when the webhook address is registered there. The channel checks the query (for WhatsApp, `hub.mode`, `hub.verify_token` and `hub.challenge`) and the answer is the challenge as plain text. Only active channels contributed by native modules answer.",
    params(("channel_id" = String, Path, description = "Channel id")),
    responses(
        (status = 200, description = "Challenge echoed back", body = String, content_type = "text/plain"),
        (status = 401, description = "The provider's verification was refused (`messaging_webhook_rejected`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown, inactive or plugin channel (`messaging_webhook_unknown`)", body = ErrorEnvelope),
    )
)]
async fn verify(
    State(state): State<AppState>,
    Path(channel_id): Path<String>,
    Query(query): Query<BTreeMap<String, String>>,
) -> Result<Response, ApiError> {
    let scope = AccessScope::system();
    let ctx = Ctx::from_state(&state, &scope).await?;
    let target = target(&ctx, &channel_id).await?;
    let challenge = target
        .provider
        .verify_webhook(&target.context(), &query)
        .map_err(rejected)?;
    let mut response = challenge.into_response();
    let headers = response.headers_mut();
    headers.insert(
        header::CONTENT_TYPE,
        HeaderValue::from_static("text/plain; charset=utf-8"),
    );
    headers.insert(header::CACHE_CONTROL, HeaderValue::from_static("no-store"));
    Ok(response)
}

#[utoipa::path(
    post,
    path = "/public/messaging/channels/{channel_id}/webhook",
    tag = TAG,
    operation_id = "messaging_webhook_receive",
    summary = "Receive a channel webhook",
    description = "Called by the channel's provider with received messages and delivery statuses. The channel checks the signature (for WhatsApp, `X-Hub-Signature-256` with the app secret) and reads the body; new messages are queued for the inbox and statuses update the sent messages. Only active channels contributed by native modules answer.",
    params(("channel_id" = String, Path, description = "Channel id")),
    request_body(content = String, description = "The provider's payload, as sent", content_type = "application/json"),
    responses(
        (status = 200, description = "Messages queued and statuses applied", body = WebhookResult),
        (status = 401, description = "Invalid signature (`messaging_webhook_rejected`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown, inactive or plugin channel (`messaging_webhook_unknown`)", body = ErrorEnvelope),
        (status = 429, description = "Too many calls for the channel", body = ErrorEnvelope),
    )
)]
async fn receive(
    State(state): State<AppState>,
    Path(channel_id): Path<String>,
    headers: HeaderMap,
    body: Bytes,
) -> Result<Json<WebhookResult>, ApiError> {
    let scope = AccessScope::system();
    let ctx = Ctx::from_state(&state, &scope).await?;
    let target = target(&ctx, &channel_id).await?;
    let headers: BTreeMap<String, String> = headers
        .iter()
        .filter_map(|(name, value)| {
            Some((
                name.as_str().to_ascii_lowercase(),
                value.to_str().ok()?.to_owned(),
            ))
        })
        .collect();
    let batch = target
        .provider
        .read_webhook(
            &target.context(),
            &WebhookRequest {
                headers: &headers,
                body: &body,
            },
        )
        .map_err(rejected)?;
    let accepted = intake::accept(&ctx, &target.channel, batch.messages, &batch.statuses).await?;
    Ok(Json(WebhookResult {
        queued: accepted.queued,
        statuses: accepted.statuses,
    }))
}

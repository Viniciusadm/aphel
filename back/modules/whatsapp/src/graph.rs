use std::sync::OnceLock;
use std::time::Duration;

use aphel_sdk::messaging::{ChannelError, WHATSAPP_WINDOW_CLOSED};
use serde_json::Value;

pub(crate) const BASE_URL: &str = "https://graph.facebook.com/v21.0";
pub(crate) const MAX_MEDIA_BYTES: usize = 16 * 1024 * 1024;
const WINDOW_CLOSED_CODES: [i64; 1] = [131047];
const RETRYABLE_CODES: [i64; 8] = [4, 80007, 130429, 131000, 131016, 131048, 131056, 133004];

pub(crate) fn client() -> Result<&'static reqwest::Client, ChannelError> {
    static CLIENT: OnceLock<Option<reqwest::Client>> = OnceLock::new();
    CLIENT
        .get_or_init(|| {
            reqwest::Client::builder()
                .timeout(Duration::from_secs(30))
                .connect_timeout(Duration::from_secs(10))
                .redirect(reqwest::redirect::Policy::custom(|attempt| {
                    if attempt.previous().len() < 3 && meta_host(attempt.url().as_str()) {
                        attempt.follow()
                    } else {
                        attempt.stop()
                    }
                }))
                .build()
                .ok()
        })
        .as_ref()
        .ok_or_else(|| {
            ChannelError::transient("whatsapp_unreachable", "the HTTP client is unavailable")
        })
}

const META_HOSTS: [&str; 4] = ["facebook.com", "fbsbx.com", "fbcdn.net", "whatsapp.net"];

pub(crate) fn meta_host(url: &str) -> bool {
    reqwest::Url::parse(url).is_ok_and(|url| {
        url.scheme() == "https"
            && url.host_str().is_some_and(|host| {
                META_HOSTS
                    .iter()
                    .any(|allowed| host == *allowed || host.ends_with(&format!(".{allowed}")))
            })
    })
}

pub(crate) fn is_digits(value: &str, max: usize) -> bool {
    !value.is_empty() && value.len() <= max && value.chars().all(|c| c.is_ascii_digit())
}

fn provider_error(status: u16, body: &Value) -> ChannelError {
    let error = body.get("error");
    let code = error
        .and_then(|error| error.get("code"))
        .and_then(Value::as_i64)
        .unwrap_or_default();
    let message: String = error
        .and_then(|error| error.get("message"))
        .and_then(Value::as_str)
        .map(|message| message.split_whitespace().collect::<Vec<_>>().join(" "))
        .unwrap_or_else(|| format!("the provider answered {status}"))
        .chars()
        .take(300)
        .collect();
    if WINDOW_CLOSED_CODES.contains(&code) {
        return ChannelError::permanent(
            WHATSAPP_WINDOW_CLOSED,
            "more than 24 hours since the last customer message; WhatsApp only accepts template messages now",
        );
    }
    if code == 190 || status == 401 {
        return ChannelError::permanent(
            "whatsapp_auth_failed",
            "the access token was rejected by Meta",
        );
    }
    if RETRYABLE_CODES.contains(&code) || status >= 500 || status == 429 {
        return ChannelError::transient("whatsapp_provider_error", message);
    }
    ChannelError::permanent("whatsapp_provider_error", message)
}

pub(crate) async fn send(request: reqwest::RequestBuilder) -> Result<Vec<u8>, ChannelError> {
    let response = request
        .send()
        .await
        .map_err(|error| ChannelError::transient("whatsapp_unreachable", error.to_string()))?;
    let status = response.status().as_u16();
    if let Some(length) = response.content_length()
        && length as usize > MAX_MEDIA_BYTES
    {
        return Err(ChannelError::permanent(
            "messaging_media_too_large",
            "a mídia passa de 16 MB",
        ));
    }
    let bytes = response
        .bytes()
        .await
        .map_err(|error| ChannelError::transient("whatsapp_unreachable", error.to_string()))?;
    if !(200..300).contains(&status) {
        return Err(provider_error(
            status,
            &serde_json::from_slice(&bytes).unwrap_or(Value::Null),
        ));
    }
    if bytes.len() > MAX_MEDIA_BYTES {
        return Err(ChannelError::permanent(
            "messaging_media_too_large",
            "a mídia passa de 16 MB",
        ));
    }
    Ok(bytes.to_vec())
}

pub(crate) async fn send_json(request: reqwest::RequestBuilder) -> Result<Value, ChannelError> {
    serde_json::from_slice(&send(request).await?).map_err(|_| {
        ChannelError::transient(
            "whatsapp_provider_error",
            "the provider answered with an invalid body",
        )
    })
}

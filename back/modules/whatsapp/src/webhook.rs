use std::collections::BTreeMap;

use aphel_sdk::messaging::{
    ChannelContext, ChannelError, InboundAttachment, InboundMessage, StatusUpdate, WebhookBatch,
    WebhookRequest,
};
use hmac::{Hmac, KeyInit, Mac};
use serde_json::Value;
use sha2::Sha256;

use crate::channel::phone_number_id;

const SIGNATURE_HEADER: &str = "x-hub-signature-256";
const MAX_BODY: usize = 4096;

fn same(left: &[u8], right: &[u8]) -> bool {
    left.len() == right.len()
        && left
            .iter()
            .zip(right)
            .fold(0u8, |difference, (a, b)| difference | (a ^ b))
            == 0
}

fn decode_hex(value: &str) -> Option<Vec<u8>> {
    if !value.len().is_multiple_of(2) {
        return None;
    }
    (0..value.len())
        .step_by(2)
        .map(|index| u8::from_str_radix(value.get(index..index + 2)?, 16).ok())
        .collect()
}

pub(crate) fn valid_signature(secret: &str, body: &[u8], header: &str) -> bool {
    let Some(expected) = header
        .trim()
        .strip_prefix("sha256=")
        .and_then(|hex| decode_hex(&hex.to_ascii_lowercase()))
    else {
        return false;
    };
    let Ok(mut mac) = <Hmac<Sha256> as KeyInit>::new_from_slice(secret.as_bytes()) else {
        return false;
    };
    mac.update(body);
    same(&mac.finalize().into_bytes(), &expected)
}

fn refused(code: &'static str, message: &str) -> ChannelError {
    ChannelError::permanent(code, message)
}

pub(crate) fn verify(
    context: &ChannelContext<'_>,
    query: &BTreeMap<String, String>,
) -> Result<String, ChannelError> {
    let verify_token = context.credentials.require("verify_token")?;
    let challenge = query
        .get("hub.challenge")
        .map(String::as_str)
        .unwrap_or_default();
    let valid = query.get("hub.mode").map(String::as_str) == Some("subscribe")
        && same(
            verify_token.as_bytes(),
            query
                .get("hub.verify_token")
                .map(String::as_str)
                .unwrap_or_default()
                .as_bytes(),
        )
        && !challenge.is_empty()
        && challenge.len() <= 128
        && challenge
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '.'));
    if !valid {
        return Err(refused(
            "whatsapp_invalid_verify_token",
            "invalid verify token",
        ));
    }
    Ok(challenge.to_owned())
}

fn str_at<'a>(value: &'a Value, path: &str) -> Option<&'a str> {
    value.pointer(path).and_then(Value::as_str)
}

fn clean(text: &str, max: usize) -> String {
    text.chars()
        .filter(|c| !c.is_control() || *c == '\n' || *c == '\t')
        .take(max)
        .collect::<String>()
        .trim()
        .to_owned()
}

fn message_body(message: &Value, kind: &str) -> String {
    let candidates: &[&str] = match kind {
        "text" => &["/text/body"],
        "button" => &["/button/text"],
        "interactive" => &[
            "/interactive/button_reply/title",
            "/interactive/list_reply/title",
        ],
        "image" => &["/image/caption"],
        "video" => &["/video/caption"],
        "document" => &["/document/caption", "/document/filename"],
        "reaction" => &["/reaction/emoji"],
        "location" => &["/location/name", "/location/address"],
        _ => &[],
    };
    if let Some(body) = candidates.iter().find_map(|path| str_at(message, path)) {
        return clean(body, MAX_BODY);
    }
    match (
        message.pointer("/location/latitude"),
        message.pointer("/location/longitude"),
    ) {
        (Some(latitude), Some(longitude)) if kind == "location" => {
            format!("{latitude}, {longitude}")
        }
        _ => String::new(),
    }
}

fn unix(value: Option<&str>) -> Option<i64> {
    value.and_then(|value| value.trim().parse::<i64>().ok())
}

fn parse_message(message: &Value, profiles: &[(&str, &str)]) -> Option<InboundMessage> {
    let id = str_at(message, "/id")?;
    let from = str_at(message, "/from")?;
    let digits: String = from.chars().filter(char::is_ascii_digit).collect();
    if digits.is_empty() {
        return None;
    }
    let kind = str_at(message, "/type")
        .filter(|kind| kind.len() <= 32 && kind.chars().all(|c| c.is_ascii_lowercase() || c == '_'))
        .unwrap_or("unsupported");
    let option_id = str_at(message, "/interactive/button_reply/id")
        .or_else(|| str_at(message, "/interactive/list_reply/id"))
        .or_else(|| str_at(message, "/button/payload"))
        .map(|id| clean(id, 255));
    let attachments = match kind {
        "image" | "audio" | "video" | "document" | "sticker" => message
            .get(kind)
            .and_then(|media| {
                Some(InboundAttachment {
                    kind: kind.to_owned(),
                    mime_type: str_at(media, "/mime_type").map(str::to_owned),
                    filename: str_at(media, "/filename").map(|name| clean(name, 255)),
                    file_id: None,
                    media_ref: Some(str_at(media, "/id")?.to_owned()),
                })
            })
            .into_iter()
            .collect(),
        _ => Vec::new(),
    };
    Some(InboundMessage {
        html: None,
        external_id: clean(id, 255),
        from: format!("+{digits}"),
        from_name: profiles
            .iter()
            .find(|(wa_id, _)| *wa_id == from)
            .map(|(_, name)| clean(name, 255))
            .filter(|name| !name.is_empty()),
        subject: None,
        body: message_body(message, kind),
        message_type: kind.to_owned(),
        in_reply_to: str_at(message, "/context/id").map(|id| clean(id, 255)),
        references: Vec::new(),
        sent_at: unix(str_at(message, "/timestamp")),
        attachments,
        option_id,
    })
}

fn parse_status(status: &Value) -> Option<StatusUpdate> {
    let id = str_at(status, "/id")?;
    let state = str_at(status, "/status")
        .filter(|state| matches!(*state, "sent" | "delivered" | "read" | "failed"))?;
    let error = status.pointer("/errors/0").map(|error| {
        let code = error
            .get("code")
            .and_then(Value::as_i64)
            .unwrap_or_default();
        let title = str_at(error, "/title")
            .or_else(|| str_at(error, "/message"))
            .unwrap_or_default();
        clean(&format!("{code} {title}"), 300)
    });
    Some(StatusUpdate {
        external_id: clean(id, 255),
        status: state.to_owned(),
        at: unix(str_at(status, "/timestamp")),
        error,
    })
}

pub(crate) fn parse(payload: &Value, phone_number_id: &str) -> WebhookBatch {
    let mut batch = WebhookBatch::default();
    let values = payload
        .get("entry")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|entry| entry.get("changes").and_then(Value::as_array))
        .flatten()
        .filter(|change| str_at(change, "/field") == Some("messages"))
        .filter_map(|change| change.get("value"))
        .filter(|value| str_at(value, "/metadata/phone_number_id") == Some(phone_number_id));
    for value in values {
        let profiles: Vec<(&str, &str)> = value
            .get("contacts")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|contact| {
                Some((
                    str_at(contact, "/wa_id")?,
                    str_at(contact, "/profile/name")?,
                ))
            })
            .collect();
        let list = |key: &str| {
            value
                .get(key)
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default()
        };
        batch.messages.extend(
            list("messages")
                .iter()
                .filter_map(|message| parse_message(message, &profiles)),
        );
        batch
            .statuses
            .extend(list("statuses").iter().filter_map(parse_status));
    }
    batch
}

pub(crate) fn read(
    context: &ChannelContext<'_>,
    request: &WebhookRequest<'_>,
) -> Result<WebhookBatch, ChannelError> {
    let app_secret = context.credentials.require("app_secret")?;
    if !valid_signature(
        app_secret,
        request.body,
        request
            .headers
            .get(SIGNATURE_HEADER)
            .map(String::as_str)
            .unwrap_or_default(),
    ) {
        return Err(refused("whatsapp_invalid_signature", "invalid signature"));
    }
    let phone_number_id = phone_number_id(context.config)?;
    let payload: Value = serde_json::from_slice(request.body)
        .map_err(|_| refused("whatsapp_invalid_payload", "the body is not JSON"))?;
    Ok(parse(&payload, &phone_number_id))
}

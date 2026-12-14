use std::sync::OnceLock;
use std::time::Duration;

use serde_json::{Value, json};

use aphel_kernel::errors::AppError;

const API: &str = "https://api.telegram.org";
const UNREACHABLE: &str = "assistant_telegram_unreachable";
const REFUSED: &str = "assistant_telegram_refused";
pub(crate) const MAX_AUDIO_BYTES: u64 = 20 * 1024 * 1024;

fn client() -> Result<&'static reqwest::Client, AppError> {
    static CLIENT: OnceLock<Option<reqwest::Client>> = OnceLock::new();
    CLIENT
        .get_or_init(|| {
            reqwest::Client::builder()
                .timeout(Duration::from_secs(30))
                .connect_timeout(Duration::from_secs(10))
                .redirect(reqwest::redirect::Policy::none())
                .build()
                .ok()
        })
        .as_ref()
        .ok_or_else(|| AppError::unavailable_code(UNREACHABLE, "the HTTP client is unavailable"))
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Bot {
    pub(crate) id: String,
    pub(crate) username: String,
    pub(crate) name: String,
}

pub(crate) struct Telegram<'a> {
    token: &'a str,
}

impl<'a> Telegram<'a> {
    pub(crate) fn new(token: &'a str) -> Self {
        Self { token }
    }

    async fn call(&self, method: &str, body: Value) -> Result<Value, AppError> {
        let response = client()?
            .post(format!("{API}/bot{}/{method}", self.token))
            .json(&body)
            .send()
            .await
            .map_err(|_| AppError::unavailable_code(UNREACHABLE, "Telegram did not answer"))?;
        let status = response.status();
        let payload: Value = response.json().await.map_err(|_| {
            AppError::unavailable_code(UNREACHABLE, "Telegram sent an unreadable answer")
        })?;
        if payload.get("ok").and_then(Value::as_bool) == Some(true) {
            return Ok(payload.get("result").cloned().unwrap_or(Value::Null));
        }
        let description = payload
            .get("description")
            .and_then(Value::as_str)
            .unwrap_or("request refused")
            .to_owned();
        if status.is_server_error() || status.as_u16() == 429 {
            Err(AppError::unavailable_code(UNREACHABLE, description))
        } else {
            Err(AppError::validation_code(REFUSED, description))
        }
    }

    pub(crate) async fn me(&self) -> Result<Bot, AppError> {
        let result = self.call("getMe", json!({})).await?;
        let text = |key: &str| {
            result
                .get(key)
                .map(|value| match value {
                    Value::String(text) => text.clone(),
                    other => other.to_string(),
                })
                .unwrap_or_default()
        };
        Ok(Bot {
            id: text("id"),
            username: text("username"),
            name: text("first_name"),
        })
    }

    pub(crate) async fn set_webhook(&self, url: &str, secret: &str) -> Result<(), AppError> {
        self.call(
            "setWebhook",
            json!({
                "url": url,
                "secret_token": secret,
                "allowed_updates": ["message", "callback_query"],
                "drop_pending_updates": true,
            }),
        )
        .await
        .map(|_| ())
    }

    pub(crate) async fn delete_webhook(&self) -> Result<(), AppError> {
        self.call("deleteWebhook", json!({})).await.map(|_| ())
    }

    pub(crate) async fn send(
        &self,
        chat_id: &str,
        text: &str,
        buttons: &[(String, String)],
    ) -> Result<(), AppError> {
        let mut body = json!({ "chat_id": chat_id, "text": text });
        if !buttons.is_empty() {
            body["reply_markup"] = json!({
                "inline_keyboard": [buttons
                    .iter()
                    .map(|(title, data)| json!({ "text": title, "callback_data": data }))
                    .collect::<Vec<_>>()],
            });
        }
        self.call("sendMessage", body).await.map(|_| ())
    }

    pub(crate) async fn download(&self, file_id: &str) -> Result<Vec<u8>, AppError> {
        let file = self.call("getFile", json!({ "file_id": file_id })).await?;
        let path = file
            .get("file_path")
            .and_then(Value::as_str)
            .filter(|path| !path.is_empty())
            .ok_or_else(|| AppError::validation_code(REFUSED, "Telegram did not give the file"))?;
        let response = client()?
            .get(format!("{API}/file/bot{}/{path}", self.token))
            .send()
            .await
            .map_err(|_| AppError::unavailable_code(UNREACHABLE, "Telegram did not answer"))?;
        if !response.status().is_success() {
            return Err(AppError::unavailable_code(
                UNREACHABLE,
                "Telegram did not send the file",
            ));
        }
        if response
            .content_length()
            .is_some_and(|size| size > MAX_AUDIO_BYTES)
        {
            return Err(AppError::validation_code(REFUSED, "the file is too large"));
        }
        let bytes = response.bytes().await.map_err(|_| {
            AppError::unavailable_code(UNREACHABLE, "Telegram did not send the file")
        })?;
        Ok(bytes.to_vec())
    }

    pub(crate) async fn typing(&self, chat_id: &str) {
        let _ = self
            .call(
                "sendChatAction",
                json!({ "chat_id": chat_id, "action": "typing" }),
            )
            .await;
    }

    pub(crate) async fn answer_callback(&self, callback_id: &str) {
        let _ = self
            .call(
                "answerCallbackQuery",
                json!({ "callback_query_id": callback_id }),
            )
            .await;
    }

    pub(crate) async fn drop_buttons(&self, chat_id: &str, message_id: i64) {
        let _ = self
            .call(
                "editMessageReplyMarkup",
                json!({
                    "chat_id": chat_id,
                    "message_id": message_id,
                    "reply_markup": { "inline_keyboard": [] },
                }),
            )
            .await;
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Callback {
    pub(crate) id: String,
    pub(crate) data: String,
    pub(crate) message_id: Option<i64>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Audio {
    pub(crate) file_id: String,
    pub(crate) mime_type: String,
    pub(crate) file_name: String,
    pub(crate) seconds: u64,
    pub(crate) size: u64,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Update {
    pub(crate) chat_id: String,
    pub(crate) chat_name: Option<String>,
    pub(crate) text: String,
    pub(crate) audio: Option<Audio>,
    pub(crate) callback: Option<Callback>,
}

fn extension(mime_type: &str) -> &'static str {
    match mime_type {
        "audio/mpeg" => "mp3",
        "audio/mp4" | "audio/aac" | "audio/x-m4a" => "m4a",
        "audio/wav" | "audio/x-wav" => "wav",
        "audio/webm" => "webm",
        "audio/flac" => "flac",
        _ => "ogg",
    }
}

fn read_audio(message: &Value) -> Option<Audio> {
    let (item, voice) = match message.get("voice") {
        Some(item) => (item, true),
        None => (message.get("audio")?, false),
    };
    let file_id = item.get("file_id").and_then(Value::as_str)?.to_owned();
    let mime_type = item
        .get("mime_type")
        .and_then(Value::as_str)
        .filter(|mime| !voice && mime.starts_with("audio/"))
        .unwrap_or("audio/ogg")
        .to_owned();
    let file_name = item
        .get("file_name")
        .and_then(Value::as_str)
        .filter(|name| !name.trim().is_empty())
        .map(str::to_owned)
        .unwrap_or_else(|| format!("voice.{}", extension(&mime_type)));
    let number = |key: &str| item.get(key).and_then(Value::as_u64).unwrap_or(0);
    Some(Audio {
        file_id,
        mime_type,
        file_name,
        seconds: number("duration"),
        size: number("file_size"),
    })
}

fn id_text(value: Option<&Value>) -> Option<String> {
    match value? {
        Value::Number(number) => Some(number.to_string()),
        Value::String(text) => Some(text.clone()),
        _ => None,
    }
}

fn person_name(from: Option<&Value>) -> Option<String> {
    let from = from?;
    let part = |key: &str| from.get(key).and_then(Value::as_str).unwrap_or("").trim();
    let name = format!("{} {}", part("first_name"), part("last_name"))
        .trim()
        .to_owned();
    if !name.is_empty() {
        return Some(name);
    }
    let username = part("username");
    (!username.is_empty()).then(|| format!("@{username}"))
}

fn private_chat(message: &Value) -> Option<String> {
    let chat = message.get("chat")?;
    (chat.get("type").and_then(Value::as_str) == Some("private"))
        .then(|| id_text(chat.get("id")))
        .flatten()
}

pub(crate) fn read_update(update: &Value) -> Option<Update> {
    if let Some(callback) = update.get("callback_query") {
        let message = callback.get("message")?;
        return Some(Update {
            chat_id: private_chat(message)?,
            chat_name: person_name(callback.get("from")),
            text: String::new(),
            audio: None,
            callback: Some(Callback {
                id: id_text(callback.get("id"))?,
                data: callback
                    .get("data")
                    .and_then(Value::as_str)
                    .unwrap_or_default()
                    .to_owned(),
                message_id: message.get("message_id").and_then(Value::as_i64),
            }),
        });
    }
    let message = update.get("message")?;
    let text = message
        .get("text")
        .or_else(|| message.get("caption"))
        .and_then(Value::as_str)
        .unwrap_or_default()
        .trim()
        .to_owned();
    Some(Update {
        chat_id: private_chat(message)?,
        chat_name: person_name(message.get("from")),
        text,
        audio: read_audio(message),
        callback: None,
    })
}

pub(crate) fn start_link(username: &str, code: &str) -> String {
    format!(
        "https://t.me/{}?start={code}",
        username.trim().trim_start_matches('@')
    )
}

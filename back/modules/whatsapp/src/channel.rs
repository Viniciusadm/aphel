use std::collections::BTreeMap;

use async_trait::async_trait;
use reqwest::multipart::{Form, Part};
use serde_json::{Map, Value, json};

use aphel_kernel::errors::FieldViolation;
use aphel_sdk::Ctx;
use aphel_sdk::messaging::{
    ChannelContext, ChannelDefinition, ChannelError, FetchedMedia, MessagingChannel,
    OutgoingContent, OutgoingMessage, SentMessage, ValidatedConfig, WebhookBatch, WebhookRequest,
    channel_webhook_url,
};
use aphel_sdk::party::ContactPointKind;

use crate::graph::{self, BASE_URL, is_digits};
use crate::webhook;

pub(crate) const KEY: &str = "whatsapp";
const ACCESS_TOKEN: &str = "access_token";
const APP_SECRET: &str = "app_secret";
const VERIFY_TOKEN: &str = "verify_token";
const DEFAULT_MAX_BODY: usize = 4096;

pub(crate) struct WhatsappChannel;

pub(crate) fn config_text(config: &Value, key: &str) -> Option<String> {
    config
        .get(key)
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
}

pub(crate) fn phone_number_id(config: &Value) -> Result<String, ChannelError> {
    config_text(config, "phone_number_id")
        .filter(|id| is_digits(id, 32))
        .ok_or_else(|| {
            ChannelError::permanent(
                "messaging_channel_invalid",
                "informe o ID numérico do número na Meta",
            )
        })
}

struct Call {
    phone_number_id: String,
    access_token: String,
}

impl Call {
    fn of(context: &ChannelContext<'_>) -> Result<Self, ChannelError> {
        Ok(Self {
            phone_number_id: phone_number_id(context.config)?,
            access_token: context.credentials.require(ACCESS_TOKEN)?.to_owned(),
        })
    }

    fn get(&self, url: &str) -> Result<reqwest::RequestBuilder, ChannelError> {
        Ok(graph::client()?.get(url).bearer_auth(&self.access_token))
    }

    fn post(&self, path: &str) -> Result<reqwest::RequestBuilder, ChannelError> {
        Ok(graph::client()?
            .post(format!("{BASE_URL}/{}/{path}", self.phone_number_id))
            .bearer_auth(&self.access_token))
    }
}

async fn upload_media(call: &Call, message: &OutgoingMessage) -> Result<String, ChannelError> {
    let media = message.media.as_ref().ok_or_else(|| {
        ChannelError::permanent("messaging_media_invalid", "o arquivo da mensagem não veio")
    })?;
    if media.bytes.len() > graph::MAX_MEDIA_BYTES {
        return Err(ChannelError::permanent(
            "messaging_media_too_large",
            "o arquivo passa de 16 MB",
        ));
    }
    let filename: String = media
        .filename
        .chars()
        .filter(|c| !matches!(c, '"' | '\r' | '\n'))
        .collect();
    let part = Part::bytes(media.bytes.clone())
        .file_name(if filename.is_empty() {
            "arquivo".to_owned()
        } else {
            filename
        })
        .mime_str(&media.mime_type)
        .map_err(|_| {
            ChannelError::permanent("messaging_media_invalid", "tipo de arquivo inválido")
        })?;
    let form = Form::new()
        .text("messaging_product", "whatsapp")
        .text("type", media.mime_type.clone())
        .part("file", part);
    let body = graph::send_json(call.post("media")?.multipart(form)).await?;
    body.get("id")
        .and_then(Value::as_str)
        .map(str::to_owned)
        .ok_or_else(|| {
            ChannelError::transient(
                "whatsapp_provider_error",
                "the provider returned no media id",
            )
        })
}

async fn media_object(call: &Call, message: &OutgoingMessage) -> Result<Value, ChannelError> {
    match message
        .media
        .as_ref()
        .and_then(|media| media.url.as_deref())
    {
        Some(url) => Ok(json!({ "link": url })),
        None => Ok(json!({ "id": upload_media(call, message).await? })),
    }
}

fn filename_of(message: &OutgoingMessage, fallback: Option<&str>) -> String {
    message
        .media
        .as_ref()
        .map(|media| media.filename.clone())
        .filter(|name| !name.trim().is_empty())
        .or_else(|| fallback.map(str::to_owned))
        .unwrap_or_else(|| "arquivo".to_owned())
}

fn tagged(kind: &str, object: Value) -> Value {
    let mut payload = Map::new();
    payload.insert("type".to_owned(), json!(kind));
    payload.insert(kind.to_owned(), object);
    Value::Object(payload)
}

async fn content(call: &Call, message: &OutgoingMessage) -> Result<Value, ChannelError> {
    let body = message.body.as_str();
    Ok(match &message.content {
        OutgoingContent::Text => {
            json!({ "type": "text", "text": { "preview_url": false, "body": body } })
        }
        OutgoingContent::Media { kind, filename, .. } => {
            let kind = match kind.as_str() {
                kind @ ("image" | "audio" | "video" | "sticker" | "document") => kind,
                _ => "document",
            };
            let mut object = media_object(call, message).await?;
            if !matches!(kind, "audio" | "sticker")
                && !body.trim().is_empty()
                && !body.starts_with('[')
            {
                object["caption"] = json!(body);
            }
            if kind == "document" {
                object["filename"] = json!(filename_of(message, filename.as_deref()));
            }
            tagged(kind, object)
        }
        OutgoingContent::Buttons { options } => json!({
            "type": "interactive",
            "interactive": {
                "type": "button",
                "body": { "text": body },
                "action": { "buttons": options.iter().map(|option| json!({
                    "type": "reply",
                    "reply": { "id": option.id, "title": option.title },
                })).collect::<Vec<_>>() },
            },
        }),
        OutgoingContent::List { button, sections } => json!({
            "type": "interactive",
            "interactive": {
                "type": "list",
                "body": { "text": body },
                "action": {
                    "button": if button.trim().is_empty() { "Ver opções" } else { button.as_str() },
                    "sections": sections.iter().map(|section| json!({
                        "title": section.title.clone().unwrap_or_default(),
                        "rows": section.options.iter().map(|option| json!({
                            "id": option.id,
                            "title": option.title,
                            "description": option.description.clone().unwrap_or_default(),
                        })).collect::<Vec<_>>(),
                    })).collect::<Vec<_>>(),
                },
            },
        }),
        OutgoingContent::Template {
            name,
            language,
            parameters,
            header,
        } => {
            if name.trim().is_empty() {
                return Err(ChannelError::permanent(
                    "whatsapp_provider_error",
                    "informe o modelo",
                ));
            }
            let mut template = json!({
                "name": name,
                "language": { "code": if language.trim().is_empty() { "pt_BR" } else { language.as_str() } },
            });
            let mut components = Vec::new();
            if message.media.is_some() {
                let kind = header
                    .as_ref()
                    .map(|header| header.kind.as_str())
                    .filter(|kind| matches!(*kind, "image" | "video"))
                    .unwrap_or("document");
                let mut object = media_object(call, message).await?;
                if kind == "document" {
                    object["filename"] = json!(filename_of(
                        message,
                        header
                            .as_ref()
                            .and_then(|header| header.filename.as_deref())
                    ));
                }
                components.push(json!({ "type": "header", "parameters": [tagged(kind, object)] }));
            }
            if !parameters.is_empty() {
                components.push(json!({
                    "type": "body",
                    "parameters": parameters.iter().map(|value| json!({ "type": "text", "text": value })).collect::<Vec<_>>(),
                }));
            }
            if !components.is_empty() {
                template["components"] = json!(components);
            }
            json!({ "type": "template", "template": template })
        }
    })
}

#[async_trait]
impl MessagingChannel for WhatsappChannel {
    fn definition(&self) -> ChannelDefinition {
        serde_json::from_str(include_str!("../locales/channel.json"))
            .expect("valid channel definition")
    }

    fn key(&self) -> &'static str {
        KEY
    }

    fn contact_kind(&self) -> ContactPointKind {
        ContactPointKind::Phone
    }

    fn uses_references(&self) -> bool {
        false
    }

    fn family(&self) -> Option<String> {
        Some(aphel_sdk::messaging::FAMILY_WHATSAPP.to_owned())
    }

    fn secret_names(&self) -> Vec<&'static str> {
        vec![ACCESS_TOKEN, APP_SECRET, VERIFY_TOKEN]
    }

    fn required_secrets(&self) -> Vec<&'static str> {
        vec![ACCESS_TOKEN, APP_SECRET, VERIFY_TOKEN]
    }

    fn validate_config(&self, config: &Value) -> ValidatedConfig {
        let mut violations = Vec::new();
        let mut normalized = Map::new();
        for (key, max) in [("phone_number_id", 32), ("business_account_id", 32)] {
            let value = config_text(config, key);
            if let Some(value) = &value
                && !is_digits(value, max)
            {
                violations.push(FieldViolation::new(
                    format!("config.{key}"),
                    "use só números",
                ));
            }
            normalized.insert(key.to_owned(), json!(value));
        }
        if config_text(config, "phone_number_id").is_none() {
            violations.push(FieldViolation::new(
                "config.phone_number_id",
                "preencha este campo",
            ));
        }
        normalized.insert(
            "display_phone_number".to_owned(),
            json!(config_text(config, "display_phone_number")),
        );
        ValidatedConfig {
            config: Value::Object(normalized),
            violations,
        }
    }

    fn max_body_chars(&self) -> usize {
        self.rules()
            .map_or(DEFAULT_MAX_BODY, |rules| rules.max_body_chars)
    }

    fn address(&self, config: &Value) -> String {
        config_text(config, "display_phone_number")
            .or_else(|| config_text(config, "phone_number_id"))
            .unwrap_or_default()
    }

    async fn test(
        &self,
        _ctx: &Ctx<'_>,
        context: &ChannelContext<'_>,
    ) -> Result<String, ChannelError> {
        let call = Call::of(context)?;
        if let Some(account) = config_text(context.config, "business_account_id")
            && let Err(error) = graph::send_json(
                graph::client()?
                    .post(format!("{BASE_URL}/{account}/subscribed_apps"))
                    .bearer_auth(&call.access_token),
            )
            .await
        {
            tracing::warn!(account, error = %error, "whatsapp app subscription failed");
        }
        let body = graph::send_json(call.get(&format!(
            "{BASE_URL}/{}?fields=display_phone_number,verified_name",
            call.phone_number_id
        ))?)
        .await?;
        let text = |key: &str| {
            body.get(key)
                .and_then(Value::as_str)
                .unwrap_or_default()
                .trim()
                .to_owned()
        };
        Ok(
            format!("{} {}", text("verified_name"), text("display_phone_number"))
                .trim()
                .chars()
                .take(200)
                .collect(),
        )
    }

    async fn send(
        &self,
        _ctx: &Ctx<'_>,
        context: &ChannelContext<'_>,
        message: &OutgoingMessage,
    ) -> Result<SentMessage, ChannelError> {
        let call = Call::of(context)?;
        let to: String = message.to.chars().filter(char::is_ascii_digit).collect();
        if to.is_empty() {
            return Err(ChannelError::permanent(
                "whatsapp_provider_error",
                "a conversa não tem telefone",
            ));
        }
        let mut payload =
            json!({ "messaging_product": "whatsapp", "recipient_type": "individual", "to": to });
        if let (Value::Object(target), Value::Object(extra)) =
            (&mut payload, content(&call, message).await?)
        {
            target.extend(extra);
        }
        let body = graph::send_json(call.post("messages")?.json(&payload)).await?;
        let external_id = body
            .pointer("/messages/0/id")
            .and_then(Value::as_str)
            .filter(|id| !id.is_empty())
            .ok_or_else(|| {
                ChannelError::transient(
                    "whatsapp_provider_error",
                    "the provider did not return a message id",
                )
            })?;
        Ok(SentMessage {
            external_id: external_id.chars().take(255).collect(),
        })
    }

    async fn fetch_media(
        &self,
        _ctx: &Ctx<'_>,
        context: &ChannelContext<'_>,
        media_ref: &str,
    ) -> Result<FetchedMedia, ChannelError> {
        if !is_digits(media_ref, 64) {
            return Err(ChannelError::permanent(
                "messaging_media_invalid",
                "the media id is invalid",
            ));
        }
        let call = Call::of(context)?;
        let info = graph::send_json(call.get(&format!("{BASE_URL}/{media_ref}"))?).await?;
        let url = info
            .get("url")
            .and_then(Value::as_str)
            .filter(|url| graph::meta_host(url))
            .ok_or_else(|| {
                ChannelError::transient(
                    "whatsapp_provider_error",
                    "the provider returned no media URL",
                )
            })?;
        let bytes = graph::send(call.get(url)?).await?;
        Ok(FetchedMedia {
            mime_type: info
                .get("mime_type")
                .and_then(Value::as_str)
                .unwrap_or("application/octet-stream")
                .to_owned(),
            filename: None,
            bytes,
        })
    }

    fn webhook_url(&self, public_base_url: &str, channel_id: uuid::Uuid) -> Option<String> {
        Some(channel_webhook_url(public_base_url, channel_id))
    }

    fn verify_webhook(
        &self,
        context: &ChannelContext<'_>,
        query: &BTreeMap<String, String>,
    ) -> Result<String, ChannelError> {
        webhook::verify(context, query)
    }

    fn read_webhook(
        &self,
        context: &ChannelContext<'_>,
        request: &WebhookRequest<'_>,
    ) -> Result<WebhookBatch, ChannelError> {
        webhook::read(context, request)
    }
}

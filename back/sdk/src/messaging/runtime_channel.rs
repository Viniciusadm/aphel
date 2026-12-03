use std::sync::Arc;

use async_trait::async_trait;
use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use serde_json::{Map, Value, json};

use aphel_kernel::errors::FieldViolation;
use aphel_kernel::modules::RuntimeContribution;
use aphel_kernel::modules::intern::intern;

use super::{
    ChannelContext, ChannelDefinition, ChannelError, ChannelRules, FamilyRules, FetchedMedia,
    MessagingChannel, OutgoingMessage, ReplyWindow, SentMessage, ValidatedConfig, family_rules,
};
use crate::party::ContactPointKind;

const DEFAULT_MAX_BODY: usize = 4096;
const PLUGIN_FAILED: &str = "messaging_plugin_failed";

pub struct RuntimeChannel {
    key: &'static str,
    definition: ChannelDefinition,
    contribution: Arc<RuntimeContribution>,
}

impl RuntimeChannel {
    pub fn of(contribution: Arc<RuntimeContribution>) -> Option<Self> {
        let mut data = contribution.data.clone();
        if let Value::Object(object) = &mut data {
            object.insert("key".to_owned(), json!(contribution.name));
            for list in ["fields", "secrets"] {
                object.entry(list).or_insert_with(|| json!([]));
            }
            object.entry("defaults").or_insert_with(|| json!({}));
            object.entry("label").or_insert_with(|| json!({}));
        }
        let definition: ChannelDefinition = serde_json::from_value(data)
            .inspect_err(|error| {
                tracing::warn!(name = contribution.name, %error, "ignoring an invalid messaging channel contribution");
            })
            .ok()?;
        Some(Self {
            key: contribution.name,
            definition,
            contribution,
        })
    }

    fn input(
        &self,
        ctx: &crate::Ctx<'_>,
        operation: &str,
        context: &ChannelContext<'_>,
    ) -> Map<String, Value> {
        let mut input = Map::new();
        input.insert("op".to_owned(), json!(operation));
        input.insert("channel_id".to_owned(), json!(context.channel_id));
        input.insert(
            "webhook_url".to_owned(),
            json!(
                self.webhook_url(
                    crate::runtime()
                        .unwrap_or_else(|_| ctx.runtime())
                        .public_base_url()
                        .get()
                        .trim_end_matches('/'),
                    context.channel_id,
                )
            ),
        );
        input.insert("config".to_owned(), context.config.clone());
        input.insert(
            "credentials".to_owned(),
            json!(context.credentials.to_map()),
        );
        input
    }

    async fn call(
        &self,
        ctx: &crate::Ctx<'_>,
        input: Map<String, Value>,
    ) -> Result<Value, ChannelError> {
        let output = self
            .contribution
            .call(ctx, Value::Object(input))
            .await
            .map_err(|error| {
                ChannelError::transient(
                    PLUGIN_FAILED,
                    format!("the channel plugin failed: {error}"),
                )
            })?;
        if let Some(error) = output.get("error") {
            let code = error
                .get("code")
                .and_then(Value::as_str)
                .filter(|code| code.len() <= 64)
                .map(intern)
                .unwrap_or(PLUGIN_FAILED);
            let message = error
                .get("message")
                .and_then(Value::as_str)
                .unwrap_or("the channel plugin reported an error")
                .chars()
                .take(300)
                .collect::<String>();
            let permanent = error
                .get("permanent")
                .and_then(Value::as_bool)
                .unwrap_or(false);
            return Err(if permanent {
                ChannelError::permanent(code, message)
            } else {
                ChannelError::transient(code, message)
            });
        }
        Ok(output)
    }
}

fn text_of(config: &Value, key: &str) -> Option<String> {
    config
        .get(key)
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
}

#[async_trait]
impl MessagingChannel for RuntimeChannel {
    fn definition(&self) -> ChannelDefinition {
        self.definition.clone()
    }

    fn key(&self) -> &'static str {
        self.key
    }

    fn contact_kind(&self) -> ContactPointKind {
        match self.definition.contact_kind.as_deref() {
            Some("email") => ContactPointKind::Email,
            Some("web") => ContactPointKind::Web,
            _ => ContactPointKind::Phone,
        }
    }

    fn uses_references(&self) -> bool {
        self.contact_kind() == ContactPointKind::Email
    }

    fn family(&self) -> Option<String> {
        self.definition.family.clone()
    }

    fn rules(&self) -> Option<FamilyRules> {
        self.definition
            .rules
            .map(ChannelRules::into_family_rules)
            .or_else(|| self.family().as_deref().and_then(family_rules))
    }

    fn reply_window(&self) -> Option<ReplyWindow> {
        let window = self.rules().and_then(|rules| rules.reply_window)?;
        match self.definition.reply_window_seconds {
            Some(seconds) if seconds <= 0 => None,
            Some(seconds) => Some(ReplyWindow { seconds, ..window }),
            None => Some(window),
        }
    }

    fn secret_names(&self) -> Vec<&'static str> {
        self.definition
            .secrets
            .iter()
            .map(|secret| intern(&secret.key))
            .collect()
    }

    fn required_secrets(&self) -> Vec<&'static str> {
        self.definition
            .secrets
            .iter()
            .filter(|secret| secret.required)
            .map(|secret| intern(&secret.key))
            .collect()
    }

    fn validate_config(&self, config: &Value) -> ValidatedConfig {
        let mut normalized = Map::new();
        let mut violations = Vec::new();
        for field in &self.definition.fields {
            let value = text_of(config, &field.key)
                .or_else(|| self.definition.defaults.get(&field.key).cloned());
            if field.required && value.is_none() {
                violations.push(FieldViolation::new(
                    format!("config.{}", field.key),
                    "preencha este campo",
                ));
            }
            if !field.options.is_empty()
                && let Some(value) = &value
                && !field.options.iter().any(|option| &option.value == value)
            {
                violations.push(FieldViolation::new(
                    format!("config.{}", field.key),
                    "escolha uma das opções",
                ));
            }
            normalized.insert(field.key.clone(), json!(value));
        }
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
        self.definition
            .fields
            .iter()
            .find_map(|field| text_of(config, &field.key))
            .unwrap_or_default()
    }

    async fn test(
        &self,
        ctx: &crate::Ctx<'_>,
        context: &ChannelContext<'_>,
    ) -> Result<String, ChannelError> {
        let output = self.call(ctx, self.input(ctx, "test", context)).await?;
        Ok(output
            .get("detail")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .chars()
            .take(200)
            .collect())
    }

    async fn send(
        &self,
        ctx: &crate::Ctx<'_>,
        context: &ChannelContext<'_>,
        message: &OutgoingMessage,
    ) -> Result<SentMessage, ChannelError> {
        let mut input = self.input(ctx, "send", context);
        let mut message = message.clone();
        if let Some(media) = message.media.as_mut()
            && media.url.is_some()
        {
            media.bytes = Vec::new();
        }
        input.insert(
            "message".to_owned(),
            serde_json::to_value(&message).unwrap_or(Value::Null),
        );
        let output = self.call(ctx, input).await?;
        let external_id = output
            .get("external_id")
            .and_then(Value::as_str)
            .filter(|id| !id.is_empty())
            .ok_or_else(|| {
                ChannelError::transient(PLUGIN_FAILED, "the channel plugin returned no message id")
            })?;
        Ok(SentMessage {
            external_id: external_id.chars().take(255).collect(),
        })
    }

    async fn fetch_media(
        &self,
        ctx: &crate::Ctx<'_>,
        context: &ChannelContext<'_>,
        media_ref: &str,
    ) -> Result<FetchedMedia, ChannelError> {
        let mut input = self.input(ctx, "fetch_media", context);
        input.insert("media_ref".to_owned(), json!(media_ref));
        let output = self.call(ctx, input).await?;
        let bytes = output
            .get("base64")
            .and_then(Value::as_str)
            .and_then(|text| STANDARD.decode(text).ok())
            .ok_or_else(|| {
                ChannelError::transient(PLUGIN_FAILED, "the channel plugin returned no media")
            })?;
        Ok(FetchedMedia {
            mime_type: output
                .get("mime_type")
                .and_then(Value::as_str)
                .unwrap_or("application/octet-stream")
                .to_owned(),
            filename: output
                .get("filename")
                .and_then(Value::as_str)
                .map(str::to_owned),
            bytes,
        })
    }

    fn webhook_url(&self, public_base_url: &str, channel_id: uuid::Uuid) -> Option<String> {
        let path = self.definition.webhook_path.as_deref()?;
        let source = self.contribution.source.as_deref()?;
        Some(format!(
            "{public_base_url}/api/v1/public/p/{source}/{}",
            path.trim_start_matches('/')
                .replace("{channel_id}", &channel_id.to_string())
        ))
    }

    fn source(&self) -> Option<String> {
        self.contribution.source.clone()
    }
}

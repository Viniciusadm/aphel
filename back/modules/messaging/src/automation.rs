use async_trait::async_trait;
use serde_json::{Value, json};

use crate::sending;
use crate::store;
use aphel_contract_automation::application::actions::{
    ActionContext, AutomationAction, ValidationContext, invalid, only_keys, required_text, text,
};
use aphel_contract_automation::application::triggers::is_automatable;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::messaging::OutgoingContent;
use aphel_sdk::platform::domain::access::Permission;

pub(crate) const SEND_MESSAGE: &str = "messaging.send_message";
const MAX_BODY: usize = 4096;
const KEYS: [&str; 5] = [
    "body",
    "template_name",
    "template_language",
    "template_parameters",
    "attachment",
];

pub(crate) struct SendMessage;

fn parameters(config: &Value) -> Vec<String> {
    config
        .get("template_parameters")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .map(|value| value.chars().take(1024).collect())
        .collect()
}

#[async_trait]
impl AutomationAction for SendMessage {
    fn key(&self) -> &'static str {
        SEND_MESSAGE
    }
    fn label(&self) -> &'static str {
        "Enviar mensagem"
    }
    fn description(&self) -> &'static str {
        "Sends a message in the most recent conversation linked to the record (WhatsApp, e-mail...). Outside the WhatsApp 24-hour window the approved template is sent instead, when one is set. `attachment` (a file id, or a template such as {{trigger.payload.signed_file_id}}) sends the file as a document with the text as its caption; outside the window only the template goes"
    }
    fn config_schema(&self) -> Value {
        json!({
            "type": "object",
            "properties": {
                "body": { "type": "string", "maxLength": MAX_BODY },
                "template_name": { "type": "string", "maxLength": 512 },
                "template_language": { "type": "string", "maxLength": 16 },
                "template_parameters": { "type": "array", "items": { "type": "string" }, "maxItems": 10 },
                "attachment": { "type": "string", "maxLength": 512 },
            },
            "required": ["body"],
            "additionalProperties": false,
        })
    }
    fn supports(&self, record_type: &str) -> bool {
        is_automatable(record_type)
    }
    fn required_permissions(&self, _record_type: &str, _config: &Value) -> Vec<Permission> {
        vec![crate::REPLY]
    }
    async fn validate(
        &self,
        context: &ValidationContext<'_>,
        config: &Value,
    ) -> Result<Vec<FieldViolation>, AppError> {
        let mut violations = Vec::new();
        if only_keys(context, config, &KEYS, &mut violations) {
            required_text(context, config, "body", MAX_BODY, &mut violations);
            if text(config, "template_name").is_some()
                != text(config, "template_language").is_some()
            {
                violations.push(context.violation(
                    "template_language",
                    "informe o nome e o idioma do modelo juntos",
                ));
            }
            if let Some(attachment) = text(config, "attachment")
                && !attachment.contains("{{")
                && uuid::Uuid::parse_str(attachment).is_err()
            {
                violations.push(
                    context.violation("attachment", "informe o id de um arquivo ou um modelo"),
                );
            }
        }
        Ok(violations)
    }
    async fn execute(
        &self,
        context: &ActionContext<'_>,
        config: &Value,
    ) -> Result<Value, AppError> {
        let body = text(config, "body").ok_or_else(|| invalid("the message is empty"))?;
        let runtime = aphel_sdk::runtime()?;
        let ctx = runtime.ctx(context.scope).await?;
        let conversation_id = store::latest_linked_conversation(ctx.pool(), context.record)
            .await?
            .ok_or_else(|| {
                AppError::validation_code(
                    NO_CONVERSATION,
                    "the record has no conversation to send the message to",
                )
            })?;
        let template = match (
            text(config, "template_name"),
            text(config, "template_language"),
        ) {
            (Some(name), Some(language)) => Some(OutgoingContent::Template {
                name: name.to_owned(),
                language: language.to_owned(),
                parameters: parameters(config),
                header: None,
            }),
            _ => None,
        };
        let open = sending::window_open(&ctx, conversation_id).await?;
        let attachment = text(config, "attachment").map(|id| OutgoingContent::Media {
            kind: "document".to_owned(),
            file_id: id.to_owned(),
            filename: None,
        });
        let (body, content) = match (open, template, attachment) {
            (false, Some(template), _) => (String::new(), template),
            (_, _, Some(media)) => (body.to_owned(), media),
            _ => (body.to_owned(), OutgoingContent::Text),
        };
        let (_, _, message) =
            sending::queue_reply(&ctx, context.scope, conversation_id, &body, content).await?;
        Ok(json!({
            "conversation_id": conversation_id.to_string(),
            "message_id": message.id.to_string(),
            "template": message.message_type == "template",
        }))
    }
}

pub(crate) const NO_CONVERSATION: &str = "messaging_no_conversation";

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::opt_outs::Purpose;
use crate::outbound::{self, Outbound, Recipient};
use aphel_contract_automation::application::actions::{
    ActionContext, AutomationAction, ValidationContext, invalid, object, only_keys, required_text,
    text,
};
use aphel_contract_automation::application::gateway::{Reference, USER};
use aphel_contract_automation::application::triggers::is_automatable;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::messaging::{OutgoingContent, TemplateHeader};
use aphel_sdk::platform::application::fields::FieldSet;
use aphel_sdk::platform::application::shared::RecordRef;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::platform::domain::fields::FieldType;

const SEND_TO_PHONE: &str = "messaging.send_to_phone";
const MAX_BODY: usize = 4096;
const KEYS: [&str; 8] = [
    "to",
    "channel_id",
    "body",
    "template_name",
    "template_language",
    "template_parameters",
    "attachment",
    "purpose",
];

enum FieldKind {
    User,
    Phone,
    Record(String),
}

fn kind_of(fields: &FieldSet, key: &str) -> Option<FieldKind> {
    let definition = &fields.find(key)?.definition;
    match definition.field_type.base_type() {
        FieldType::User => Some(FieldKind::User),
        FieldType::Phone => Some(FieldKind::Phone),
        FieldType::Record => definition
            .config
            .target_record_type
            .clone()
            .map(FieldKind::Record),
        _ => None,
    }
}

fn split_path(path: &str) -> (&str, Option<&str>) {
    match path.split_once('.') {
        Some((first, second)) => (first, Some(second)),
        None => (path, None),
    }
}

async fn check_field(context: &ValidationContext<'_>, path: &str) -> Result<bool, AppError> {
    let (first, second) = split_path(path);
    Ok(match (kind_of(context.fields, first), second) {
        (Some(_), None) => true,
        (Some(FieldKind::Record(target)), Some(second)) => {
            let fields = context.gateway.fields(context.scope, &target).await?;
            kind_of(&fields, second).is_some()
        }
        _ => false,
    })
}

async fn check_recipient(
    context: &ValidationContext<'_>,
    config: &Value,
    violations: &mut Vec<FieldViolation>,
) -> Result<(), AppError> {
    let Some(to) = config.get("to") else {
        violations.push(context.violation("to", "is required"));
        return Ok(());
    };
    match text(to, "type") {
        Some("record") => {}
        Some("phone") => {
            if text(to, "phone")
                .is_none_or(|phone| !phone.starts_with('+') && !phone.contains("{{"))
            {
                violations.push(context.violation(
                    "to.phone",
                    "use the international format, such as +55 61 99999-0000",
                ));
            }
        }
        Some("user") => match text(to, "user_id") {
            Some(id) if id.contains("{{") => {}
            Some(id) => {
                context
                    .reference(violations, "to.user_id", Reference::new(USER, id))
                    .await?
            }
            None => violations.push(context.violation("to.user_id", "is required")),
        },
        Some("field") => {
            let valid = match text(to, "field") {
                Some(path) => check_field(context, path).await?,
                None => false,
            };
            if !valid {
                violations.push(context.violation(
                    "to.field",
                    "must be a user, phone or record field, or one of those of a referenced record",
                ));
            }
        }
        _ => violations.push(context.violation("to.type", "must be phone, user, field or record")),
    }
    if let Some(fallback) = to.get("fallback").filter(|value| !value.is_null()) {
        if fallback.get("fallback").is_some() {
            violations.push(context.violation("to.fallback", "cannot have its own fallback"));
        } else {
            Box::pin(check_recipient(
                context,
                &json!({ "to": fallback }),
                violations,
            ))
            .await?;
        }
    }
    Ok(())
}

fn lacks_phone(error: &AppError) -> bool {
    matches!(
        error,
        AppError::Coded { code, .. }
            | AppError::CodedFields { code, .. }
            | AppError::CodedDetails { code, .. }
            if *code == crate::errors::RECIPIENT_WITHOUT_PHONE
    )
}

fn lookup<'a>(record: &'a Value, key: &str) -> Option<&'a str> {
    record
        .get(key)
        .filter(|value| !value.is_null())
        .or_else(|| {
            record
                .get("custom_fields")
                .and_then(|custom| custom.get(key))
        })
        .and_then(Value::as_str)
        .filter(|value| !value.is_empty())
}

fn missing() -> AppError {
    AppError::validation_code(
        crate::errors::RECIPIENT_WITHOUT_PHONE,
        "the record does not say who receives the message",
    )
}

fn from_field(kind: Option<FieldKind>, value: &str) -> Result<Recipient, AppError> {
    Ok(match kind.ok_or_else(missing)? {
        FieldKind::User => Recipient::User(value.to_owned()),
        FieldKind::Phone => Recipient::Phone(value.to_owned()),
        FieldKind::Record(target) => Recipient::Record(RecordRef::parse(&target, value)?),
    })
}

async fn recipient(context: &ActionContext<'_>, to: &Value) -> Result<Recipient, AppError> {
    match text(to, "type") {
        Some("record") => Ok(Recipient::Record(context.record.clone())),
        Some("phone") => text(to, "phone")
            .map(|phone| Recipient::Phone(phone.to_owned()))
            .ok_or_else(missing),
        Some("user") => text(to, "user_id")
            .map(|id| Recipient::User(id.to_owned()))
            .ok_or_else(missing),
        Some("field") => {
            let (first, second) = split_path(text(to, "field").ok_or_else(missing)?);
            let value = lookup(context.record_data, first).ok_or_else(missing)?;
            let kind = kind_of(context.fields, first);
            let Some(second) = second else {
                return from_field(kind, value);
            };
            let Some(FieldKind::Record(target)) = kind else {
                return Err(missing());
            };
            let record = RecordRef::parse(&target, value)?;
            let data = context
                .gateway
                .load_record(context.scope, &record)
                .await?
                .ok_or_else(missing)?;
            let fields = context.gateway.fields(context.scope, &target).await?;
            if fields.is_hidden(second) {
                return Err(missing());
            }
            let value = lookup(&data, second).ok_or_else(missing)?;
            from_field(kind_of(&fields, second), value)
        }
        _ => Err(invalid(
            "the recipient must be phone, user, field or record",
        )),
    }
}

fn template(config: &Value) -> Option<OutgoingContent> {
    let header = text(config, "attachment").map(|id| TemplateHeader {
        kind: "document".to_owned(),
        file_id: id.to_owned(),
        filename: None,
    });
    Some(OutgoingContent::Template {
        name: text(config, "template_name")?.to_owned(),
        language: text(config, "template_language")?.to_owned(),
        parameters: config
            .get("template_parameters")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(Value::as_str)
            .map(|value| value.chars().take(1024).collect())
            .collect(),
        header,
    })
}

pub(crate) struct SendToPhone;

#[async_trait]
impl AutomationAction for SendToPhone {
    fn key(&self) -> &'static str {
        SEND_TO_PHONE
    }
    fn label(&self) -> &'static str {
        "Enviar mensagem para um telefone"
    }
    fn description(&self) -> &'static str {
        "Sends a message to a phone (WhatsApp...), opening the conversation when there is none. `to` is {type: phone, phone}, {type: user, user_id}, {type: record} (the record's own phone) or {type: field, field}, where field is a user, phone or record field, optionally of a referenced record (organization_id.owner_id). `to.fallback` (same shape) receives instead when the first recipient is empty or has no phone. A user receives on the notification phone. Opt-outs are respected. On channels with a reply window (Meta) a number that has not written in the last 24 hours only gets the approved template"
    }
    fn config_schema(&self) -> Value {
        json!({
            "type": "object",
            "properties": {
                "to": {
                    "type": "object",
                    "properties": {
                        "type": { "type": "string", "enum": ["phone", "user", "field", "record"] },
                        "phone": { "type": "string", "maxLength": 64 },
                        "user_id": { "type": "string", "maxLength": 64 },
                        "field": { "type": "string", "maxLength": 200 },
                        "fallback": {
                            "type": "object",
                            "properties": {
                                "type": { "type": "string", "enum": ["phone", "user", "field", "record"] },
                                "phone": { "type": "string", "maxLength": 64 },
                                "user_id": { "type": "string", "maxLength": 64 },
                                "field": { "type": "string", "maxLength": 200 },
                            },
                            "required": ["type"],
                        },
                    },
                    "required": ["type"],
                },
                "channel_id": { "type": "string", "format": "uuid", "readOnly": true },
                "body": { "type": "string", "maxLength": MAX_BODY },
                "template_name": { "type": "string", "maxLength": 512 },
                "template_language": { "type": "string", "maxLength": 16 },
                "template_parameters": { "type": "array", "items": { "type": "string" }, "maxItems": 10 },
                "attachment": { "type": "string", "maxLength": 512 },
                "purpose": { "type": "string", "enum": ["transactional", "marketing"] },
            },
            "required": ["to", "body"],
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
        if !only_keys(context, config, &KEYS, &mut violations) {
            return Ok(violations);
        }
        if object(config, "to").is_some() {
            check_recipient(context, config, &mut violations).await?;
        } else {
            violations.push(context.violation("to", "is required"));
        }
        required_text(context, config, "body", MAX_BODY, &mut violations);
        if text(config, "template_name").is_some() != text(config, "template_language").is_some() {
            violations.push(context.violation(
                "template_language",
                "informe o nome e o idioma do modelo juntos",
            ));
        }
        for key in ["channel_id", "attachment"] {
            if let Some(id) = text(config, key)
                && !id.contains("{{")
                && Uuid::parse_str(id).is_err()
            {
                violations.push(context.violation(key, "informe um id ou um modelo"));
            }
        }
        if text(config, "purpose").is_some_and(|value| Purpose::parse(value).is_none()) {
            violations.push(context.violation("purpose", "must be transactional or marketing"));
        }
        Ok(violations)
    }
    async fn execute(
        &self,
        context: &ActionContext<'_>,
        config: &Value,
    ) -> Result<Value, AppError> {
        let body = text(config, "body").ok_or_else(|| invalid("the message is empty"))?;
        let to = config
            .get("to")
            .ok_or_else(|| invalid("the recipient is missing"))?;
        let first = match recipient(context, to).await {
            Ok(first) => deliver(context, config, body, first).await,
            Err(error) => Err(error),
        };
        match (first, to.get("fallback").filter(|value| !value.is_null())) {
            (Err(error), Some(fallback)) if lacks_phone(&error) => {
                let second = recipient(context, fallback).await?;
                deliver(context, config, body, second).await
            }
            (result, _) => result,
        }
    }
}

async fn deliver(
    context: &ActionContext<'_>,
    config: &Value,
    body: &str,
    recipient: Recipient,
) -> Result<Value, AppError> {
    let runtime = aphel_sdk::runtime()?;
    let ctx = runtime.ctx(context.scope).await?;
    let content = match text(config, "attachment") {
        Some(id) => OutgoingContent::Media {
            kind: "document".to_owned(),
            file_id: id.to_owned(),
            filename: None,
        },
        None => OutgoingContent::Text,
    };
    let (conversation, message) = outbound::send(
        &ctx,
        Outbound {
            channel_id: text(config, "channel_id").and_then(|id| Uuid::parse_str(id).ok()),
            recipient,
            body: body.to_owned(),
            content,
            closed_window_content: template(config),
            purpose: text(config, "purpose")
                .and_then(Purpose::parse)
                .unwrap_or(Purpose::Transactional),
            about: Some(context.record.clone()),
        },
    )
    .await?;
    Ok(json!({
        "conversation_id": conversation.id.to_string(),
        "message_id": message.id.to_string(),
        "template": message.message_type == "template",
    }))
}

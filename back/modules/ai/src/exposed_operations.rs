use aphel_kernel::modules::OperationSpec;
use aphel_sdk::{OperationKey, operation};

use serde::Deserialize;
use serde_json::{Value, json};

use crate::USE;
use crate::config::{TASK_COMPOSE, TASK_NEXT_ACTIONS, TASK_SUMMARY};
use crate::context::ensure_context_type;
use crate::features::{self, PromptRequest};
use crate::model::{AiComposeRequest, AiRecordRequest};
use crate::service::AiSession;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{OperationFuture, operation_input, operation_output};
use aphel_sdk::ai::{AiMessage, PLUGIN_TASK};
use aphel_sdk::platform::application::access::Authorizer;

#[derive(Deserialize)]
#[serde(rename_all = "snake_case")]
enum PromptRole {
    User,
    Assistant,
}

#[derive(Deserialize)]
struct PromptMessage {
    role: PromptRole,
    content: String,
}

#[derive(Deserialize)]
struct CompleteInput {
    #[serde(default)]
    system: Option<String>,
    #[serde(default)]
    prompt: Option<String>,
    #[serde(default)]
    messages: Option<Vec<PromptMessage>>,
    #[serde(default)]
    max_tokens: Option<u32>,
    #[serde(default)]
    temperature: Option<f32>,
}

impl CompleteInput {
    fn into_request(self) -> Result<PromptRequest, AppError> {
        let messages = match (self.prompt, self.messages) {
            (Some(_), Some(_)) => {
                return Err(AppError::Validation(
                    "send either prompt or messages, not both".to_owned(),
                ));
            }
            (Some(prompt), None) => vec![AiMessage::user(prompt)],
            (None, Some(messages)) => messages
                .into_iter()
                .map(|message| match message.role {
                    PromptRole::User => AiMessage::user(message.content),
                    PromptRole::Assistant => AiMessage::assistant(message.content),
                })
                .collect(),
            (None, None) => Vec::new(),
        };
        Ok(PromptRequest {
            system: self.system,
            messages,
            max_tokens: self.max_tokens,
            temperature: self.temperature,
        })
    }
}

fn complete<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&USE)?;
        let request = operation_input::<CompleteInput>(input)?.into_request()?;
        let session = AiSession::open(ctx, PLUGIN_TASK).await?;
        let completion = features::complete(ctx, &session, request).await?;
        Ok(json!({
            "text": completion.text,
            "input_tokens": completion.input_tokens,
            "output_tokens": completion.output_tokens,
            "provider": completion.provider,
            "model": completion.model,
        }))
    })
}

fn summary<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let request: AiRecordRequest = operation_input(input)?;
        ctx.scope.require(&USE)?;
        ensure_context_type(ctx, &request.record_type)?;
        let session = AiSession::open(ctx, TASK_SUMMARY).await?;
        operation_output(
            features::summary(ctx, &session, &request.record_type, &request.record_id).await?,
        )
    })
}

fn next_actions<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let request: AiRecordRequest = operation_input(input)?;
        ctx.scope.require(&USE)?;
        ensure_context_type(ctx, &request.record_type)?;
        let session = AiSession::open(ctx, TASK_NEXT_ACTIONS).await?;
        operation_output(
            features::next_actions(ctx, &session, &request.record_type, &request.record_id).await?,
        )
    })
}

fn compose<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let request: AiComposeRequest = operation_input(input)?;
        ctx.scope.require(&USE)?;
        features::validate_compose(&request)?;
        if let Some(record_type) = &request.record_type {
            ensure_context_type(ctx, record_type)?;
        }
        let session = AiSession::open(ctx, TASK_COMPOSE).await?;
        operation_output(features::compose(ctx, &session, request).await?)
    })
}

const OP_AI_COMPLETE: OperationKey<Value, Value> = operation!("ai.complete");
const OP_AI_SUMMARY: OperationKey<Value, Value> = operation!("ai.summary");
const OP_AI_NEXT_ACTIONS: OperationKey<Value, Value> = operation!("ai.next_actions");
const OP_AI_COMPOSE: OperationKey<Value, Value> = operation!("ai.compose");

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(OP_AI_COMPLETE, OperationSpec::external("Free completion with the configured AI provider, counted in the daily and per-user limits and logged as feature plugin: { system?, prompt } or { system?, messages: [{ role: user|assistant, content }] }, max_tokens? (1-4096, default 1024), temperature? (0-1) -> { text, input_tokens, output_tokens, provider, model }"), complete);
    app.operation(OP_AI_SUMMARY, OperationSpec::external("AI summary of a record the actor can read: { record_type: contact|company|deal, record_id } -> { text, sources, provider, model }"), summary);
    app.operation(OP_AI_NEXT_ACTIONS, OperationSpec::external("Up to 5 suggested next actions for a record: { record_type: contact|company|deal, record_id } -> { suggestions: [{ title, due_in_days, reason }], sources, provider, model }"), next_actions);
    app.operation(OP_AI_COMPOSE, OperationSpec::external("Write or rewrite a text: { context: note|email|message, instruction, draft?, record_type?, record_id? } -> { text, sources, provider, model }"), compose);
}

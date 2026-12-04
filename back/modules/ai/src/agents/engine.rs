use std::sync::Arc;
use std::time::Instant;

use chrono::{DateTime, Utc};
use serde::Serialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::agents::model::{STEP_DONE, STEP_FAILED, STEP_MODEL, STEP_REFUSED, STEP_TOOL, Step};
use crate::agents::store;
use crate::agents::tools::{self, Toolbox};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::OperationEntry;
use aphel_sdk::ai::{AiCallOptions, AiContent, AiMessage, AiRequest, AiRole, truncate};
use aphel_sdk::ai_agents::{Behalf, on_behalf_of};

pub(crate) const MAX_TOOL_ROUNDS: usize = 4;
pub(crate) const MAX_TOKENS: u32 = 4_096;
const MAX_ERROR_CHARS: usize = 1_000;
const MAX_FINDING_CHARS: usize = 6_000;

pub(crate) struct Recorder<'a> {
    pub(crate) ctx: &'a Ctx<'a>,
    pub(crate) run_id: Uuid,
    pub(crate) position: u32,
}

pub(crate) struct StepRecord<'a> {
    pub(crate) kind: &'a str,
    pub(crate) tool: Option<&'a str>,
    pub(crate) input: Option<Value>,
    pub(crate) output: Option<Value>,
    pub(crate) status: &'a str,
    pub(crate) error: Option<String>,
    pub(crate) model: Option<String>,
    pub(crate) call_id: Option<String>,
}

pub(crate) fn started() -> (DateTime<Utc>, Instant) {
    (Utc::now(), Instant::now())
}

impl Recorder<'_> {
    pub(crate) async fn step(
        &mut self,
        record: StepRecord<'_>,
        started: (DateTime<Utc>, Instant),
    ) -> Result<(), AppError> {
        self.position += 1;
        store::insert_step(
            self.ctx.pool(),
            &Step {
                id: Uuid::now_v7(),
                run_id: self.run_id,
                position: self.position,
                kind: record.kind.to_owned(),
                tool: record.tool.map(str::to_owned),
                input: record.input,
                output: record.output,
                status: record.status.to_owned(),
                error: record.error.map(|error| truncate(&error, MAX_ERROR_CHARS)),
                model: record.model,
                call_id: record.call_id,
                started_at: started.0,
                duration_ms: u32::try_from(started.1.elapsed().as_millis()).unwrap_or(u32::MAX),
            },
        )
        .await
    }

    async fn failed_model(
        &mut self,
        error: &AppError,
        at: (DateTime<Utc>, Instant),
    ) -> Result<(), AppError> {
        self.step(
            StepRecord {
                kind: STEP_MODEL,
                tool: None,
                input: None,
                output: None,
                status: STEP_FAILED,
                error: Some(error.to_string()),
                model: None,
                call_id: None,
            },
            at,
        )
        .await
    }
}

async fn call_tool(
    ctx: &Ctx<'_>,
    entry: &OperationEntry,
    input: Value,
    behalf: Option<&Behalf>,
) -> Result<Value, AppError> {
    match behalf {
        Some(behalf) => on_behalf_of(behalf.clone(), tools::call(ctx, entry, input)).await,
        None => tools::call(ctx, entry, input).await,
    }
}

pub(crate) async fn gather(
    ctx: &Ctx<'_>,
    recorder: &mut Recorder<'_>,
    toolbox: &Toolbox,
    options: &(dyn Fn() -> AiCallOptions + Sync),
    system: &str,
    messages: Vec<AiMessage>,
    behalf: Option<&Behalf>,
) -> Result<Vec<Value>, AppError> {
    gather_until(
        ctx,
        recorder,
        toolbox,
        options,
        system,
        messages,
        behalf,
        Limits {
            rounds: MAX_TOOL_ROUNDS,
            hold: &|_| false,
        },
    )
    .await
    .map(|gathered| gathered.findings)
}

pub(crate) struct Limits<'a> {
    pub(crate) rounds: usize,
    pub(crate) hold: &'a (dyn Fn(&OperationEntry) -> bool + Sync),
}

pub(crate) struct HeldCall {
    pub(crate) entry: Arc<OperationEntry>,
    pub(crate) input: Value,
}

pub(crate) struct Gathered {
    pub(crate) findings: Vec<Value>,
    pub(crate) held: Option<HeldCall>,
    pub(crate) rounds: usize,
}

pub(crate) struct ToolUse {
    pub(crate) content: String,
    pub(crate) is_error: bool,
    pub(crate) finding: Option<Value>,
}

pub(crate) async fn use_tool(
    ctx: &Ctx<'_>,
    recorder: &mut Recorder<'_>,
    entry: &OperationEntry,
    input: Value,
    behalf: Option<&Behalf>,
) -> Result<ToolUse, AppError> {
    let at = started();
    let result = call_tool(ctx, entry, input.clone(), behalf).await;
    let (content, is_error) = tools::result_text(&result);
    recorder
        .step(
            StepRecord {
                kind: STEP_TOOL,
                tool: Some(entry.key),
                input: Some(input.clone()),
                output: result.as_ref().ok().cloned(),
                status: if is_error { STEP_FAILED } else { STEP_DONE },
                error: result.as_ref().err().map(ToString::to_string),
                model: None,
                call_id: None,
            },
            at,
        )
        .await?;
    let finding = (!is_error).then(|| {
        json!({
            "tool": entry.key,
            "input": input,
            "result": truncate(&content, MAX_FINDING_CHARS),
        })
    });
    Ok(ToolUse {
        content,
        is_error,
        finding,
    })
}

#[allow(clippy::too_many_arguments)]
pub(crate) async fn gather_until(
    ctx: &Ctx<'_>,
    recorder: &mut Recorder<'_>,
    toolbox: &Toolbox,
    options: &(dyn Fn() -> AiCallOptions + Sync),
    system: &str,
    mut messages: Vec<AiMessage>,
    behalf: Option<&Behalf>,
    limits: Limits<'_>,
) -> Result<Gathered, AppError> {
    let mut findings = Vec::new();
    if toolbox.is_empty() {
        return Ok(Gathered {
            findings,
            held: None,
            rounds: 0,
        });
    }
    let gateway = aphel_sdk::ai::gateway(ctx)?;
    let mut rounds = 0;
    while rounds < limits.rounds {
        rounds += 1;
        let at = started();
        let outcome = match gateway
            .complete(
                ctx,
                options(),
                AiRequest::new(system, messages.clone(), MAX_TOKENS)
                    .temperature(0.2)
                    .tools(toolbox.definitions()),
            )
            .await
        {
            Ok(outcome) => outcome,
            Err(error) => {
                recorder.failed_model(&error, at).await?;
                return Err(error);
            }
        };
        recorder
            .step(
                StepRecord {
                    kind: STEP_MODEL,
                    tool: None,
                    input: None,
                    output: Some(json!({
                        "text": truncate(&outcome.response.text, 2_000),
                        "tool_calls": outcome.response.tool_calls.iter().map(|call| call.name.clone()).collect::<Vec<_>>(),
                    })),
                    status: STEP_DONE,
                    error: None,
                    model: Some(outcome.model.clone()),
                    call_id: Some(outcome.call_id.clone()),
                },
                at,
            )
            .await?;
        if outcome.response.tool_calls.is_empty() {
            break;
        }
        let mut assistant = Vec::new();
        if !outcome.response.text.trim().is_empty() {
            assistant.push(AiContent::Text {
                text: outcome.response.text.clone(),
            });
        }
        let mut results = Vec::new();
        for call in &outcome.response.tool_calls {
            assistant.push(AiContent::ToolCall {
                id: call.id.clone(),
                name: call.name.clone(),
                input: call.input.clone(),
            });
            let (content, is_error) = match toolbox.find(&call.name) {
                Some(entry) if (limits.hold)(entry) => {
                    return Ok(Gathered {
                        findings,
                        held: Some(HeldCall {
                            entry: entry.clone(),
                            input: call.input.clone(),
                        }),
                        rounds,
                    });
                }
                Some(entry) => {
                    let used = use_tool(ctx, recorder, entry, call.input.clone(), behalf).await?;
                    findings.extend(used.finding);
                    (used.content, used.is_error)
                }
                None => {
                    let at = started();
                    let message = "This tool is not available to this agent here.".to_owned();
                    recorder
                        .step(
                            StepRecord {
                                kind: STEP_TOOL,
                                tool: Some(&call.name),
                                input: Some(call.input.clone()),
                                output: None,
                                status: STEP_REFUSED,
                                error: Some(message.clone()),
                                model: None,
                                call_id: None,
                            },
                            at,
                        )
                        .await?;
                    (message, true)
                }
            };
            results.push(AiContent::ToolResult {
                id: call.id.clone(),
                content,
                is_error,
            });
        }
        messages.push(AiMessage {
            role: AiRole::Assistant,
            content: assistant,
        });
        messages.push(AiMessage {
            role: AiRole::User,
            content: results,
        });
    }
    Ok(Gathered {
        findings,
        held: None,
        rounds,
    })
}

pub(crate) fn with_findings(text: &str, findings: &[Value]) -> String {
    if findings.is_empty() {
        return text.to_owned();
    }
    format!(
        "{text}\n<tool_findings>\n{}\n</tool_findings>",
        Value::Array(findings.to_vec())
    )
}

pub(crate) async fn conclude<T: DeserializeOwned + Serialize>(
    ctx: &Ctx<'_>,
    recorder: &mut Recorder<'_>,
    options: &(dyn Fn() -> AiCallOptions + Sync),
    system: &str,
    messages: Vec<AiMessage>,
    name: &str,
    schema: Value,
) -> Result<T, AppError> {
    let gateway = aphel_sdk::ai::gateway(ctx)?;
    let at = started();
    let outcome = match gateway
        .complete(
            ctx,
            options(),
            AiRequest::new(system, messages, MAX_TOKENS)
                .temperature(0.3)
                .structured(name, schema),
        )
        .await
    {
        Ok(outcome) => outcome,
        Err(error) => {
            recorder.failed_model(&error, at).await?;
            return Err(error);
        }
    };
    let output = outcome
        .response
        .output
        .clone()
        .and_then(|value| serde_json::from_value::<T>(value).ok())
        .ok_or_else(|| {
            AppError::unavailable_code(
                "ai_invalid_response",
                "the AI answer did not follow the expected format; try again",
            )
        });
    recorder
        .step(
            StepRecord {
                kind: STEP_MODEL,
                tool: None,
                input: None,
                output: output.as_ref().ok().map(|output| json!(output)),
                status: if output.is_ok() {
                    STEP_DONE
                } else {
                    STEP_FAILED
                },
                error: output.as_ref().err().map(ToString::to_string),
                model: Some(outcome.model.clone()),
                call_id: Some(outcome.call_id.clone()),
            },
            at,
        )
        .await?;
    output
}

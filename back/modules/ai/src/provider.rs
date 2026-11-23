use std::sync::OnceLock;
use std::time::Duration;

use serde_json::{Value, json};

use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{
    AiAudio, AiContent, AiMessage, AiRequest, AiResponse, AiRole, AiStop, AiToolCall, AiUsage,
};

pub(crate) const PROVIDER_ERROR: &str = "ai_provider_error";
pub(crate) const PROVIDER_AUTH_FAILED: &str = "ai_provider_auth_failed";
pub(crate) const PROVIDER_RATE_LIMITED: &str = "ai_provider_rate_limited";
pub(crate) const PROVIDER_TIMEOUT: &str = "ai_provider_timeout";
pub(crate) const REFUSED: &str = "ai_refused";
pub(crate) const EMPTY_RESPONSE: &str = "ai_empty_response";
pub(crate) const UNSUPPORTED: &str = "ai_capability_unsupported";

const REQUEST_TIMEOUT: Duration = Duration::from_secs(120);
const CONNECT_TIMEOUT: Duration = Duration::from_secs(10);
const ANTHROPIC_VERSION: &str = "2023-06-01";
const STRUCTURED_TOOL: &str = "respond";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Protocol {
    Anthropic,
    OpenAiCompatible,
}

impl Protocol {
    pub(crate) const ALL: [Self; 2] = [Self::Anthropic, Self::OpenAiCompatible];

    pub(crate) fn as_str(&self) -> &'static str {
        match self {
            Self::Anthropic => "anthropic",
            Self::OpenAiCompatible => "openai_compatible",
        }
    }

    pub(crate) fn parse(value: &str) -> Option<Self> {
        Self::ALL
            .into_iter()
            .find(|protocol| protocol.as_str() == value)
    }
}

#[derive(Debug, Clone)]
pub(crate) struct Endpoint {
    pub(crate) protocol: Protocol,
    pub(crate) base_url: String,
    pub(crate) api_key: Option<String>,
    pub(crate) model: String,
    pub(crate) json_schema: bool,
}

fn client() -> Result<&'static reqwest::Client, AppError> {
    static CLIENT: OnceLock<reqwest::Client> = OnceLock::new();
    if let Some(client) = CLIENT.get() {
        return Ok(client);
    }
    let client = reqwest::Client::builder()
        .timeout(REQUEST_TIMEOUT)
        .connect_timeout(CONNECT_TIMEOUT)
        .build()
        .map_err(|_| AppError::Internal("could not build the AI HTTP client".to_owned()))?;
    Ok(CLIENT.get_or_init(|| client))
}

fn unavailable(code: &'static str, message: impl Into<String>) -> AppError {
    AppError::unavailable_code(code, message)
}

fn transport_error(error: &reqwest::Error) -> AppError {
    if error.is_timeout() {
        unavailable(PROVIDER_TIMEOUT, "the AI provider did not answer in time")
    } else {
        unavailable(PROVIDER_ERROR, "could not reach the AI provider")
    }
}

fn status_error(status: reqwest::StatusCode, detail: Option<String>) -> AppError {
    match status.as_u16() {
        401 | 403 => unavailable(
            PROVIDER_AUTH_FAILED,
            "the AI provider rejected the configured credentials",
        ),
        429 => AppError::too_many_requests_code(
            PROVIDER_RATE_LIMITED,
            "the AI provider is rate limiting this organization, try again later",
        ),
        code => unavailable(
            PROVIDER_ERROR,
            match detail {
                Some(detail) => format!("the AI provider answered HTTP {code}: {detail}"),
                None => format!("the AI provider answered HTTP {code}"),
            },
        ),
    }
}

pub(crate) fn is_retryable(error: &AppError) -> bool {
    matches!(
        crate::service::error_code(error),
        PROVIDER_ERROR
            | PROVIDER_TIMEOUT
            | PROVIDER_RATE_LIMITED
            | PROVIDER_AUTH_FAILED
            | UNSUPPORTED
    )
}

fn provider_detail(body: &str) -> Option<String> {
    let value: Value = serde_json::from_str(body).ok()?;
    let message = value
        .get("error")
        .and_then(|error| error.get("message").or(Some(error)))
        .and_then(Value::as_str)
        .or_else(|| value.get("message").and_then(Value::as_str))?;
    let message: String = message.chars().take(200).collect();
    (!message.trim().is_empty()).then_some(message)
}

async fn send(request: reqwest::RequestBuilder) -> Result<Value, AppError> {
    let response = request
        .send()
        .await
        .map_err(|error| transport_error(&error))?;
    let status = response.status();
    if !status.is_success() {
        let body = response.text().await.unwrap_or_default();
        return Err(status_error(status, provider_detail(&body)));
    }
    response
        .json::<Value>()
        .await
        .map_err(|_| unavailable(PROVIDER_ERROR, "the AI provider sent an unreadable answer"))
}

fn token_count(value: &Value, key: &str) -> Option<u32> {
    value
        .get(key)
        .and_then(Value::as_u64)
        .and_then(|count| u32::try_from(count).ok())
}

fn without_reasoning(text: &str) -> &str {
    let trimmed = text.trim_start();
    match (trimmed.starts_with("<think>"), trimmed.find("</think>")) {
        (true, Some(end)) => trimmed[end + "</think>".len()..].trim_start(),
        _ => text,
    }
}

fn refused() -> AppError {
    AppError::validation_code(REFUSED, "the AI model declined this request")
}

fn ensure_answer(response: &AiResponse) -> Result<(), AppError> {
    if response.text.trim().is_empty()
        && response.tool_calls.is_empty()
        && response.output.is_none()
    {
        return Err(unavailable(
            EMPTY_RESPONSE,
            "the AI provider returned an empty answer",
        ));
    }
    Ok(())
}

fn role(role: AiRole) -> &'static str {
    match role {
        AiRole::User => "user",
        AiRole::Assistant => "assistant",
    }
}

fn trimmed_base(endpoint: &Endpoint) -> &str {
    endpoint.base_url.trim_end_matches('/')
}

pub(crate) async fn complete(
    endpoint: &Endpoint,
    request: &AiRequest,
) -> Result<AiResponse, AppError> {
    let response = match endpoint.protocol {
        Protocol::Anthropic => anthropic_complete(endpoint, request).await?,
        Protocol::OpenAiCompatible => openai_complete(endpoint, request).await?,
    };
    ensure_answer(&response)?;
    Ok(response)
}

fn anthropic_messages(messages: &[AiMessage]) -> Vec<Value> {
    messages
        .iter()
        .map(|message| {
            let content: Vec<Value> = message
                .content
                .iter()
                .map(|content| match content {
                    AiContent::Text { text } => json!({ "type": "text", "text": text }),
                    AiContent::ToolCall { id, name, input } => {
                        json!({ "type": "tool_use", "id": id, "name": name, "input": input })
                    }
                    AiContent::ToolResult {
                        id,
                        content,
                        is_error,
                    } => json!({
                        "type": "tool_result",
                        "tool_use_id": id,
                        "content": content,
                        "is_error": is_error,
                    }),
                })
                .collect();
            json!({ "role": role(message.role), "content": content })
        })
        .collect()
}

async fn anthropic_complete(
    endpoint: &Endpoint,
    request: &AiRequest,
) -> Result<AiResponse, AppError> {
    let base = trimmed_base(endpoint);
    let url = if base.ends_with("/v1") {
        format!("{base}/messages")
    } else {
        format!("{base}/v1/messages")
    };
    let mut body = json!({
        "model": endpoint.model,
        "max_tokens": request.max_tokens,
        "system": request.system,
        "messages": anthropic_messages(&request.messages),
    });
    if let Some(temperature) = request.temperature {
        body["temperature"] = json!(temperature);
    }
    let mut tools: Vec<Value> = request
        .tools
        .iter()
        .map(|tool| {
            json!({
                "name": tool.name,
                "description": tool.description,
                "input_schema": tool.input_schema,
            })
        })
        .collect();
    if let Some(output) = &request.output {
        tools.push(json!({
            "name": STRUCTURED_TOOL,
            "description": format!("Give the final answer ({})", output.name),
            "input_schema": output.schema,
        }));
        body["tool_choice"] = json!({ "type": "tool", "name": STRUCTURED_TOOL });
    }
    if !tools.is_empty() {
        body["tools"] = Value::Array(tools);
    }
    let answer = send(
        client()?
            .post(url)
            .header("x-api-key", endpoint.api_key.clone().unwrap_or_default())
            .header("anthropic-version", ANTHROPIC_VERSION)
            .header("content-type", "application/json")
            .json(&body),
    )
    .await?;
    let stop_reason = answer.get("stop_reason").and_then(Value::as_str);
    if stop_reason == Some("refusal") {
        return Err(refused());
    }
    let blocks = answer
        .get("content")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut text = String::new();
    let mut tool_calls = Vec::new();
    let mut output = None;
    for block in blocks {
        match block.get("type").and_then(Value::as_str) {
            Some("text") => text.push_str(block.get("text").and_then(Value::as_str).unwrap_or("")),
            Some("tool_use") => {
                let name = block
                    .get("name")
                    .and_then(Value::as_str)
                    .unwrap_or_default()
                    .to_owned();
                let input = block.get("input").cloned().unwrap_or(Value::Null);
                if request.output.is_some() && name == STRUCTURED_TOOL {
                    output = Some(input);
                } else {
                    tool_calls.push(AiToolCall {
                        id: block
                            .get("id")
                            .and_then(Value::as_str)
                            .unwrap_or_default()
                            .to_owned(),
                        name,
                        input,
                    });
                }
            }
            _ => {}
        }
    }
    let usage = answer.get("usage").cloned().unwrap_or(Value::Null);
    Ok(AiResponse {
        text,
        stop: match stop_reason {
            Some("tool_use") if !tool_calls.is_empty() => AiStop::ToolUse,
            Some("max_tokens") => AiStop::MaxTokens,
            _ => AiStop::End,
        },
        tool_calls,
        output,
        usage: AiUsage {
            input_tokens: token_count(&usage, "input_tokens"),
            output_tokens: token_count(&usage, "output_tokens"),
            audio_seconds: None,
        },
    })
}

fn openai_messages(system: &str, messages: &[AiMessage]) -> Vec<Value> {
    let mut out = vec![json!({ "role": "system", "content": system })];
    for message in messages {
        let text = message.text();
        let calls: Vec<Value> = message
            .content
            .iter()
            .filter_map(|content| match content {
                AiContent::ToolCall { id, name, input } => Some(json!({
                    "id": id,
                    "type": "function",
                    "function": { "name": name, "arguments": input.to_string() },
                })),
                _ => None,
            })
            .collect();
        let results: Vec<Value> = message
            .content
            .iter()
            .filter_map(|content| match content {
                AiContent::ToolResult { id, content, .. } => Some(json!({
                    "role": "tool",
                    "tool_call_id": id,
                    "content": content,
                })),
                _ => None,
            })
            .collect();
        if !results.is_empty() {
            out.extend(results);
            continue;
        }
        let mut entry = json!({ "role": role(message.role), "content": text });
        if !calls.is_empty() {
            entry["tool_calls"] = Value::Array(calls);
        }
        out.push(entry);
    }
    out
}

async fn openai_complete(endpoint: &Endpoint, request: &AiRequest) -> Result<AiResponse, AppError> {
    let mut system = request.system.clone();
    let mut body = json!({
        "model": endpoint.model,
        "max_tokens": request.max_tokens,
    });
    if let Some(temperature) = request.temperature {
        body["temperature"] = json!(temperature);
    }
    if !request.tools.is_empty() {
        body["tools"] = Value::Array(
            request
                .tools
                .iter()
                .map(|tool| {
                    json!({
                        "type": "function",
                        "function": {
                            "name": tool.name,
                            "description": tool.description,
                            "parameters": tool.input_schema,
                        },
                    })
                })
                .collect(),
        );
    }
    if let Some(output) = &request.output {
        if endpoint.json_schema {
            body["response_format"] = json!({
                "type": "json_schema",
                "json_schema": { "name": output.name, "schema": output.schema },
            });
        } else {
            body["response_format"] = json!({ "type": "json_object" });
            system.push_str(&format!(
                "\n\nAnswer only with a JSON object that follows this JSON Schema:\n{}",
                output.schema
            ));
        }
    }
    body["messages"] = Value::Array(openai_messages(&system, &request.messages));
    let mut http = client()?
        .post(format!("{}/chat/completions", trimmed_base(endpoint)))
        .header("content-type", "application/json")
        .json(&body);
    if let Some(key) = endpoint.api_key.as_deref().filter(|key| !key.is_empty()) {
        http = http.bearer_auth(key);
    }
    let answer = send(http).await?;
    let choice = answer
        .get("choices")
        .and_then(Value::as_array)
        .and_then(|choices| choices.first())
        .cloned()
        .unwrap_or(Value::Null);
    let finish = choice.get("finish_reason").and_then(Value::as_str);
    if finish == Some("content_filter") {
        return Err(refused());
    }
    let message = choice.get("message").cloned().unwrap_or(Value::Null);
    let text = without_reasoning(
        message
            .get("content")
            .and_then(Value::as_str)
            .unwrap_or_default(),
    )
    .to_owned();
    let tool_calls: Vec<AiToolCall> = message
        .get("tool_calls")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|call| {
            let function = call.get("function")?;
            Some(AiToolCall {
                id: call.get("id")?.as_str()?.to_owned(),
                name: function.get("name")?.as_str()?.to_owned(),
                input: function
                    .get("arguments")
                    .and_then(Value::as_str)
                    .and_then(|arguments| serde_json::from_str(arguments).ok())
                    .unwrap_or(Value::Null),
            })
        })
        .collect();
    let output = request
        .output
        .as_ref()
        .and_then(|_| crate::service::json_object(&text));
    let usage = answer.get("usage").cloned().unwrap_or(Value::Null);
    Ok(AiResponse {
        stop: match finish {
            Some("tool_calls") if !tool_calls.is_empty() => AiStop::ToolUse,
            Some("length") => AiStop::MaxTokens,
            _ => AiStop::End,
        },
        text,
        tool_calls,
        output,
        usage: AiUsage {
            input_tokens: token_count(&usage, "prompt_tokens"),
            output_tokens: token_count(&usage, "completion_tokens"),
            audio_seconds: None,
        },
    })
}

pub(crate) async fn embed(
    endpoint: &Endpoint,
    texts: &[String],
) -> Result<(Vec<Vec<f32>>, AiUsage), AppError> {
    if endpoint.protocol != Protocol::OpenAiCompatible {
        return Err(unavailable(
            UNSUPPORTED,
            "this provider does not offer embeddings; route the embedding tier to an OpenAI-compatible provider",
        ));
    }
    let mut http = client()?
        .post(format!("{}/embeddings", trimmed_base(endpoint)))
        .header("content-type", "application/json")
        .json(&json!({ "model": endpoint.model, "input": texts }));
    if let Some(key) = endpoint.api_key.as_deref().filter(|key| !key.is_empty()) {
        http = http.bearer_auth(key);
    }
    let answer = send(http).await?;
    let mut rows: Vec<(u64, Vec<f32>)> = answer
        .get("data")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|row| {
            let index = row.get("index").and_then(Value::as_u64).unwrap_or(0);
            let vector = row
                .get("embedding")?
                .as_array()?
                .iter()
                .filter_map(Value::as_f64)
                .map(|value| value as f32)
                .collect();
            Some((index, vector))
        })
        .collect();
    rows.sort_by_key(|(index, _)| *index);
    if rows.len() != texts.len() {
        return Err(unavailable(
            EMPTY_RESPONSE,
            "the AI provider returned fewer embeddings than texts",
        ));
    }
    let usage = answer.get("usage").cloned().unwrap_or(Value::Null);
    Ok((
        rows.into_iter().map(|(_, vector)| vector).collect(),
        AiUsage {
            input_tokens: token_count(&usage, "prompt_tokens"),
            output_tokens: None,
            audio_seconds: None,
        },
    ))
}

pub(crate) async fn transcribe(
    endpoint: &Endpoint,
    audio: &AiAudio,
) -> Result<(String, AiUsage), AppError> {
    if endpoint.protocol != Protocol::OpenAiCompatible {
        return Err(unavailable(
            UNSUPPORTED,
            "this provider does not transcribe audio; route the transcription tier to an OpenAI-compatible provider",
        ));
    }
    let part = reqwest::multipart::Part::bytes(audio.bytes.clone())
        .file_name(audio.file_name.clone())
        .mime_str(&audio.mime_type)
        .map_err(|_| AppError::Validation("unsupported audio type".to_owned()))?;
    let mut form = reqwest::multipart::Form::new()
        .text("model", endpoint.model.clone())
        .text("response_format", "json")
        .part("file", part);
    if let Some(language) = &audio.language {
        form = form.text("language", language.clone());
    }
    let mut http = client()?
        .post(format!("{}/audio/transcriptions", trimmed_base(endpoint)))
        .multipart(form);
    if let Some(key) = endpoint.api_key.as_deref().filter(|key| !key.is_empty()) {
        http = http.bearer_auth(key);
    }
    let answer = send(http).await?;
    let text = answer
        .get("text")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_owned();
    let usage = answer.get("usage").cloned().unwrap_or(Value::Null);
    Ok((
        text,
        AiUsage {
            input_tokens: token_count(&usage, "input_tokens"),
            output_tokens: token_count(&usage, "output_tokens"),
            audio_seconds: answer
                .get("duration")
                .and_then(Value::as_f64)
                .map(|seconds| seconds.ceil() as u32),
        },
    ))
}

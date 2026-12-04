use std::sync::OnceLock;
use std::time::Duration;

use serde_json::{Value, json};

use aphel_kernel::Ctx;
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

pub(crate) const PROVIDER_POINT: &str = "ai.provider";
const PLUGIN_PREFIX: &str = "plugin:";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Protocol {
    Anthropic,
    OpenAiCompatible,
    Plugin(&'static str),
}

impl Protocol {
    pub(crate) fn as_str(&self) -> &'static str {
        match self {
            Self::Anthropic => "anthropic",
            Self::OpenAiCompatible => "openai_compatible",
            Self::Plugin(key) => key,
        }
    }

    pub(crate) fn parse(value: &str) -> Option<Self> {
        match value {
            "anthropic" => Some(Self::Anthropic),
            "openai_compatible" => Some(Self::OpenAiCompatible),
            other => {
                let name = other.strip_prefix(PLUGIN_PREFIX)?;
                let valid = !name.is_empty()
                    && name.len() <= 80
                    && name
                        .chars()
                        .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_');
                valid.then(|| Self::Plugin(aphel_sdk::notifications::intern(other)))
            }
        }
    }

    pub(crate) fn plugin(name: &str) -> Option<Self> {
        Self::parse(&format!("{PLUGIN_PREFIX}{name}"))
    }

    fn contribution(&self) -> Option<&'static str> {
        match self {
            Self::Plugin(key) => key.strip_prefix(PLUGIN_PREFIX),
            _ => None,
        }
    }
}

pub(crate) fn provider_contributions(
    ctx: &Ctx<'_>,
) -> Vec<std::sync::Arc<aphel_kernel::modules::RuntimeContribution>> {
    ctx.app().runtime_contributions(PROVIDER_POINT)
}

fn plugin_error(output: &Value) -> Option<AppError> {
    let error = output.get("error")?;
    let message: String = error
        .get("message")
        .and_then(Value::as_str)
        .unwrap_or("the AI provider plugin reported an error")
        .chars()
        .take(300)
        .collect();
    Some(match error.get("code").and_then(Value::as_str) {
        Some("auth_failed") => unavailable(PROVIDER_AUTH_FAILED, message),
        Some("rate_limited") => AppError::too_many_requests_code(PROVIDER_RATE_LIMITED, message),
        Some("timeout") => unavailable(PROVIDER_TIMEOUT, message),
        Some("refused") => refused(),
        Some("unsupported") => unavailable(UNSUPPORTED, message),
        _ => unavailable(PROVIDER_ERROR, message),
    })
}

async fn call_plugin(
    ctx: &Ctx<'_>,
    endpoint: &Endpoint,
    op: &str,
    payload: Value,
) -> Result<Value, AppError> {
    let name = endpoint.protocol.contribution().unwrap_or_default();
    let contribution = provider_contributions(ctx)
        .into_iter()
        .find(|contribution| contribution.name == name)
        .ok_or_else(|| {
            unavailable(
                PROVIDER_ERROR,
                format!("the AI provider plugin {name} is not installed or is turned off"),
            )
        })?;
    let mut input = json!({
        "op": op,
        "base_url": endpoint.base_url,
        "api_key": endpoint.api_key,
        "model": endpoint.model,
        "json_schema": endpoint.json_schema,
    });
    if let (Value::Object(target), Value::Object(extra)) = (&mut input, payload) {
        target.extend(extra);
    }
    let output = contribution.call(ctx, input).await.map_err(|error| {
        unavailable(
            PROVIDER_ERROR,
            format!("the AI provider plugin failed: {error}"),
        )
    })?;
    match plugin_error(&output) {
        Some(error) => Err(error),
        None => Ok(output),
    }
}

fn plugin_usage(output: &Value) -> AiUsage {
    output
        .get("usage")
        .cloned()
        .and_then(|usage| serde_json::from_value(usage).ok())
        .unwrap_or_default()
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

enum SendFailure {
    Status(reqwest::StatusCode, Option<String>),
    Other(AppError),
}

impl From<SendFailure> for AppError {
    fn from(failure: SendFailure) -> Self {
        match failure {
            SendFailure::Status(status, detail) => status_error(status, detail),
            SendFailure::Other(error) => error,
        }
    }
}

async fn send_once(request: reqwest::RequestBuilder) -> Result<Value, SendFailure> {
    let response = request
        .send()
        .await
        .map_err(|error| SendFailure::Other(transport_error(&error)))?;
    let status = response.status();
    if !status.is_success() {
        let body = response.text().await.unwrap_or_default();
        return Err(SendFailure::Status(status, provider_detail(&body)));
    }
    response.json::<Value>().await.map_err(|_| {
        SendFailure::Other(unavailable(
            PROVIDER_ERROR,
            "the AI provider sent an unreadable answer",
        ))
    })
}

async fn send(request: reqwest::RequestBuilder) -> Result<Value, AppError> {
    Ok(send_once(request).await?)
}

fn rejects_temperature(failure: &SendFailure) -> bool {
    matches!(
        failure,
        SendFailure::Status(status, Some(detail))
            if *status == reqwest::StatusCode::BAD_REQUEST
                && detail.to_ascii_lowercase().contains("temperature")
    )
}

async fn send_body(
    mut body: Value,
    build: impl Fn(&Value) -> Result<reqwest::RequestBuilder, AppError>,
) -> Result<Value, AppError> {
    match send_once(build(&body)?).await {
        Ok(answer) => Ok(answer),
        Err(failure) if rejects_temperature(&failure) => {
            match body
                .as_object_mut()
                .and_then(|body| body.remove("temperature"))
            {
                Some(_) => send(build(&body)?).await,
                None => Err(failure.into()),
            }
        }
        Err(failure) => Err(failure.into()),
    }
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
    ctx: &Ctx<'_>,
    endpoint: &Endpoint,
    request: &AiRequest,
) -> Result<AiResponse, AppError> {
    let response = match endpoint.protocol {
        Protocol::Anthropic => anthropic_complete(endpoint, request).await?,
        Protocol::OpenAiCompatible => openai_complete(endpoint, request).await?,
        Protocol::Plugin(_) => {
            let output =
                call_plugin(ctx, endpoint, "complete", json!({ "request": request })).await?;
            serde_json::from_value(output).map_err(|_| {
                unavailable(
                    PROVIDER_ERROR,
                    "the AI provider plugin sent an unreadable answer",
                )
            })?
        }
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
                    AiContent::File {
                        media_type, data, ..
                    } => json!({
                        "type": if content.is_image() { "image" } else { "document" },
                        "source": { "type": "base64", "media_type": media_type, "data": data },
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
    let mut system = request.system.clone();
    if request.output.is_some() {
        system.push_str(&format!(
            "\n\nGive the final answer only by calling the {STRUCTURED_TOOL} tool."
        ));
    }
    let mut body = json!({
        "model": endpoint.model,
        "max_tokens": request.max_tokens,
        "system": system,
        "messages": anthropic_messages(&request.messages),
    });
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
    }
    if !tools.is_empty() {
        body["tools"] = Value::Array(tools);
    }
    let answer = send_body(body, |body| {
        Ok(client()?
            .post(&url)
            .header("x-api-key", endpoint.api_key.clone().unwrap_or_default())
            .header("anthropic-version", ANTHROPIC_VERSION)
            .header("content-type", "application/json")
            .json(body))
    })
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
    if request.output.is_some() && output.is_none() {
        output = crate::service::json_object(&text);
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
        let content = if message.has_files() {
            let mut parts = Vec::new();
            if !text.is_empty() {
                parts.push(json!({ "type": "text", "text": text }));
            }
            for content in &message.content {
                if let AiContent::File {
                    media_type,
                    name,
                    data,
                } = content
                {
                    let url = format!("data:{media_type};base64,{data}");
                    parts.push(if content.is_image() {
                        json!({ "type": "image_url", "image_url": { "url": url } })
                    } else {
                        json!({
                            "type": "file",
                            "file": {
                                "filename": name.clone().unwrap_or_else(|| "document.pdf".to_owned()),
                                "file_data": url,
                            },
                        })
                    });
                }
            }
            Value::Array(parts)
        } else {
            json!(text)
        };
        let mut entry = json!({ "role": role(message.role), "content": content });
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
    let url = format!("{}/chat/completions", trimmed_base(endpoint));
    let answer = send_body(body, |body| {
        let mut http = client()?
            .post(&url)
            .header("content-type", "application/json")
            .json(body);
        if let Some(key) = endpoint.api_key.as_deref().filter(|key| !key.is_empty()) {
            http = http.bearer_auth(key);
        }
        Ok(http)
    })
    .await?;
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
    ctx: &Ctx<'_>,
    endpoint: &Endpoint,
    texts: &[String],
) -> Result<(Vec<Vec<f32>>, AiUsage), AppError> {
    if let Protocol::Plugin(_) = endpoint.protocol {
        let output = call_plugin(ctx, endpoint, "embed", json!({ "texts": texts })).await?;
        let vectors: Vec<Vec<f32>> = output
            .get("vectors")
            .cloned()
            .and_then(|vectors| serde_json::from_value(vectors).ok())
            .unwrap_or_default();
        if vectors.len() != texts.len() {
            return Err(unavailable(
                EMPTY_RESPONSE,
                "the AI provider returned fewer embeddings than texts",
            ));
        }
        return Ok((vectors, plugin_usage(&output)));
    }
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
    ctx: &Ctx<'_>,
    endpoint: &Endpoint,
    audio: &AiAudio,
) -> Result<(String, AiUsage), AppError> {
    if let Protocol::Plugin(_) = endpoint.protocol {
        use base64::Engine;
        let output = call_plugin(
            ctx,
            endpoint,
            "transcribe",
            json!({
                "audio": {
                    "base64": base64::engine::general_purpose::STANDARD.encode(&audio.bytes),
                    "mime_type": audio.mime_type,
                    "file_name": audio.file_name,
                    "language": audio.language,
                }
            }),
        )
        .await?;
        let text = output
            .get("text")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        return Ok((text, plugin_usage(&output)));
    }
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

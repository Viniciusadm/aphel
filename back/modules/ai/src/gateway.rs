use std::time::{Duration, Instant};

use async_trait::async_trait;
use rust_decimal::Decimal;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::config::AiSettings;
use crate::profiles::{self, AiModel, AiProfile, task_target, tier_target};
use crate::provider::{self, Endpoint};
use crate::service::{LIMIT_REACHED, USER_LIMIT_REACHED, actor_id, allow, error_code, today};
use crate::store::{self, NewCall};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{
    AiAudio, AiCallOptions, AiCapability, AiEmbeddings, AiGateway, AiOutcome, AiRequest,
    AiResponse, AiTask, AiTier, AiTranscript, AiUsage,
};

pub(crate) const NOT_CONFIGURED: &str = "ai_not_configured";
pub(crate) const TASK_DISABLED: &str = "ai_task_disabled";
pub(crate) const UNKNOWN_TASK: &str = "ai_unknown_task";
pub(crate) const INVALID_RESPONSE: &str = "ai_invalid_response";
const MILLION: i64 = 1_000_000;

pub(crate) struct Gateway;

pub(crate) struct Candidate {
    profile: AiProfile,
    model: AiModel,
}

impl Candidate {
    fn cost(&self, usage: &AiUsage) -> Option<Decimal> {
        let tokens = |count: Option<u32>, price: Option<Decimal>| {
            Some(Decimal::from(count?) * price? / Decimal::from(MILLION))
        };
        let parts = [
            tokens(usage.input_tokens, self.model.input_price),
            tokens(usage.output_tokens, self.model.output_price),
            usage
                .audio_seconds
                .zip(self.model.audio_minute_price)
                .map(|(seconds, price)| Decimal::from(seconds) * price / Decimal::from(60)),
        ];
        let known: Vec<Decimal> = parts.into_iter().flatten().collect();
        (!known.is_empty()).then(|| known.into_iter().sum::<Decimal>().round_dp(6))
    }
}

fn task_of(ctx: &Ctx<'_>, key: &str) -> Result<std::sync::Arc<AiTask>, AppError> {
    aphel_sdk::ai::tasks(ctx)
        .into_iter()
        .find(|task| task.key == key)
        .ok_or_else(|| {
            AppError::validation_code(UNKNOWN_TASK, format!("{key} is not a known AI task"))
        })
}

async fn candidates(
    ctx: &Ctx<'_>,
    options: &AiCallOptions,
    needs: &[AiCapability],
) -> Result<Vec<Candidate>, AppError> {
    let task = task_of(ctx, &options.task)?;
    let routes = profiles::routes(ctx).await?;
    let own = routes.get(&task_target(task.key));
    if own.is_some_and(|route| !route.enabled) {
        return Err(AppError::forbidden_code(
            TASK_DISABLED,
            format!("the AI task {} is turned off", task.key),
        ));
    }
    let tier = options.tier.unwrap_or(task.tier);
    let ids = match own.filter(|route| !route.model_ids.is_empty() && options.tier.is_none()) {
        Some(route) => route.model_ids.clone(),
        None => routes
            .get(&tier_target(tier))
            .map(|route| route.model_ids.clone())
            .unwrap_or_default(),
    };
    let profiles = profiles::list(ctx).await?;
    let found: Vec<Candidate> = ids
        .iter()
        .filter_map(|id| {
            profiles
                .iter()
                .filter(|profile| profile.is_active)
                .find_map(|profile| {
                    profile
                        .models
                        .iter()
                        .find(|model| model.id == *id)
                        .map(|model| Candidate {
                            profile: profile.clone(),
                            model: model.clone(),
                        })
                })
        })
        .filter(|candidate| needs.iter().all(|need| candidate.model.supports(*need)))
        .collect();
    if found.is_empty() {
        return Err(AppError::unavailable_code(
            NOT_CONFIGURED,
            format!(
                "no active AI model is routed for {} ({}); set it up in AI providers and routing",
                task.key,
                tier.as_str()
            ),
        ));
    }
    Ok(found)
}

async fn endpoint(ctx: &Ctx<'_>, candidate: &Candidate) -> Result<Endpoint, AppError> {
    Ok(Endpoint {
        protocol: candidate.profile.protocol,
        base_url: candidate.profile.base_url.clone(),
        api_key: profiles::api_key(ctx, candidate.profile.id).await?,
        model: candidate.model.model.clone(),
        json_schema: candidate.model.supports(AiCapability::Structured),
    })
}

async fn reserve(ctx: &Ctx<'_>, settings: &AiSettings) -> Result<(), AppError> {
    let user_id = actor_id(ctx.scope);
    if !ctx.scope.is_system()
        && !allow(
            &format!("user:{user_id}"),
            settings.user_hourly_limit,
            Duration::from_secs(3600),
        )
        .await?
    {
        return Err(AppError::too_many_requests_code(
            USER_LIMIT_REACHED,
            "you reached your hourly limit of AI requests, try again later",
        ));
    }
    if !store::reserve_call(ctx.pool(), today(ctx).await?, settings.daily_limit).await? {
        return Err(AppError::too_many_requests_code(
            LIMIT_REACHED,
            "the organization reached its daily limit of AI requests",
        ));
    }
    Ok(())
}

struct Attempt<'a> {
    options: &'a AiCallOptions,
    candidate: &'a Candidate,
    number: u8,
    started: Instant,
}

async fn record<T>(
    ctx: &Ctx<'_>,
    attempt: &Attempt<'_>,
    result: &Result<T, AppError>,
    usage: Option<&AiUsage>,
) -> Result<(Uuid, Option<Decimal>), AppError> {
    let id = Uuid::now_v7();
    let cost = usage.and_then(|usage| attempt.candidate.cost(usage));
    let record = attempt.options.record.as_ref();
    store::record_call(
        ctx.pool(),
        NewCall {
            id,
            user_id: Some(actor_id(ctx.scope)),
            task: &attempt.options.task,
            profile_id: Some(attempt.candidate.profile.id),
            provider: &attempt.candidate.profile.name,
            model: &attempt.candidate.model.model,
            status: if result.is_ok() { "success" } else { "error" },
            input_tokens: usage.and_then(|usage| usage.input_tokens),
            output_tokens: usage.and_then(|usage| usage.output_tokens),
            audio_seconds: usage.and_then(|usage| usage.audio_seconds),
            duration_ms: u32::try_from(attempt.started.elapsed().as_millis()).unwrap_or(u32::MAX),
            error_code: result.as_ref().err().map(error_code),
            record_type: record.map(|record| record.record_type.as_str()),
            record_id: record.map(|record| record.record_id.as_str()),
            correlation_id: attempt.options.correlation_id.as_deref(),
            attempt: attempt.number,
            cost_usd: cost,
        },
    )
    .await?;
    Ok((id, cost))
}

fn check_output(request: &AiRequest, response: &AiResponse) -> Result<(), AppError> {
    let Some(output) = &request.output else {
        return Ok(());
    };
    let Some(value) = &response.output else {
        return Err(AppError::unavailable_code(
            INVALID_RESPONSE,
            "the AI answer was not the expected JSON",
        ));
    };
    let validator = jsonschema::validator_for(&output.schema).map_err(|error| {
        AppError::Validation(format!(
            "the output schema is not valid JSON Schema: {error}"
        ))
    })?;
    if let Some(error) = validator.iter_errors(value).next() {
        return Err(AppError::unavailable_code(
            INVALID_RESPONSE,
            format!("the AI answer did not follow the expected format: {error}"),
        ));
    }
    Ok(())
}

fn needs_for(request: &AiRequest) -> Vec<AiCapability> {
    let mut needs = vec![AiCapability::Chat];
    if !request.tools.is_empty() {
        needs.push(AiCapability::Tools);
    }
    if request.messages.iter().any(|message| message.has_files()) {
        needs.push(AiCapability::Files);
    }
    needs
}

fn logged_request(request: &AiRequest) -> Value {
    let mut request = request.clone();
    for content in request
        .messages
        .iter_mut()
        .flat_map(|message| message.content.iter_mut())
    {
        if let aphel_sdk::ai::AiContent::File { data, .. } = content {
            *data = format!("[{} bytes not kept]", data.len() / 4 * 3);
        }
    }
    json!(request)
}

pub(crate) const UNSUPPORTED_FILE: &str = "ai_file_unsupported";
const MAX_FILE_BYTES: usize = 20 * 1024 * 1024;

fn check_files(request: &AiRequest) -> Result<(), AppError> {
    let mut total = 0usize;
    for content in request.messages.iter().flat_map(|message| &message.content) {
        if let aphel_sdk::ai::AiContent::File {
            media_type, data, ..
        } = content
        {
            if !aphel_sdk::ai::AI_FILE_TYPES.contains(&media_type.as_str()) {
                return Err(AppError::validation_code(
                    UNSUPPORTED_FILE,
                    format!(
                        "{media_type} files cannot be sent to AI; use PDF, PNG, JPEG, WebP or GIF"
                    ),
                ));
            }
            total += data.len() / 4 * 3;
        }
    }
    if total > MAX_FILE_BYTES {
        return Err(AppError::validation_code(
            UNSUPPORTED_FILE,
            "the files of one AI request must add up to at most 20 MB",
        ));
    }
    Ok(())
}

#[async_trait]
impl AiGateway for Gateway {
    async fn complete(
        &self,
        ctx: &Ctx<'_>,
        options: AiCallOptions,
        mut request: AiRequest,
    ) -> Result<AiOutcome, AppError> {
        let settings = AiSettings::load(ctx).await?;
        check_files(&request)?;
        let candidates = candidates(ctx, &options, &needs_for(&request)).await?;
        reserve(ctx, &settings).await?;
        crate::knowledge::compose::apply(ctx, &options, &mut request).await;
        let mut last_error = None;
        for (index, candidate) in candidates.iter().enumerate() {
            let attempt = Attempt {
                options: &options,
                candidate,
                number: u8::try_from(index + 1).unwrap_or(u8::MAX),
                started: Instant::now(),
            };
            let endpoint = endpoint(ctx, candidate).await?;
            let result = provider::complete(ctx, &endpoint, &request)
                .await
                .and_then(|response| check_output(&request, &response).map(|()| response));
            let (call_id, cost) = record(
                ctx,
                &attempt,
                &result,
                result.as_ref().ok().map(|response| &response.usage),
            )
            .await?;
            if settings.keep_prompts_days > 0 {
                store::config::save_payload(
                    ctx.pool(),
                    &call_id.to_string(),
                    &logged_request(&request),
                    result
                        .as_ref()
                        .ok()
                        .map(|response| json!(response))
                        .as_ref(),
                    settings.keep_prompts_days,
                )
                .await?;
            }
            match result {
                Ok(response) => {
                    return Ok(AiOutcome {
                        call_id: call_id.to_string(),
                        response,
                        provider: candidate.profile.name.clone(),
                        model: candidate.model.model.clone(),
                        cost_usd: cost.map(|cost| cost.normalize().to_string()),
                    });
                }
                Err(error)
                    if provider::is_retryable(&error) || error_code(&error) == INVALID_RESPONSE =>
                {
                    tracing::warn!(task = %options.task, model = %candidate.model.model, error = %error, "AI attempt failed, trying the next routed model");
                    last_error = Some(error);
                }
                Err(error) => return Err(error),
            }
        }
        Err(last_error
            .unwrap_or_else(|| AppError::unavailable_code(NOT_CONFIGURED, "no AI model answered")))
    }

    async fn embed(
        &self,
        ctx: &Ctx<'_>,
        options: AiCallOptions,
        texts: Vec<String>,
    ) -> Result<AiEmbeddings, AppError> {
        let options = AiCallOptions {
            tier: Some(options.tier.unwrap_or(AiTier::Embedding)),
            ..options
        };
        let settings = AiSettings::load(ctx).await?;
        let candidates = candidates(ctx, &options, &[AiCapability::Embeddings]).await?;
        reserve(ctx, &settings).await?;
        let mut last_error = None;
        for (index, candidate) in candidates.iter().enumerate() {
            let attempt = Attempt {
                options: &options,
                candidate,
                number: u8::try_from(index + 1).unwrap_or(u8::MAX),
                started: Instant::now(),
            };
            let result = provider::embed(ctx, &endpoint(ctx, candidate).await?, &texts).await;
            let (call_id, _) = record(
                ctx,
                &attempt,
                &result,
                result.as_ref().ok().map(|(_, usage)| usage),
            )
            .await?;
            match result {
                Ok((vectors, _)) => {
                    return Ok(AiEmbeddings {
                        call_id: call_id.to_string(),
                        vectors,
                        model: candidate.model.model.clone(),
                    });
                }
                Err(error) if provider::is_retryable(&error) => last_error = Some(error),
                Err(error) => return Err(error),
            }
        }
        Err(last_error
            .unwrap_or_else(|| AppError::unavailable_code(NOT_CONFIGURED, "no AI model answered")))
    }

    async fn transcribe(
        &self,
        ctx: &Ctx<'_>,
        options: AiCallOptions,
        audio: AiAudio,
    ) -> Result<AiTranscript, AppError> {
        let options = AiCallOptions {
            tier: Some(options.tier.unwrap_or(AiTier::Transcription)),
            ..options
        };
        let settings = AiSettings::load(ctx).await?;
        let candidates = candidates(ctx, &options, &[AiCapability::Transcription]).await?;
        reserve(ctx, &settings).await?;
        let mut last_error = None;
        for (index, candidate) in candidates.iter().enumerate() {
            let attempt = Attempt {
                options: &options,
                candidate,
                number: u8::try_from(index + 1).unwrap_or(u8::MAX),
                started: Instant::now(),
            };
            let result = provider::transcribe(ctx, &endpoint(ctx, candidate).await?, &audio)
                .await
                .and_then(|(text, usage)| {
                    if text.trim().is_empty() {
                        Err(AppError::unavailable_code(
                            provider::EMPTY_RESPONSE,
                            "the transcription came back empty",
                        ))
                    } else {
                        Ok((text, usage))
                    }
                });
            let (call_id, _) = record(
                ctx,
                &attempt,
                &result,
                result.as_ref().ok().map(|(_, usage)| usage),
            )
            .await?;
            match result {
                Ok((text, _)) => {
                    return Ok(AiTranscript {
                        call_id: call_id.to_string(),
                        text,
                        model: candidate.model.model.clone(),
                    });
                }
                Err(error) if provider::is_retryable(&error) => last_error = Some(error),
                Err(error) => return Err(error),
            }
        }
        Err(last_error
            .unwrap_or_else(|| AppError::unavailable_code(NOT_CONFIGURED, "no AI model answered")))
    }

    async fn is_routed(&self, ctx: &Ctx<'_>, task: &str) -> Result<bool, AppError> {
        let tier = task_of(ctx, task)?.tier;
        let needs = vec![tier.capability()];
        match candidates(ctx, &AiCallOptions::task(task), &needs).await {
            Ok(_) => Ok(true),
            Err(error) if matches!(error_code(&error), NOT_CONFIGURED | TASK_DISABLED) => Ok(false),
            Err(error) => Err(error),
        }
    }
}

pub(crate) async fn test_model(
    ctx: &Ctx<'_>,
    profile: &AiProfile,
    model: &AiModel,
) -> Result<String, AppError> {
    let endpoint = Endpoint {
        protocol: profile.protocol,
        base_url: profile.base_url.clone(),
        api_key: profiles::api_key(ctx, profile.id).await?,
        model: model.model.clone(),
        json_schema: model.supports(AiCapability::Structured),
    };
    let started = Instant::now();
    if model.supports(AiCapability::Chat) {
        provider::complete(
            ctx,
            &endpoint,
            &AiRequest::new(
                "This is a connection check. Answer with the single word ok.",
                vec![aphel_sdk::ai::AiMessage::user("ping")],
                16,
            ),
        )
        .await?;
    } else if model.supports(AiCapability::Embeddings) {
        provider::embed(ctx, &endpoint, &["ping".to_owned()]).await?;
    } else {
        return Ok(format!(
            "{} is saved; transcription is checked on the first audio",
            model.model
        ));
    }
    Ok(format!(
        "{} answered in {} ms",
        model.model,
        started.elapsed().as_millis()
    ))
}

pub(crate) fn json_value(response: &AiResponse) -> Option<Value> {
    response
        .output
        .clone()
        .or_else(|| crate::service::json_object(&response.text))
}

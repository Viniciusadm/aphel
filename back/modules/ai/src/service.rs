use std::collections::HashMap;
use std::str::FromStr;
use std::sync::{Arc, Mutex, OnceLock};
use std::time::Duration;

use chrono::{NaiveDate, Utc};
use chrono_tz::Tz;
use serde_json::Value;
use uuid::Uuid;

use crate::config::AiSettings;
use crate::gateway::Gateway;
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiCallOptions, AiGateway, AiOutcome, AiRequest};
use aphel_sdk::platform::api::rate_limit::{SlidingWindowLimiter, shared_hit};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::repositories::mysql_organization_profile::find_organization;

pub(crate) const LIMIT_REACHED: &str = "ai_limit_reached";
pub(crate) const USER_LIMIT_REACHED: &str = "ai_user_limit_reached";

pub(crate) struct OrganizationInfo {
    pub(crate) timezone: Tz,
    pub(crate) locale: String,
}

pub(crate) async fn organization(ctx: &Ctx<'_>) -> Result<OrganizationInfo, AppError> {
    let organization = find_organization(ctx.pool()).await?.ok_or_else(|| {
        AppError::not_found_code("organization_not_found", "organization not found")
    })?;
    Ok(OrganizationInfo {
        timezone: Tz::from_str(&organization.timezone).unwrap_or(chrono_tz::America::Sao_Paulo),
        locale: organization.locale,
    })
}

pub(crate) fn actor_id(scope: &AccessScope) -> Uuid {
    if scope.is_system() {
        return Uuid::nil();
    }
    Uuid::parse_str(scope.user_id().as_str()).unwrap_or_else(|_| Uuid::nil())
}

pub(crate) async fn allow(key: &str, limit: u32, window: Duration) -> Result<bool, AppError> {
    static LIMITERS: OnceLock<Mutex<HashMap<String, Arc<SlidingWindowLimiter>>>> = OnceLock::new();
    let limiter = {
        let mut limiters = LIMITERS
            .get_or_init(|| Mutex::new(HashMap::new()))
            .lock()
            .map_err(|_| AppError::Internal("rate limiter lock poisoned".to_owned()))?;
        limiters
            .entry(format!("{limit}:{}", window.as_secs()))
            .or_insert_with(|| Arc::new(SlidingWindowLimiter::new(limit, window)))
            .clone()
    };
    Ok(shared_hit("ai", key, limit, window, &limiter)
        .await?
        .allowed)
}

pub(crate) fn error_code(error: &AppError) -> &'static str {
    match error {
        AppError::Coded { code, .. }
        | AppError::CodedDetails { code, .. }
        | AppError::CodedFields { code, .. } => code,
        AppError::Configuration(_) => "configuration_error",
        AppError::Validation(_) | AppError::InvalidFields { .. } => "validation_error",
        AppError::RateLimited(_) => "rate_limited",
        _ => "internal_error",
    }
}

pub(crate) async fn today(ctx: &Ctx<'_>) -> Result<NaiveDate, AppError> {
    Ok(Utc::now()
        .with_timezone(&ctx.organization_timezone().await?)
        .date_naive())
}

pub(crate) struct AiSession {
    pub(crate) settings: AiSettings,
    pub(crate) organization: OrganizationInfo,
    task: &'static str,
}

impl AiSession {
    pub(crate) async fn open(ctx: &Ctx<'_>, task: &'static str) -> Result<Self, AppError> {
        Ok(Self {
            settings: AiSettings::load(ctx).await?,
            organization: organization(ctx).await?,
            task,
        })
    }

    pub(crate) fn today(&self) -> NaiveDate {
        Utc::now()
            .with_timezone(&self.organization.timezone)
            .date_naive()
    }

    pub(crate) fn language(&self) -> &'static str {
        language_name(&self.organization.locale)
    }

    pub(crate) async fn complete(
        &self,
        ctx: &Ctx<'_>,
        record: Option<(&str, &str)>,
        request: AiRequest,
    ) -> Result<AiOutcome, AppError> {
        let mut options = AiCallOptions::task(self.task);
        if let Some((record_type, record_id)) = record {
            options = options.about(record_type, record_id);
        }
        Gateway.complete(ctx, options, request).await
    }
}

pub(crate) fn language_name(locale: &str) -> &'static str {
    let locale = locale.to_ascii_lowercase();
    if locale.starts_with("pt") {
        "Brazilian Portuguese (pt-BR)"
    } else if locale.starts_with("es") {
        "Spanish"
    } else {
        "English"
    }
}

pub(crate) fn invalid_response(message: impl Into<String>) -> AppError {
    AppError::unavailable_code("ai_invalid_response", message)
}

pub(crate) fn json_object(text: &str) -> Option<Value> {
    let start = text.find('{')?;
    let end = text.rfind('}')?;
    if end < start {
        return None;
    }
    serde_json::from_str(&text[start..=end]).ok()
}

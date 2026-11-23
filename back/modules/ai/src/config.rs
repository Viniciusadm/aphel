use serde_json::Value;

use crate::KEY;
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::module::module_settings;

pub(crate) const SETTING_DAILY_LIMIT: &str = "daily_limit";
pub(crate) const SETTING_USER_HOURLY_LIMIT: &str = "user_hourly_limit";
pub(crate) const SETTING_SEND_PERSONAL_DATA: &str = "send_personal_data";
pub(crate) const SETTING_KEEP_PROMPTS_DAYS: &str = "keep_prompts_days";

pub(crate) const DEFAULT_DAILY_LIMIT: u32 = 200;
pub(crate) const DEFAULT_USER_HOURLY_LIMIT: u32 = 60;
pub(crate) const MAX_KEEP_PROMPTS_DAYS: u32 = 90;

pub(crate) const TASK_SUMMARY: &str = "ai.summary";
pub(crate) const TASK_NEXT_ACTIONS: &str = "ai.next_actions";
pub(crate) const TASK_COMPOSE: &str = "ai.compose";
pub(crate) const TASK_QUERY: &str = "ai.query";

#[derive(Debug, Clone)]
pub(crate) struct AiSettings {
    pub(crate) daily_limit: u32,
    pub(crate) user_hourly_limit: u32,
    pub(crate) send_personal_data: bool,
    pub(crate) keep_prompts_days: u32,
}

fn number(settings: &Value, key: &str, default: u32, min: f64) -> u32 {
    settings
        .get(key)
        .and_then(Value::as_f64)
        .filter(|value| *value >= min)
        .map(|value| value.min(f64::from(u32::MAX)) as u32)
        .unwrap_or(default)
}

impl AiSettings {
    pub(crate) fn from_value(settings: &Value) -> Self {
        Self {
            daily_limit: number(settings, SETTING_DAILY_LIMIT, DEFAULT_DAILY_LIMIT, 1.0),
            user_hourly_limit: number(
                settings,
                SETTING_USER_HOURLY_LIMIT,
                DEFAULT_USER_HOURLY_LIMIT,
                1.0,
            ),
            send_personal_data: settings
                .get(SETTING_SEND_PERSONAL_DATA)
                .and_then(Value::as_bool)
                .unwrap_or(true),
            keep_prompts_days: number(settings, SETTING_KEEP_PROMPTS_DAYS, 0, 0.0)
                .min(MAX_KEEP_PROMPTS_DAYS),
        }
    }

    pub(crate) async fn load(ctx: &Ctx<'_>) -> Result<Self, AppError> {
        Ok(Self::from_value(&module_settings(ctx.pool(), KEY).await?))
    }
}

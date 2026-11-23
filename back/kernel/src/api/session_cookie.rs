use axum::http::{HeaderMap, HeaderValue, header};
use chrono::{DateTime, Utc};

use crate::domain::Secret;
use crate::errors::AppError;

pub const SESSION_COOKIE: &str = "aphel_session";
pub const DEVICE_COOKIE: &str = "aphel_device";
const DEVICE_COOKIE_MAX_AGE_SECONDS: i64 = 400 * 24 * 60 * 60;

pub fn read(headers: &HeaderMap) -> Option<Secret> {
    read_named(headers, SESSION_COOKIE)
}

pub fn read_device(headers: &HeaderMap) -> Option<Secret> {
    read_named(headers, DEVICE_COOKIE)
}

fn read_named(headers: &HeaderMap, cookie: &str) -> Option<Secret> {
    headers
        .get_all(header::COOKIE)
        .iter()
        .filter_map(|value| value.to_str().ok())
        .flat_map(|value| value.split(';'))
        .filter_map(|pair| pair.trim().split_once('='))
        .find(|(name, value)| *name == cookie && !value.is_empty())
        .map(|(_, value)| Secret::new(value))
}

pub fn issue(
    token: &Secret,
    expires_at: DateTime<Utc>,
    now: DateTime<Utc>,
    secure: bool,
) -> Result<HeaderValue, AppError> {
    let max_age = (expires_at - now).num_seconds().max(0);
    build(SESSION_COOKIE, token.expose(), max_age, secure)
}

pub fn clear(secure: bool) -> Result<HeaderValue, AppError> {
    build(SESSION_COOKIE, "", 0, secure)
}

pub fn issue_device(
    token: &Secret,
    expires_at: Option<DateTime<Utc>>,
    now: DateTime<Utc>,
    secure: bool,
) -> Result<HeaderValue, AppError> {
    let max_age = expires_at.map_or(DEVICE_COOKIE_MAX_AGE_SECONDS, |expires_at| {
        (expires_at - now)
            .num_seconds()
            .clamp(0, DEVICE_COOKIE_MAX_AGE_SECONDS)
    });
    build(DEVICE_COOKIE, token.expose(), max_age, secure)
}

pub fn clear_device(secure: bool) -> Result<HeaderValue, AppError> {
    build(DEVICE_COOKIE, "", 0, secure)
}

fn build(cookie: &str, value: &str, max_age: i64, secure: bool) -> Result<HeaderValue, AppError> {
    let secure = if secure { "; Secure" } else { "" };
    HeaderValue::from_str(&format!(
        "{cookie}={value}; Path=/; HttpOnly; SameSite=Lax; Max-Age={max_age}{secure}"
    ))
    .map_err(|_| AppError::Internal("invalid session cookie".to_owned()))
}

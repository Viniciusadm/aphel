use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use serde_json::{Value, json};

use crate::KEY;
use crate::support::allow;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::RuntimeContribution;

pub(crate) const SOURCE_POINT: &str = "enrichment.source";
pub(crate) const CNPJ: &str = "cnpj";
pub(crate) const POSTAL_CODE: &str = "postal_code";

pub(crate) const NOT_FOUND: &str = "enrichment_not_found";
pub(crate) const SOURCE_RATE_LIMITED: &str = "enrichment_source_rate_limited";
pub(crate) const SOURCE_UNAVAILABLE: &str = "enrichment_source_unavailable";
pub(crate) const NO_SOURCE: &str = "enrichment_no_source";

const MINUTE: Duration = Duration::from_secs(60);
const DEFAULT_PRIORITY: i64 = 100;
const MAX_VALUE_CHARS: usize = 500;
const MAX_SOURCE_CHARS: usize = 32;

pub(crate) type LookupData = BTreeMap<String, String>;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Fetched {
    pub(crate) source: String,
    pub(crate) data: LookupData,
}

struct Source {
    contribution: Arc<RuntimeContribution>,
    priority: i64,
    max_per_minute: Option<u32>,
}

fn sources(ctx: &Ctx<'_>, identifier: &str) -> Vec<Source> {
    let mut sources: Vec<Source> = ctx
        .app()
        .runtime_contributions(SOURCE_POINT)
        .into_iter()
        .filter(|contribution| {
            contribution.data.get("identifier").and_then(Value::as_str) == Some(identifier)
        })
        .map(|contribution| Source {
            priority: contribution
                .data
                .get("priority")
                .and_then(Value::as_i64)
                .unwrap_or(DEFAULT_PRIORITY),
            max_per_minute: contribution
                .data
                .get("max_per_minute")
                .and_then(Value::as_u64)
                .and_then(|value| u32::try_from(value).ok())
                .filter(|value| *value > 0),
            contribution,
        })
        .collect();
    sources.sort_by(|left, right| {
        left.priority
            .cmp(&right.priority)
            .then_with(|| left.contribution.name.cmp(right.contribution.name))
    });
    sources
}

pub(crate) fn installed(ctx: &Ctx<'_>, identifier: &str) -> bool {
    !sources(ctx, identifier).is_empty()
}

fn not_found(identifier: &str) -> AppError {
    let message = match identifier {
        CNPJ => "CNPJ não encontrado na fonte de dados",
        POSTAL_CODE => "CEP não encontrado na fonte de dados",
        _ => "não encontrado na fonte de dados",
    };
    AppError::not_found_code(NOT_FOUND, message)
}

fn rate_limited() -> AppError {
    AppError::too_many_requests_code(
        SOURCE_RATE_LIMITED,
        "a fonte de dados limitou as consultas; tente novamente em alguns minutos",
    )
}

fn unavailable(message: impl Into<String>) -> AppError {
    AppError::unavailable_code(SOURCE_UNAVAILABLE, message)
}

fn clean_data(value: Option<&Value>) -> LookupData {
    value
        .and_then(Value::as_object)
        .into_iter()
        .flatten()
        .filter(|(key, _)| key.len() <= 64)
        .filter_map(|(key, value)| {
            let text = match value {
                Value::String(text) => text.trim().to_owned(),
                Value::Number(number) => number.to_string(),
                _ => return None,
            };
            (!text.is_empty()).then(|| (key.clone(), text.chars().take(MAX_VALUE_CHARS).collect()))
        })
        .collect()
}

async fn call(
    ctx: &Ctx<'_>,
    source: &Source,
    identifier: &str,
    value: &str,
) -> Result<Fetched, AppError> {
    if let Some(max) = source.max_per_minute
        && !allow(
            KEY,
            &format!("source:{}", source.contribution.name),
            max,
            MINUTE,
        )
        .await?
    {
        return Err(rate_limited());
    }
    let output = source
        .contribution
        .call(
            ctx,
            json!({ "op": "lookup", "identifier": identifier, "value": value }),
        )
        .await
        .map_err(|error| unavailable(format!("a fonte de dados falhou: {error}")))?;
    if let Some(error) = output.get("error") {
        let message = error
            .get("message")
            .and_then(Value::as_str)
            .unwrap_or("a fonte de dados não está disponível")
            .chars()
            .take(300)
            .collect::<String>();
        return Err(match error.get("code").and_then(Value::as_str) {
            Some("not_found") => not_found(identifier),
            Some("rate_limited") => rate_limited(),
            _ => unavailable(message),
        });
    }
    let data = clean_data(output.get("data"));
    if data.is_empty() {
        return Err(not_found(identifier));
    }
    let source_name = output
        .get("source")
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|name| !name.is_empty())
        .unwrap_or(source.contribution.name);
    Ok(Fetched {
        source: source_name.chars().take(MAX_SOURCE_CHARS).collect(),
        data,
    })
}

fn code(error: &AppError) -> Option<&'static str> {
    match error {
        AppError::Coded { code, .. }
        | AppError::CodedDetails { code, .. }
        | AppError::CodedFields { code, .. } => Some(code),
        _ => None,
    }
}

pub(crate) async fn fetch(
    ctx: &Ctx<'_>,
    identifier: &str,
    value: &str,
) -> Result<Fetched, AppError> {
    let sources = sources(ctx, identifier);
    if sources.is_empty() {
        return Err(AppError::conflict_code(
            NO_SOURCE,
            "nenhuma fonte de dados instalada para esta consulta; instale um plugin de dados públicos",
        ));
    }
    let mut last_error: Option<AppError> = None;
    for source in &sources {
        match call(ctx, source, identifier, value).await {
            Ok(fetched) => return Ok(fetched),
            Err(error) => {
                let keep_previous = last_error
                    .as_ref()
                    .is_some_and(|previous| code(previous) == Some(NOT_FOUND));
                if !keep_previous {
                    last_error = Some(error);
                }
            }
        }
    }
    Err(last_error.unwrap_or_else(|| not_found(identifier)))
}

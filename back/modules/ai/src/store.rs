use chrono::{NaiveDate, NaiveDateTime, SecondsFormat, Utc};
use sqlx::mysql::MySqlRow;
use sqlx::{MySqlPool, QueryBuilder, Row};
use uuid::Uuid;

use crate::model::{AiCall, AiUsageTotals};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;

pub(crate) struct NewCall<'a> {
    pub(crate) id: Uuid,
    pub(crate) user_id: Option<Uuid>,
    pub(crate) task: &'a str,
    pub(crate) profile_id: Option<Uuid>,
    pub(crate) provider: &'a str,
    pub(crate) model: &'a str,
    pub(crate) status: &'a str,
    pub(crate) input_tokens: Option<u32>,
    pub(crate) output_tokens: Option<u32>,
    pub(crate) audio_seconds: Option<u32>,
    pub(crate) duration_ms: u32,
    pub(crate) error_code: Option<&'a str>,
    pub(crate) record_type: Option<&'a str>,
    pub(crate) record_id: Option<&'a str>,
    pub(crate) correlation_id: Option<&'a str>,
    pub(crate) attempt: u8,
    pub(crate) cost_usd: Option<rust_decimal::Decimal>,
}

pub(crate) struct CallFilter {
    pub(crate) task: Option<String>,
    pub(crate) status: Option<String>,
}

pub(crate) async fn reserve_call(
    pool: &MySqlPool,
    day: NaiveDate,
    limit: u32,
) -> Result<bool, AppError> {
    sqlx::query(
        "INSERT INTO ai_usage (day, calls) VALUES (?, 0) ON DUPLICATE KEY UPDATE calls = calls",
    )
    .bind(day)
    .execute(pool)
    .await?;
    let reserved = sqlx::query("UPDATE ai_usage SET calls = calls + 1 WHERE day = ? AND calls < ?")
        .bind(day)
        .bind(limit)
        .execute(pool)
        .await?;
    Ok(reserved.rows_affected() > 0)
}

pub(crate) async fn used_on(pool: &MySqlPool, day: NaiveDate) -> Result<u32, AppError> {
    let calls: Option<u32> = sqlx::query_scalar("SELECT calls FROM ai_usage WHERE day = ?")
        .bind(day)
        .fetch_optional(pool)
        .await?;
    Ok(calls.unwrap_or(0))
}

pub(crate) async fn record_call(pool: &MySqlPool, call: NewCall<'_>) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO ai_calls (id, user_id, task, profile_id, provider, model, status, \
         input_tokens, output_tokens, audio_seconds, duration_ms, error_code, record_type, record_id, \
         correlation_id, attempt, cost_usd) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(call.id.to_string())
    .bind(call.user_id.map(|id| id.to_string()))
    .bind(truncate(call.task, 100))
    .bind(call.profile_id.map(|id| id.to_string()))
    .bind(truncate(call.provider, 80))
    .bind(truncate(call.model, 120))
    .bind(call.status)
    .bind(call.input_tokens)
    .bind(call.output_tokens)
    .bind(call.audio_seconds)
    .bind(call.duration_ms)
    .bind(call.error_code)
    .bind(call.record_type.map(|value| truncate(value, 100)))
    .bind(call.record_id.map(|value| truncate(value, 36)))
    .bind(call.correlation_id.map(|value| truncate(value, 100)))
    .bind(call.attempt)
    .bind(call.cost_usd)
    .execute(pool)
    .await?;
    Ok(())
}

fn truncate(value: &str, max: usize) -> String {
    value.chars().take(max).collect()
}

fn timestamp(value: NaiveDateTime) -> String {
    value.and_utc().to_rfc3339_opts(SecondsFormat::Secs, true)
}

fn call_from_row(row: &MySqlRow) -> Result<AiCall, AppError> {
    Ok(AiCall {
        id: row.try_get("id")?,
        user_id: row.try_get("user_id")?,
        task: row.try_get("task")?,
        provider: row.try_get("provider")?,
        model: row.try_get("model")?,
        status: row.try_get("status")?,
        input_tokens: row.try_get("input_tokens")?,
        output_tokens: row.try_get("output_tokens")?,
        duration_ms: row.try_get("duration_ms")?,
        error_code: row.try_get("error_code")?,
        record_type: row.try_get("record_type")?,
        record_id: row.try_get("record_id")?,
        correlation_id: row.try_get("correlation_id")?,
        attempt: row.try_get("attempt")?,
        cost_usd: row
            .try_get::<Option<rust_decimal::Decimal>, _>("cost_usd")?
            .map(|cost| cost.normalize().to_string()),
        created_at: timestamp(row.try_get("created_at")?),
    })
}

fn push_filters(builder: &mut QueryBuilder<sqlx::MySql>, filter: &CallFilter) {
    builder.push(" WHERE 1 = 1");
    if let Some(task) = &filter.task {
        builder.push(" AND task = ");
        builder.push_bind(task.clone());
    }
    if let Some(status) = &filter.status {
        builder.push(" AND status = ");
        builder.push_bind(status.clone());
    }
}

pub(crate) async fn list_calls(
    pool: &MySqlPool,
    filter: &CallFilter,
    offset: u64,
    limit: u64,
) -> Result<(Vec<AiCall>, u64), AppError> {
    let mut count = QueryBuilder::new("SELECT COUNT(*) AS total FROM ai_calls");
    push_filters(&mut count, filter);
    let total: i64 = count.build().fetch_one(pool).await?.try_get("total")?;
    let mut select = QueryBuilder::new(
        "SELECT id, user_id, task, provider, model, status, input_tokens, output_tokens, \
         duration_ms, error_code, record_type, record_id, correlation_id, attempt, cost_usd, \
         created_at FROM ai_calls",
    );
    push_filters(&mut select, filter);
    select.push(" ORDER BY created_at DESC, id DESC LIMIT ");
    select.push_bind(limit);
    select.push(" OFFSET ");
    select.push_bind(offset);
    let rows = select.build().fetch_all(pool).await?;
    let calls = rows
        .iter()
        .map(call_from_row)
        .collect::<Result<_, AppError>>()?;
    Ok((calls, u64::try_from(total).unwrap_or(0)))
}

pub(crate) async fn totals_since(
    pool: &MySqlPool,
    since: NaiveDateTime,
) -> Result<AiUsageTotals, AppError> {
    let row = sqlx::query(
        "SELECT COUNT(*) AS calls, \
         CAST(COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END), 0) AS SIGNED) AS errors, \
         CAST(COALESCE(SUM(input_tokens), 0) AS SIGNED) AS input_tokens, \
         CAST(COALESCE(SUM(output_tokens), 0) AS SIGNED) AS output_tokens, \
         COALESCE(SUM(cost_usd), 0) AS cost_usd \
         FROM ai_calls WHERE created_at >= ?",
    )
    .bind(since)
    .fetch_one(pool)
    .await?;
    Ok(AiUsageTotals {
        calls: u64::try_from(row.try_get::<i64, _>("calls")?).unwrap_or(0),
        errors: u64::try_from(row.try_get::<i64, _>("errors")?).unwrap_or(0),
        input_tokens: u64::try_from(row.try_get::<i64, _>("input_tokens")?).unwrap_or(0),
        output_tokens: u64::try_from(row.try_get::<i64, _>("output_tokens")?).unwrap_or(0),
        cost_usd: row
            .try_get::<rust_decimal::Decimal, _>("cost_usd")?
            .normalize()
            .to_string(),
    })
}

pub(crate) fn thirty_days_ago() -> NaiveDateTime {
    (Utc::now() - chrono::Duration::days(30)).naive_utc()
}

pub(crate) async fn purge(tx: &mut Tx) -> Result<(), AppError> {
    for table in ["ai_call_payloads", "ai_calls", "ai_usage", "ai_embeddings"] {
        sqlx::query(sqlx::AssertSqlSafe(format!("DELETE FROM {table}")))
            .execute(&mut **tx)
            .await?;
    }
    Ok(())
}

pub(crate) mod config {
    use std::collections::HashMap;

    use chrono::NaiveDateTime;
    use rust_decimal::Decimal;
    use sqlx::mysql::MySqlRow;
    use sqlx::types::Json;
    use sqlx::{MySqlPool, Row};
    use uuid::Uuid;

    use crate::profiles::{AiModel, AiProfile, Route};
    use crate::provider::Protocol;
    use aphel_kernel::errors::AppError;
    use aphel_sdk::ai::AiCapability;
    use aphel_sdk::platform::database::transaction::Tx;
    use aphel_sdk::platform::infrastructure::repositories::mapper;

    fn profile_from(row: &MySqlRow) -> Result<AiProfile, AppError> {
        let protocol: String = row.try_get("protocol")?;
        Ok(AiProfile {
            id: mapper::parse_uuid(&row.try_get::<String, _>("id")?, "ai_profiles.id")?,
            name: row.try_get("name")?,
            protocol: Protocol::parse(&protocol)
                .ok_or_else(|| mapper::invalid_column("ai_profiles.protocol", &protocol))?,
            base_url: row.try_get("base_url")?,
            is_active: row.try_get("is_active")?,
            models: Vec::new(),
            key_configured: false,
            created_at: mapper::utc(row.try_get::<NaiveDateTime, _>("created_at")?),
            updated_at: mapper::utc(row.try_get::<NaiveDateTime, _>("updated_at")?),
        })
    }

    fn model_from(row: &MySqlRow) -> Result<(Uuid, AiModel), AppError> {
        let Json(capabilities): Json<Vec<String>> = row.try_get("capabilities")?;
        Ok((
            mapper::parse_uuid(
                &row.try_get::<String, _>("profile_id")?,
                "ai_models.profile_id",
            )?,
            AiModel {
                id: mapper::parse_uuid(&row.try_get::<String, _>("id")?, "ai_models.id")?,
                model: row.try_get("model")?,
                label: row.try_get("label")?,
                capabilities: capabilities
                    .iter()
                    .filter_map(|value| AiCapability::parse(value))
                    .collect(),
                input_price: row.try_get::<Option<Decimal>, _>("input_price")?,
                output_price: row.try_get::<Option<Decimal>, _>("output_price")?,
                audio_minute_price: row.try_get::<Option<Decimal>, _>("audio_minute_price")?,
            },
        ))
    }

    pub(crate) async fn profiles(pool: &MySqlPool) -> Result<Vec<AiProfile>, AppError> {
        let mut profiles = sqlx::query(
            "SELECT id, name, protocol, base_url, is_active, created_at, updated_at \
             FROM ai_profiles ORDER BY name, id",
        )
        .fetch_all(pool)
        .await?
        .iter()
        .map(profile_from)
        .collect::<Result<Vec<_>, _>>()?;
        let mut models: HashMap<Uuid, Vec<AiModel>> = HashMap::new();
        for row in sqlx::query(
            "SELECT id, profile_id, model, label, capabilities, input_price, output_price, \
             audio_minute_price FROM ai_models ORDER BY position, model",
        )
        .fetch_all(pool)
        .await?
        {
            let (profile, model) = model_from(&row)?;
            models.entry(profile).or_default().push(model);
        }
        for profile in &mut profiles {
            profile.models = models.remove(&profile.id).unwrap_or_default();
        }
        Ok(profiles)
    }

    pub(crate) async fn name_taken(
        pool: &MySqlPool,
        name: &str,
        except: Option<Uuid>,
    ) -> Result<bool, AppError> {
        let id: Option<String> = sqlx::query_scalar("SELECT id FROM ai_profiles WHERE name = ?")
            .bind(name)
            .fetch_optional(pool)
            .await?;
        Ok(id.is_some_and(|id| except.is_none_or(|except| except.to_string() != id)))
    }

    pub(crate) async fn save_profile(tx: &mut Tx, profile: &AiProfile) -> Result<(), AppError> {
        sqlx::query(
            "INSERT INTO ai_profiles (id, name, protocol, base_url, is_active, created_at, updated_at) \
             VALUES (?, ?, ?, ?, ?, ?, ?) \
             ON DUPLICATE KEY UPDATE name = VALUES(name), protocol = VALUES(protocol), \
               base_url = VALUES(base_url), is_active = VALUES(is_active), updated_at = VALUES(updated_at)",
        )
        .bind(profile.id.to_string())
        .bind(&profile.name)
        .bind(profile.protocol.as_str())
        .bind(&profile.base_url)
        .bind(profile.is_active)
        .bind(mapper::naive(profile.created_at))
        .bind(mapper::naive(profile.updated_at))
        .execute(&mut **tx)
        .await?;
        let keep: Vec<String> = profile
            .models
            .iter()
            .map(|model| model.id.to_string())
            .collect();
        let mut delete =
            sqlx::QueryBuilder::<sqlx::MySql>::new("DELETE FROM ai_models WHERE profile_id = ");
        delete.push_bind(profile.id.to_string());
        if !keep.is_empty() {
            delete.push(" AND id NOT IN (");
            let mut ids = delete.separated(", ");
            for id in &keep {
                ids.push_bind(id.clone());
            }
            delete.push(")");
        }
        delete.build().execute(&mut **tx).await?;
        for (position, model) in profile.models.iter().enumerate() {
            sqlx::query(
                "INSERT INTO ai_models (id, profile_id, model, label, capabilities, input_price, \
                 output_price, audio_minute_price, position) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) \
                 ON DUPLICATE KEY UPDATE model = VALUES(model), label = VALUES(label), \
                   capabilities = VALUES(capabilities), input_price = VALUES(input_price), \
                   output_price = VALUES(output_price), audio_minute_price = VALUES(audio_minute_price), \
                   position = VALUES(position)",
            )
            .bind(model.id.to_string())
            .bind(profile.id.to_string())
            .bind(&model.model)
            .bind(&model.label)
            .bind(Json(
                model
                    .capabilities
                    .iter()
                    .map(AiCapability::as_str)
                    .collect::<Vec<_>>(),
            ))
            .bind(model.input_price)
            .bind(model.output_price)
            .bind(model.audio_minute_price)
            .bind(i32::try_from(position).unwrap_or(i32::MAX))
            .execute(&mut **tx)
            .await?;
        }
        Ok(())
    }

    pub(crate) async fn delete_profile(tx: &mut Tx, id: Uuid) -> Result<(), AppError> {
        sqlx::query("DELETE FROM ai_profiles WHERE id = ?")
            .bind(id.to_string())
            .execute(&mut **tx)
            .await?;
        Ok(())
    }

    pub(crate) async fn routes(pool: &MySqlPool) -> Result<Vec<Route>, AppError> {
        sqlx::query("SELECT target, model_ids, enabled FROM ai_routes ORDER BY target")
            .fetch_all(pool)
            .await?
            .iter()
            .map(|row| {
                let Json(ids): Json<Vec<String>> = row.try_get("model_ids")?;
                Ok(Route {
                    target: row.try_get("target")?,
                    model_ids: ids
                        .iter()
                        .filter_map(|id| Uuid::parse_str(id).ok())
                        .collect(),
                    enabled: row.try_get("enabled")?,
                })
            })
            .collect()
    }

    pub(crate) async fn replace_routes(tx: &mut Tx, routes: &[Route]) -> Result<(), AppError> {
        sqlx::query("DELETE FROM ai_routes")
            .execute(&mut **tx)
            .await?;
        for route in routes {
            sqlx::query(
                "INSERT INTO ai_routes (target, model_ids, enabled, updated_at) \
                 VALUES (?, ?, ?, UTC_TIMESTAMP(6))",
            )
            .bind(&route.target)
            .bind(Json(
                route
                    .model_ids
                    .iter()
                    .map(Uuid::to_string)
                    .collect::<Vec<_>>(),
            ))
            .bind(route.enabled)
            .execute(&mut **tx)
            .await?;
        }
        Ok(())
    }

    pub(crate) async fn save_payload(
        pool: &MySqlPool,
        call_id: &str,
        request: &serde_json::Value,
        response: Option<&serde_json::Value>,
        keep_days: u32,
    ) -> Result<(), AppError> {
        sqlx::query(
            "INSERT INTO ai_call_payloads (call_id, request, response, expires_at) \
             VALUES (?, ?, ?, UTC_TIMESTAMP(6) + INTERVAL ? DAY)",
        )
        .bind(call_id)
        .bind(Json(request))
        .bind(response.map(Json))
        .bind(keep_days)
        .execute(pool)
        .await?;
        Ok(())
    }

    pub(crate) async fn prune_payloads(pool: &MySqlPool) -> Result<u64, AppError> {
        Ok(sqlx::query(
            "DELETE FROM ai_call_payloads WHERE expires_at < UTC_TIMESTAMP(6) LIMIT 5000",
        )
        .execute(pool)
        .await?
        .rows_affected())
    }
}

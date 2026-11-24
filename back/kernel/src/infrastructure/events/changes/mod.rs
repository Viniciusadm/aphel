mod feed;
mod stream;

pub use stream::change_stream;

pub use feed::{
    ChangeFeedConsumer, ChangesPruneHandler, changes_prune_schedule,
    current_seq as current_change_seq, page as change_page,
};

use chrono::NaiveDateTime;
use sqlx::types::Json;
use sqlx::{MySql, MySqlPool, QueryBuilder, Row};

use crate::application::shared::{ChangeFilter, NewChange, StoredChange};
use crate::errors::AppError;

pub async fn insert(pool: &MySqlPool, change: NewChange) -> Result<(), AppError> {
    sqlx::query(
        "INSERT IGNORE INTO record_changes (event_id, event_type, record_type, record_id, audience_user_id, fields, occurred_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(change.event_id)
    .bind(change.event_type)
    .bind(change.record_type)
    .bind(change.record_id)
    .bind(change.audience_user_id)
    .bind(Json(change.fields))
    .bind(change.occurred_at)
    .execute(pool)
    .await?;
    Ok(())
}

pub async fn prune(pool: &MySqlPool, retention_hours: i64) -> Result<u64, AppError> {
    let result = sqlx::query(
        "DELETE FROM record_changes WHERE created_at < UTC_TIMESTAMP(6) - INTERVAL ? HOUR LIMIT 10000",
    )
    .bind(retention_hours)
    .execute(pool)
    .await?;
    Ok(result.rows_affected())
}

fn push_filter(builder: &mut QueryBuilder<MySql>, filter: &ChangeFilter) {
    match &filter.audience {
        Some(user_id) => {
            builder
                .push(" AND (audience_user_id IS NULL OR audience_user_id = ")
                .push_bind(user_id.clone())
                .push(")");
        }
        None => {
            builder.push(" AND audience_user_id IS NULL");
        }
    }
    if filter.record_types.is_empty() && filter.event_prefixes.is_empty() {
        return;
    }
    builder.push(" AND (FALSE");
    if !filter.record_types.is_empty() {
        builder.push(" OR record_type IN (");
        let mut types = builder.separated(", ");
        for record_type in &filter.record_types {
            types.push_bind(record_type.clone());
        }
        builder.push(")");
    }
    for prefix in &filter.event_prefixes {
        builder.push(" OR event_type LIKE ").push_bind(format!(
            "{}%",
            prefix.replace('%', "\\%").replace('_', "\\_")
        ));
    }
    builder.push(")");
}

pub async fn oldest_seq(pool: &MySqlPool, filter: &ChangeFilter) -> Result<Option<u64>, AppError> {
    let mut builder = QueryBuilder::<MySql>::new("SELECT MIN(seq) FROM record_changes WHERE TRUE");
    push_filter(&mut builder, filter);
    Ok(builder
        .build_query_scalar::<Option<u64>>()
        .fetch_one(pool)
        .await?)
}

pub async fn latest_seq(pool: &MySqlPool) -> Result<u64, AppError> {
    Ok(
        sqlx::query_scalar::<_, Option<u64>>("SELECT MAX(seq) FROM record_changes")
            .fetch_one(pool)
            .await?
            .unwrap_or(0),
    )
}

pub async fn after(
    pool: &MySqlPool,
    filter: &ChangeFilter,
    since: u64,
    limit: u32,
) -> Result<Vec<StoredChange>, AppError> {
    let mut builder = QueryBuilder::<MySql>::new(
        "SELECT seq, event_type, record_type, record_id, fields, occurred_at FROM record_changes WHERE seq > ",
    );
    builder.push_bind(since);
    push_filter(&mut builder, filter);
    builder.push(" ORDER BY seq LIMIT ").push_bind(limit);
    let rows = builder.build().fetch_all(pool).await?;
    let mut changes = Vec::with_capacity(rows.len());
    for row in &rows {
        let Json(fields): Json<Vec<String>> = row.try_get("fields")?;
        let occurred_at: NaiveDateTime = row.try_get("occurred_at")?;
        changes.push(StoredChange {
            seq: row.try_get("seq")?,
            event_type: row.try_get("event_type")?,
            record_type: row.try_get("record_type")?,
            record_id: row.try_get("record_id")?,
            fields,
            occurred_at: occurred_at.and_utc(),
        });
    }
    Ok(changes)
}

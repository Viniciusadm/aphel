use aphel_kernel::application::fields::EntityDefinition;
use aphel_kernel::database::Db;
use aphel_kernel::database::transaction::Tx;
use aphel_kernel::domain::access::{AccessScope, RecordScopeFilter};
use aphel_kernel::infrastructure::query::compiler::push_record_scope;
use chrono::NaiveDateTime;
use sqlx::{MySql, QueryBuilder};
use uuid::Uuid;

use super::staged_table::StagedColumns;
use crate::AppError;

fn live(columns: &StagedColumns, alias: &str) -> String {
    columns.deleted.as_ref().map_or_else(
        || "TRUE".to_owned(),
        |column| format!("{alias}`{column}` IS NULL"),
    )
}

pub(crate) async fn stage_counts(
    pool: &Db,
    scope: &AccessScope,
    definition: &EntityDefinition,
    visibility: &RecordScopeFilter,
    columns: &StagedColumns,
    pipeline_id: Uuid,
) -> Result<Vec<(String, i64)>, AppError> {
    let mut query = QueryBuilder::<MySql>::new(format!(
        "SELECT r.`{stage}`, COUNT(*) FROM `{table}` r WHERE {live} AND r.`{pipeline}` = ",
        stage = columns.stage,
        table = columns.table,
        live = live(columns, "r."),
        pipeline = columns.pipeline,
    ));
    query.push_bind(pipeline_id.to_string());
    push_record_scope(&mut query, scope, definition, visibility);
    query.push(format!(" GROUP BY r.`{}`", columns.stage));
    Ok(query
        .build_query_as::<(String, i64)>()
        .fetch_all(pool)
        .await?)
}

pub(crate) async fn usage(
    pool: &Db,
    columns: &StagedColumns,
    by_pipeline: bool,
    id: Uuid,
) -> Result<(i64, u64), AppError> {
    let column = if by_pipeline {
        &columns.pipeline
    } else {
        &columns.stage
    };
    let sql = format!(
        "SELECT COUNT(*), CAST(COALESCE(SUM({live}), 0) AS UNSIGNED) FROM `{table}` WHERE `{column}` = ?",
        live = live(columns, ""),
        table = columns.table,
    );
    Ok(sqlx::query_as(sqlx::AssertSqlSafe(sql))
        .bind(id.to_string())
        .fetch_one(pool)
        .await?)
}

pub(crate) async fn location(
    pool: &Db,
    columns: &StagedColumns,
    id: Uuid,
) -> Result<Option<(Option<String>, Option<String>)>, AppError> {
    let sql = format!(
        "SELECT `{pipeline}`, `{stage}` FROM `{table}` WHERE id = ? AND {live}",
        pipeline = columns.pipeline,
        stage = columns.stage,
        table = columns.table,
        live = live(columns, ""),
    );
    Ok(sqlx::query_as(sqlx::AssertSqlSafe(sql))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?)
}

pub(crate) async fn lock_stage(
    tx: &mut Tx,
    columns: &StagedColumns,
    stage_id: Uuid,
) -> Result<Vec<(String, bool)>, AppError> {
    let deleted = columns.deleted.as_ref().map_or_else(
        || "FALSE".to_owned(),
        |column| format!("`{column}` IS NOT NULL"),
    );
    let sql = format!(
        "SELECT id, {deleted} FROM `{table}` WHERE `{stage}` = ? ORDER BY id FOR UPDATE",
        table = columns.table,
        stage = columns.stage,
    );
    Ok(sqlx::query_as(sqlx::AssertSqlSafe(sql))
        .bind(stage_id.to_string())
        .fetch_all(&mut **tx)
        .await?)
}

pub(crate) async fn move_stage(
    tx: &mut Tx,
    columns: &StagedColumns,
    from: Uuid,
    to: Uuid,
    pipeline_id: Uuid,
    at: NaiveDateTime,
) -> Result<(), AppError> {
    let entered = columns
        .entered_at
        .as_ref()
        .map(|column| format!(", `{column}` = ?"))
        .unwrap_or_default();
    let sql = format!(
        "UPDATE `{table}` SET `{stage}` = ?, `{pipeline}` = ?{entered}, updated_at = ? WHERE `{stage}` = ?",
        table = columns.table,
        stage = columns.stage,
        pipeline = columns.pipeline,
    );
    let mut query = sqlx::query(sqlx::AssertSqlSafe(sql))
        .bind(to.to_string())
        .bind(pipeline_id.to_string());
    if columns.entered_at.is_some() {
        query = query.bind(at);
    }
    query
        .bind(at)
        .bind(from.to_string())
        .execute(&mut **tx)
        .await?;
    Ok(())
}

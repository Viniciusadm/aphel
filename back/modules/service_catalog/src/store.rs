use sqlx::Row;
use sqlx::mysql::MySqlRow;
use uuid::Uuid;

use chrono::{DateTime, Utc};

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::repositories::mapper::{naive, parse_uuid};
use aphel_sdk::service_catalog::CatalogService;

macro_rules! select {
    () => {
        "SELECT id, name, description, team_id, default_priority, execution_mode, required_info, task_templates, \
         ai_instructions, customer_requestable, audience, archived_at IS NOT NULL AS archived FROM service_catalog_services "
    };
}

fn lines(text: Option<String>) -> Vec<String> {
    text.unwrap_or_default()
        .lines()
        .map(str::trim)
        .filter(|line| !line.is_empty())
        .map(str::to_owned)
        .collect()
}

fn service(row: &MySqlRow) -> Result<CatalogService, AppError> {
    let id: String = row.try_get("id")?;
    let team_id: Option<String> = row.try_get("team_id")?;
    let required_info: Option<String> = row.try_get("required_info")?;
    let task_templates: Option<String> = row.try_get("task_templates")?;
    Ok(CatalogService {
        id: parse_uuid(&id, "service_catalog_services.id")?,
        name: row.try_get("name")?,
        description: row.try_get("description")?,
        team_id: team_id
            .map(|team| parse_uuid(&team, "service_catalog_services.team_id"))
            .transpose()?,
        default_priority: row.try_get("default_priority")?,
        execution_mode: row.try_get("execution_mode")?,
        required_info: lines(required_info),
        tasks: lines(task_templates),
        ai_instructions: row.try_get("ai_instructions")?,
        customer_requestable: row.try_get("customer_requestable")?,
        audience: row.try_get("audience")?,
        archived: row.try_get("archived")?,
    })
}

pub(crate) async fn find(pool: &Db, id: Uuid) -> Result<Option<CatalogService>, AppError> {
    sqlx::query(concat!(select!(), "WHERE id = ?"))
        .bind(id.to_string())
        .fetch_optional(pool)
        .await?
        .as_ref()
        .map(service)
        .transpose()
}

pub(crate) async fn active(pool: &Db) -> Result<Vec<CatalogService>, AppError> {
    sqlx::query(concat!(
        select!(),
        "WHERE archived_at IS NULL ORDER BY name, id"
    ))
    .fetch_all(pool)
    .await?
    .iter()
    .map(service)
    .collect()
}

pub(crate) async fn all(pool: &Db) -> Result<Vec<CatalogService>, AppError> {
    sqlx::query(concat!(select!(), "ORDER BY created_at, id"))
        .fetch_all(pool)
        .await?
        .iter()
        .map(service)
        .collect()
}

fn required_info(service: &CatalogService) -> Option<String> {
    (!service.required_info.is_empty()).then(|| service.required_info.join("\n"))
}

fn task_templates(service: &CatalogService) -> Option<String> {
    (!service.tasks.is_empty()).then(|| service.tasks.join("\n"))
}

pub(crate) async fn insert(
    tx: &mut Tx,
    service: &CatalogService,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "INSERT INTO service_catalog_services (id, name, description, team_id, default_priority, \
         execution_mode, required_info, task_templates, ai_instructions, customer_requestable, audience, created_at, updated_at) \
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(service.id.to_string())
    .bind(&service.name)
    .bind(&service.description)
    .bind(service.team_id.map(|id| id.to_string()))
    .bind(&service.default_priority)
    .bind(&service.execution_mode)
    .bind(required_info(service))
    .bind(task_templates(service))
    .bind(&service.ai_instructions)
    .bind(service.customer_requestable)
    .bind(&service.audience)
    .bind(naive(at))
    .bind(naive(at))
    .execute(&mut **tx)
    .await?;
    Ok(())
}

pub(crate) async fn update(
    tx: &mut Tx,
    service: &CatalogService,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    sqlx::query(
        "UPDATE service_catalog_services SET name = ?, description = ?, team_id = ?, \
         default_priority = ?, execution_mode = ?, required_info = ?, task_templates = ?, ai_instructions = ?, \
         customer_requestable = ?, audience = ?, archived_at = NULL, updated_at = ? WHERE id = ?",
    )
    .bind(&service.name)
    .bind(&service.description)
    .bind(service.team_id.map(|id| id.to_string()))
    .bind(&service.default_priority)
    .bind(&service.execution_mode)
    .bind(required_info(service))
    .bind(task_templates(service))
    .bind(&service.ai_instructions)
    .bind(service.customer_requestable)
    .bind(&service.audience)
    .bind(naive(at))
    .bind(service.id.to_string())
    .execute(&mut **tx)
    .await?;
    Ok(())
}

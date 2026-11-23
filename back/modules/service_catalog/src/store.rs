use sqlx::Row;
use sqlx::mysql::MySqlRow;
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::infrastructure::repositories::mapper::parse_uuid;
use aphel_sdk::service_catalog::CatalogService;

macro_rules! select {
    () => {
        "SELECT id, name, description, team_id, default_priority, execution_mode, required_info, \
         ai_instructions, archived_at IS NOT NULL AS archived FROM service_catalog_services "
    };
}

fn service(row: &MySqlRow) -> Result<CatalogService, AppError> {
    let id: String = row.try_get("id")?;
    let team_id: Option<String> = row.try_get("team_id")?;
    let required_info: Option<String> = row.try_get("required_info")?;
    Ok(CatalogService {
        id: parse_uuid(&id, "service_catalog_services.id")?,
        name: row.try_get("name")?,
        description: row.try_get("description")?,
        team_id: team_id
            .map(|team| parse_uuid(&team, "service_catalog_services.team_id"))
            .transpose()?,
        default_priority: row.try_get("default_priority")?,
        execution_mode: row.try_get("execution_mode")?,
        required_info: required_info
            .unwrap_or_default()
            .lines()
            .map(str::trim)
            .filter(|line| !line.is_empty())
            .map(str::to_owned)
            .collect(),
        ai_instructions: row.try_get("ai_instructions")?,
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

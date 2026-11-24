use chrono::{DateTime, Utc};
use serde_json::Value;
use sqlx::MySqlPool;
use sqlx::types::Json;
use uuid::Uuid;

use aphel_kernel::context::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::repositories::mapper::naive;

#[derive(Clone)]
pub(crate) struct LayoutStore {
    pool: MySqlPool,
}

impl LayoutStore {
    pub(crate) fn new(pool: MySqlPool) -> Self {
        Self { pool }
    }

    pub(crate) fn of(ctx: &Ctx<'_>) -> Self {
        Self::new(ctx.pool().clone())
    }

    pub(crate) async fn find(&self, scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let layout: Option<Json<Value>> =
            sqlx::query_scalar("SELECT layout FROM dashboard_layouts WHERE user_id = ?")
                .bind(scope.user_id().as_str())
                .fetch_optional(&self.pool)
                .await?;
        Ok(layout.map(|Json(value)| value))
    }

    pub(crate) async fn save(
        &self,
        scope: &AccessScope,
        layout: &Value,
        at: DateTime<Utc>,
    ) -> Result<(), AppError> {
        sqlx::query(
            "INSERT INTO dashboard_layouts (id, user_id, layout, created_at, updated_at) \
             VALUES (?, ?, ?, ?, ?) \
             ON DUPLICATE KEY UPDATE layout = ?, updated_at = ?",
        )
        .bind(Uuid::now_v7().to_string())
        .bind(scope.user_id().as_str())
        .bind(Json(layout))
        .bind(naive(at))
        .bind(naive(at))
        .bind(Json(layout))
        .bind(naive(at))
        .execute(&self.pool)
        .await?;
        Ok(())
    }

    pub(crate) async fn delete(&self, scope: &AccessScope) -> Result<(), AppError> {
        sqlx::query("DELETE FROM dashboard_layouts WHERE user_id = ?")
            .bind(scope.user_id().as_str())
            .execute(&self.pool)
            .await?;
        Ok(())
    }

    pub(crate) async fn find_default(&self) -> Result<Option<Value>, AppError> {
        let layout: Option<Json<Value>> =
            sqlx::query_scalar("SELECT layout FROM dashboard_default_layouts")
                .fetch_optional(&self.pool)
                .await?;
        Ok(layout.map(|Json(value)| value))
    }

    pub(crate) async fn save_default(
        &self,
        tx: &mut Tx,
        layout: &Value,
        at: DateTime<Utc>,
    ) -> Result<(), AppError> {
        sqlx::query(
            "INSERT INTO dashboard_default_layouts (id, layout, created_at, updated_at) \
             VALUES (1, ?, ?, ?) \
             ON DUPLICATE KEY UPDATE layout = ?, updated_at = ?",
        )
        .bind(Json(layout))
        .bind(naive(at))
        .bind(naive(at))
        .bind(Json(layout))
        .bind(naive(at))
        .execute(&mut **tx)
        .await?;
        Ok(())
    }
}

#[derive(Debug, Clone)]
pub(crate) struct StoredBoard {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) team_id: Option<Uuid>,
    pub(crate) period: Value,
    pub(crate) pages: Value,
    pub(crate) rotation_seconds: u16,
    pub(crate) refresh_seconds: u16,
    pub(crate) devices: Vec<Uuid>,
    pub(crate) updated_at: DateTime<Utc>,
}

pub(crate) enum BoardWriteError {
    NameTaken,
    UnknownReference,
    Other(AppError),
}

impl From<sqlx::Error> for BoardWriteError {
    fn from(error: sqlx::Error) -> Self {
        match &error {
            sqlx::Error::Database(database) if database.is_unique_violation() => Self::NameTaken,
            sqlx::Error::Database(database) if database.is_foreign_key_violation() => {
                Self::UnknownReference
            }
            _ => Self::Other(error.into()),
        }
    }
}

fn parse_uuid(value: &str) -> Option<Uuid> {
    Uuid::parse_str(value).ok()
}

async fn board_devices(pool: &MySqlPool, ids: &[Uuid]) -> Result<Vec<(Uuid, Uuid)>, AppError> {
    if ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut query = sqlx::QueryBuilder::<sqlx::MySql>::new(
        "SELECT board_id, device_id FROM dashboard_board_devices WHERE board_id IN (",
    );
    let mut separated = query.separated(", ");
    for id in ids {
        separated.push_bind(id.to_string());
    }
    query.push(")");
    let rows: Vec<(String, String)> = query.build_query_as().fetch_all(pool).await?;
    Ok(rows
        .into_iter()
        .filter_map(|(board, device)| Some((parse_uuid(&board)?, parse_uuid(&device)?)))
        .collect())
}

type BoardRow = (
    String,
    String,
    Option<String>,
    Json<Value>,
    Json<Value>,
    u16,
    u16,
    chrono::NaiveDateTime,
);

async fn boards_where(
    pool: &MySqlPool,
    condition: &str,
    bind: Option<String>,
) -> Result<Vec<StoredBoard>, AppError> {
    let statement = format!(
        "SELECT b.id, b.name, b.team_id, b.period, b.pages, b.rotation_seconds, b.refresh_seconds, \
         b.updated_at FROM dashboard_boards b {condition} ORDER BY b.name"
    );
    let mut query = sqlx::query_as::<_, BoardRow>(sqlx::AssertSqlSafe(statement));
    if let Some(bind) = bind {
        query = query.bind(bind);
    }
    let rows = query.fetch_all(pool).await?;
    let ids: Vec<Uuid> = rows.iter().filter_map(|row| parse_uuid(&row.0)).collect();
    let devices = board_devices(pool, &ids).await?;
    Ok(rows
        .into_iter()
        .filter_map(
            |(id, name, team_id, Json(period), Json(pages), rotation, refresh, updated)| {
                let id = parse_uuid(&id)?;
                Some(StoredBoard {
                    id,
                    name,
                    team_id: team_id.as_deref().and_then(parse_uuid),
                    period,
                    pages,
                    rotation_seconds: rotation,
                    refresh_seconds: refresh,
                    devices: devices
                        .iter()
                        .filter(|(board, _)| *board == id)
                        .map(|(_, device)| *device)
                        .collect(),
                    updated_at: updated.and_utc(),
                })
            },
        )
        .collect())
}

pub(crate) async fn list_boards(pool: &MySqlPool) -> Result<Vec<StoredBoard>, AppError> {
    boards_where(pool, "", None).await
}

pub(crate) async fn device_boards(
    pool: &MySqlPool,
    device_id: &str,
) -> Result<Vec<StoredBoard>, AppError> {
    boards_where(
        pool,
        "JOIN dashboard_board_devices d ON d.board_id = b.id WHERE d.device_id = ?",
        Some(device_id.to_owned()),
    )
    .await
}

pub(crate) async fn find_board(
    pool: &MySqlPool,
    id: Uuid,
) -> Result<Option<StoredBoard>, AppError> {
    Ok(boards_where(pool, "WHERE b.id = ?", Some(id.to_string()))
        .await?
        .into_iter()
        .next())
}

pub(crate) async fn save_board(
    tx: &mut Tx,
    board: &StoredBoard,
    created_by: Option<&str>,
) -> Result<(), BoardWriteError> {
    sqlx::query(
        "INSERT INTO dashboard_boards (id, name, team_id, period, pages, rotation_seconds, \
         refresh_seconds, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) \
         ON DUPLICATE KEY UPDATE name = VALUES(name), team_id = VALUES(team_id), period = VALUES(period), \
         pages = VALUES(pages), rotation_seconds = VALUES(rotation_seconds), \
         refresh_seconds = VALUES(refresh_seconds), updated_at = VALUES(updated_at)",
    )
    .bind(board.id.to_string())
    .bind(&board.name)
    .bind(board.team_id.map(|id| id.to_string()))
    .bind(Json(&board.period))
    .bind(Json(&board.pages))
    .bind(board.rotation_seconds)
    .bind(board.refresh_seconds)
    .bind(created_by)
    .bind(naive(board.updated_at))
    .bind(naive(board.updated_at))
    .execute(&mut **tx)
    .await?;
    sqlx::query("DELETE FROM dashboard_board_devices WHERE board_id = ?")
        .bind(board.id.to_string())
        .execute(&mut **tx)
        .await?;
    for device in &board.devices {
        sqlx::query("INSERT INTO dashboard_board_devices (board_id, device_id) VALUES (?, ?)")
            .bind(board.id.to_string())
            .bind(device.to_string())
            .execute(&mut **tx)
            .await?;
    }
    Ok(())
}

pub(crate) async fn delete_board(tx: &mut Tx, id: Uuid) -> Result<bool, AppError> {
    Ok(sqlx::query("DELETE FROM dashboard_boards WHERE id = ?")
        .bind(id.to_string())
        .execute(&mut **tx)
        .await?
        .rows_affected()
        > 0)
}

use chrono::{DateTime, Utc};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::transaction::Tx;

pub(crate) async fn next_number(tx: &mut Tx) -> Result<u64, AppError> {
    sqlx::query(
        "UPDATE ticket_sequence SET next_number = LAST_INSERT_ID(next_number + 1) WHERE id = 1",
    )
    .execute(&mut **tx)
    .await?;
    let next: u64 = sqlx::query_scalar("SELECT LAST_INSERT_ID()")
        .fetch_one(&mut **tx)
        .await?;
    Ok(next - 1)
}

pub(crate) async fn root_of(tx: &mut Tx, id: Uuid) -> Result<Option<Option<String>>, AppError> {
    Ok(
        sqlx::query_scalar("SELECT root_id FROM tickets WHERE id = ? AND deleted_at IS NULL")
            .bind(id.to_string())
            .fetch_optional(&mut **tx)
            .await?,
    )
}

pub(crate) async fn team_of(tx: &mut Tx, id: Uuid) -> Result<Option<String>, AppError> {
    Ok(
        sqlx::query_scalar::<_, Option<String>>("SELECT team_id FROM tickets WHERE id = ?")
            .bind(id.to_string())
            .fetch_optional(&mut **tx)
            .await?
            .flatten(),
    )
}

pub(crate) async fn kind_of(tx: &mut Tx, id: Uuid) -> Result<Option<String>, AppError> {
    Ok(sqlx::query_scalar("SELECT kind FROM tickets WHERE id = ?")
        .bind(id.to_string())
        .fetch_optional(&mut **tx)
        .await?)
}

pub(crate) async fn party_of(
    tx: &mut Tx,
    id: Uuid,
) -> Result<(Option<String>, Option<String>), AppError> {
    Ok(
        sqlx::query_as("SELECT organization_id, requester_id FROM tickets WHERE id = ?")
            .bind(id.to_string())
            .fetch_optional(&mut **tx)
            .await?
            .unwrap_or_default(),
    )
}

pub(crate) async fn organization_of(tx: &mut Tx, id: Uuid) -> Result<Option<String>, AppError> {
    Ok(
        sqlx::query_scalar::<_, Option<String>>("SELECT organization_id FROM tickets WHERE id = ?")
            .bind(id.to_string())
            .fetch_optional(&mut **tx)
            .await?
            .flatten(),
    )
}

pub(crate) enum StageMark {
    Resolved,
    Closed,
    Reopened,
}

pub(crate) async fn mark_stage(
    tx: &mut Tx,
    id: Uuid,
    mark: StageMark,
    at: DateTime<Utc>,
) -> Result<(), AppError> {
    let sql = match mark {
        StageMark::Resolved => {
            "UPDATE tickets SET resolved_at = COALESCE(resolved_at, ?), closed_at = NULL WHERE id = ?"
        }
        StageMark::Closed => "UPDATE tickets SET closed_at = COALESCE(closed_at, ?) WHERE id = ?",
        StageMark::Reopened => {
            "UPDATE tickets SET resolved_at = NULL, closed_at = NULL, \
             reopened_count = reopened_count + 1 WHERE id = ? AND ? IS NOT NULL"
        }
    };
    let query = sqlx::query(sql);
    let query = match mark {
        StageMark::Reopened => query.bind(id.to_string()).bind(at.naive_utc()),
        _ => query.bind(at.naive_utc()).bind(id.to_string()),
    };
    query.execute(&mut **tx).await?;
    Ok(())
}

pub(crate) async fn find_by_number(
    pool: &aphel_sdk::platform::database::Db,
    number: u64,
) -> Result<Option<Uuid>, AppError> {
    let id: Option<String> =
        sqlx::query_scalar("SELECT id FROM tickets WHERE number = ? AND deleted_at IS NULL")
            .bind(number)
            .fetch_optional(pool)
            .await?;
    Ok(id.and_then(|id| Uuid::parse_str(&id).ok()))
}

pub(crate) async fn resolved_at(
    pool: &aphel_sdk::platform::database::Db,
    id: Uuid,
) -> Result<Option<DateTime<Utc>>, AppError> {
    let at: Option<Option<chrono::NaiveDateTime>> =
        sqlx::query_scalar("SELECT resolved_at FROM tickets WHERE id = ? AND deleted_at IS NULL")
            .bind(id.to_string())
            .fetch_optional(pool)
            .await?;
    Ok(at.flatten().map(|at| at.and_utc()))
}

pub(crate) async fn mark_first_response(
    tx: &mut Tx,
    id: Uuid,
    at: DateTime<Utc>,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "UPDATE tickets SET first_response_at = ? WHERE id = ? AND first_response_at IS NULL",
    )
    .bind(at.naive_utc())
    .bind(id.to_string())
    .execute(&mut **tx)
    .await?
    .rows_affected()
        > 0)
}

#[derive(Debug, Clone)]
pub(crate) struct BoardRow {
    pub(crate) id: Uuid,
    pub(crate) number: u64,
    pub(crate) team_id: Option<Uuid>,
    pub(crate) owner_id: Option<Uuid>,
    pub(crate) service_id: Option<Uuid>,
    pub(crate) stage_id: Option<Uuid>,
    pub(crate) priority: Option<String>,
    pub(crate) subject: String,
    pub(crate) channel: String,
    pub(crate) organization_id: Option<Uuid>,
    pub(crate) kind: String,
    pub(crate) created_at: DateTime<Utc>,
}

fn id_list(builder: &mut sqlx::QueryBuilder<sqlx::MySql>, ids: &[Uuid]) {
    let mut separated = builder.separated(", ");
    for id in ids {
        separated.push_bind(id.to_string());
    }
}

pub(crate) async fn board_rows(
    pool: &aphel_sdk::platform::database::Db,
    ids: &[Uuid],
) -> Result<Vec<BoardRow>, AppError> {
    if ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut builder = sqlx::QueryBuilder::<sqlx::MySql>::new(
        "SELECT id, number, team_id, owner_id, service_id, stage_id, priority, subject, channel, organization_id, kind, created_at \
         FROM tickets WHERE deleted_at IS NULL AND id IN (",
    );
    id_list(&mut builder, ids);
    builder.push(")");
    type Row = (
        String,
        u64,
        Option<String>,
        Option<String>,
        Option<String>,
        Option<String>,
        Option<String>,
        String,
        String,
        Option<String>,
        String,
        chrono::NaiveDateTime,
    );
    let parse = |value: Option<String>| value.and_then(|value| Uuid::parse_str(&value).ok());
    Ok(builder
        .build_query_as::<Row>()
        .fetch_all(pool)
        .await?
        .into_iter()
        .filter_map(
            |(
                id,
                number,
                team,
                owner,
                service,
                stage,
                priority,
                subject,
                channel,
                organization,
                kind,
                created,
            )| {
                Some(BoardRow {
                    id: Uuid::parse_str(&id).ok()?,
                    number,
                    team_id: parse(team),
                    owner_id: parse(owner),
                    service_id: parse(service),
                    stage_id: parse(stage),
                    priority,
                    subject,
                    channel,
                    organization_id: parse(organization),
                    kind,
                    created_at: created.and_utc(),
                })
            },
        )
        .collect())
}

pub(crate) async fn open_children(
    pool: &aphel_sdk::platform::database::Db,
    parents: &[Uuid],
) -> Result<Vec<(Uuid, u64)>, AppError> {
    if parents.is_empty() {
        return Ok(Vec::new());
    }
    let mut builder = sqlx::QueryBuilder::<sqlx::MySql>::new(
        "SELECT parent_id, COUNT(*) FROM tickets WHERE deleted_at IS NULL AND resolved_at IS NULL \
         AND closed_at IS NULL AND parent_id IN (",
    );
    id_list(&mut builder, parents);
    builder.push(") GROUP BY parent_id");
    Ok(builder
        .build_query_as::<(String, i64)>()
        .fetch_all(pool)
        .await?
        .into_iter()
        .filter_map(|(id, count)| Some((Uuid::parse_str(&id).ok()?, u64::try_from(count).ok()?)))
        .collect())
}

pub(crate) struct ServiceTaskLink {
    pub(crate) service_id: Uuid,
    pub(crate) task_id: Option<Uuid>,
    pub(crate) ai_can_complete: bool,
}

pub(crate) async fn service_task_links(
    pool: &aphel_sdk::platform::database::Db,
    ticket_id: Uuid,
) -> Result<Vec<ServiceTaskLink>, AppError> {
    use sqlx::Row;
    let rows = sqlx::query(
        "SELECT service_id, task_id, ai_can_complete FROM ticket_service_tasks \
         WHERE ticket_id = ? ORDER BY created_at, template_key",
    )
    .bind(ticket_id.to_string())
    .fetch_all(pool)
    .await?;
    rows.iter()
        .map(|row| {
            let service: String = row.try_get("service_id")?;
            let task: Option<String> = row.try_get("task_id")?;
            Ok(ServiceTaskLink {
                service_id: Uuid::parse_str(&service)
                    .map_err(|error| AppError::Internal(error.to_string()))?,
                task_id: task.and_then(|id| Uuid::parse_str(&id).ok()),
                ai_can_complete: row.try_get("ai_can_complete")?,
            })
        })
        .collect()
}

pub(crate) async fn reserve_service_task(
    pool: &aphel_sdk::platform::database::Db,
    ticket_id: Uuid,
    service_id: Uuid,
    template_key: &str,
    ai_can_complete: bool,
) -> Result<bool, AppError> {
    Ok(sqlx::query(
        "INSERT IGNORE INTO ticket_service_tasks (ticket_id, service_id, template_key, ai_can_complete) \
         VALUES (?, ?, ?, ?)",
    )
    .bind(ticket_id.to_string())
    .bind(service_id.to_string())
    .bind(template_key)
    .bind(ai_can_complete)
    .execute(pool)
    .await?
    .rows_affected()
        > 0)
}

pub(crate) async fn attach_service_task(
    pool: &aphel_sdk::platform::database::Db,
    ticket_id: Uuid,
    service_id: Uuid,
    template_key: &str,
    task_id: Option<Uuid>,
) -> Result<(), AppError> {
    let query = match task_id {
        Some(task_id) => sqlx::query(
            "UPDATE ticket_service_tasks SET task_id = ? \
             WHERE ticket_id = ? AND service_id = ? AND template_key = ?",
        )
        .bind(task_id.to_string()),
        None => sqlx::query(
            "DELETE FROM ticket_service_tasks WHERE ticket_id = ? AND service_id = ? AND template_key = ?",
        ),
    };
    query
        .bind(ticket_id.to_string())
        .bind(service_id.to_string())
        .bind(template_key)
        .execute(pool)
        .await?;
    Ok(())
}

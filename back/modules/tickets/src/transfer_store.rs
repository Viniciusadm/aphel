use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::database::Db;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct TicketTransfer {
    pub transfer_id: String,
    pub ticket_id: Uuid,
    pub previous_team_id: Option<String>,
    pub previous_owner_id: Option<String>,
    pub team_id: Option<String>,
    pub undone: bool,
}

pub(crate) async fn record(pool: &Db, transfer: &TicketTransfer) -> Result<(), AppError> {
    sqlx::query(
        "INSERT IGNORE INTO ticket_transfers (transfer_id, ticket_id, previous_team_id, previous_owner_id, team_id, undone) \
         VALUES (?, ?, ?, ?, ?, ?)",
    )
    .bind(&transfer.transfer_id)
    .bind(transfer.ticket_id.to_string())
    .bind(&transfer.previous_team_id)
    .bind(&transfer.previous_owner_id)
    .bind(&transfer.team_id)
    .bind(transfer.undone)
    .execute(pool)
    .await?;
    Ok(())
}

pub(crate) async fn find(
    pool: &Db,
    transfer_id: &str,
    ticket_id: Uuid,
) -> Result<Option<TicketTransfer>, AppError> {
    let row = sqlx::query_as::<_, (Option<String>, Option<String>, Option<String>, bool)>(
        "SELECT previous_team_id, previous_owner_id, team_id, undone FROM ticket_transfers \
         WHERE transfer_id = ? AND ticket_id = ?",
    )
    .bind(transfer_id)
    .bind(ticket_id.to_string())
    .fetch_optional(pool)
    .await?;
    Ok(row.map(
        |(previous_team_id, previous_owner_id, team_id, undone)| TicketTransfer {
            transfer_id: transfer_id.to_owned(),
            ticket_id,
            previous_team_id,
            previous_owner_id,
            team_id,
            undone,
        },
    ))
}

pub(crate) async fn mark_undone(
    pool: &Db,
    transfer_id: &str,
    ticket_id: Uuid,
) -> Result<(), AppError> {
    sqlx::query("UPDATE ticket_transfers SET undone = 1 WHERE transfer_id = ? AND ticket_id = ?")
        .bind(transfer_id)
        .bind(ticket_id.to_string())
        .execute(pool)
        .await?;
    Ok(())
}

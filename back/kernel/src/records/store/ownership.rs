use crate::database::transaction::Tx;
use crate::domain::{TeamId, UserId};
use crate::errors::AppError;
use sqlx::{MySql, QueryBuilder};

pub(crate) async fn belongs_to_any_team(
    tx: &mut Tx,
    user_id: &UserId,
    team_ids: &[TeamId],
) -> Result<bool, AppError> {
    if team_ids.is_empty() {
        return Ok(false);
    }
    let mut builder =
        QueryBuilder::<MySql>::new("SELECT EXISTS(SELECT 1 FROM team_memberships WHERE user_id = ");
    builder
        .push_bind(user_id.as_str())
        .push(" AND team_id IN (");
    let mut separated = builder.separated(", ");
    for team_id in team_ids {
        separated.push_bind(team_id.as_str());
    }
    builder.push("))");
    Ok(builder.build_query_scalar().fetch_one(&mut **tx).await?)
}

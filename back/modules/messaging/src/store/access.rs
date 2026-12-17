use std::collections::HashMap;

use async_trait::async_trait;
use sqlx::{AssertSqlSafe, MySql, MySqlPool, QueryBuilder};
use uuid::Uuid;

use crate::access::Reach;
use aphel_kernel::domain::{TeamId, UserId};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::shared::RecordRef;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::points::RecordTeamAccess;
use aphel_sdk::timeline::{TimelineEntry, TimelineEventExtension, TimelineRequest};

fn ids(values: Vec<String>) -> Vec<Uuid> {
    values
        .iter()
        .filter_map(|id| Uuid::parse_str(id).ok())
        .collect()
}

pub(crate) async fn teams_by_channel(
    pool: &MySqlPool,
) -> Result<HashMap<Uuid, Vec<Uuid>>, AppError> {
    let rows: Vec<(String, String)> = sqlx::query_as(
        "SELECT ct.channel_id, ct.team_id FROM messaging_channel_teams ct JOIN teams t ON t.id = ct.team_id \
         ORDER BY ct.channel_id, ct.is_main DESC, t.name, t.id",
    )
    .fetch_all(pool)
    .await?;
    let mut teams: HashMap<Uuid, Vec<Uuid>> = HashMap::new();
    for (channel, team) in rows {
        if let (Ok(channel), Ok(team)) = (Uuid::parse_str(&channel), Uuid::parse_str(&team)) {
            teams.entry(channel).or_default().push(team);
        }
    }
    Ok(teams)
}

pub(crate) async fn teams_of(pool: &MySqlPool, channel_id: Uuid) -> Result<Vec<Uuid>, AppError> {
    Ok(ids(sqlx::query_scalar(
        "SELECT ct.team_id FROM messaging_channel_teams ct JOIN teams t ON t.id = ct.team_id \
         WHERE ct.channel_id = ? ORDER BY ct.is_main DESC, t.name, t.id",
    )
    .bind(channel_id.to_string())
    .fetch_all(pool)
    .await?))
}

pub(crate) async fn existing_teams(
    pool: &MySqlPool,
    teams: &[Uuid],
) -> Result<Vec<Uuid>, AppError> {
    if teams.is_empty() {
        return Ok(Vec::new());
    }
    let marks = vec!["?"; teams.len()].join(", ");
    let mut query = sqlx::query_scalar::<_, String>(AssertSqlSafe(format!(
        "SELECT id FROM teams WHERE id IN ({marks})"
    )));
    for team in teams {
        query = query.bind(team.to_string());
    }
    Ok(ids(query.fetch_all(pool).await?))
}

pub(crate) async fn team_members(pool: &MySqlPool, team: Uuid) -> Result<Vec<Uuid>, AppError> {
    Ok(ids(sqlx::query_scalar(
        "SELECT user_id FROM team_memberships WHERE team_id = ? ORDER BY user_id",
    )
    .bind(team.to_string())
    .fetch_all(pool)
    .await?))
}

pub(crate) async fn save_teams(
    tx: &mut Tx,
    channel_id: Uuid,
    teams: &[Uuid],
) -> Result<(), AppError> {
    sqlx::query("DELETE FROM messaging_channel_teams WHERE channel_id = ?")
        .bind(channel_id.to_string())
        .execute(&mut **tx)
        .await?;
    for (index, team) in teams.iter().enumerate() {
        sqlx::query(
            "INSERT INTO messaging_channel_teams (channel_id, team_id, is_main) VALUES (?, ?, ?)",
        )
        .bind(channel_id.to_string())
        .bind(team.to_string())
        .bind(index == 0)
        .execute(&mut **tx)
        .await?;
    }
    Ok(())
}

pub(crate) fn reach_condition(reach: &Reach) -> Option<(String, Vec<String>)> {
    let Reach::Limited { user, teams } = reach else {
        return None;
    };
    let mut values = vec![user.to_string()];
    let mut condition = "(assignee_user_id = ?".to_owned();
    if !teams.is_empty() {
        condition.push_str(&format!(
            " OR channel_id IN (SELECT ct.channel_id FROM messaging_channel_teams ct WHERE ct.team_id IN ({}))",
            vec!["?"; teams.len()].join(", ")
        ));
        values.extend(teams.iter().map(Uuid::to_string));
    }
    condition.push(')');
    Some((condition, values))
}

pub(crate) struct MailboxTeams;

impl RecordTeamAccess for MailboxTeams {
    fn push(
        &self,
        builder: &mut QueryBuilder<MySql>,
        record_type: &str,
        record_key: &str,
        user_id: &UserId,
        team_ids: &[TeamId],
    ) {
        builder
            .push(format!(
                "EXISTS (SELECT 1 FROM messaging_conversation_links tl \
                 JOIN messaging_conversations tc ON tc.id = tl.conversation_id \
                 WHERE tl.record_id = {record_key} AND tl.record_type = "
            ))
            .push_bind(record_type.to_owned())
            .push(" AND (tc.assignee_user_id = ")
            .push_bind(user_id.as_str().to_owned());
        if !team_ids.is_empty() {
            builder.push(
                " OR tc.channel_id IN (SELECT ct.channel_id FROM messaging_channel_teams ct WHERE ct.team_id IN (",
            );
            let mut teams = builder.separated(", ");
            for team in team_ids {
                teams.push_bind(team.as_str().to_owned());
            }
            builder.push("))");
        }
        builder.push("))");
    }
}

pub(crate) struct ConversationTimeline;

#[async_trait]
impl TimelineEventExtension for ConversationTimeline {
    fn restrict(
        &self,
        builder: &mut QueryBuilder<MySql>,
        scope: &AccessScope,
        subject: &RecordRef,
        _request: &TimelineRequest,
    ) {
        let Some(reach @ Reach::Limited { .. }) = Reach::granted(scope, &crate::VIEW) else {
            return;
        };
        if aphel_sdk::messaging::owns_conversations(subject.record_type.as_str()) {
            return;
        }
        let Some((condition, values)) = reach_condition(&reach) else {
            return;
        };
        builder.push(
            " AND (NOT (e.event_type LIKE 'message.%' OR e.event_type LIKE 'conversation.%') \
             OR EXISTS (SELECT 1 FROM messaging_conversations \
             WHERE messaging_conversations.id = JSON_UNQUOTE(JSON_EXTRACT(e.payload, '$.conversation_id')) AND ",
        );
        let mut values = values.into_iter();
        for (index, part) in condition.split('?').enumerate() {
            if index > 0
                && let Some(value) = values.next()
            {
                builder.push_bind(value);
            }
            builder.push(part);
        }
        builder.push("))");
    }

    async fn enrich(
        &self,
        _pool: &MySqlPool,
        _scope: &AccessScope,
        _entries: &mut [TimelineEntry],
    ) -> Result<(), AppError> {
        Ok(())
    }
}

use uuid::Uuid;

use crate::errors::conversation_not_found;
use crate::store::{self, StoredConversation};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::{AccessScope, Permission, RecordScopeFilter};
use aphel_sdk::records::{RecordAccess, accessible_record};

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub(crate) enum Reach {
    #[default]
    All,
    Limited {
        user: Uuid,
        teams: Vec<Uuid>,
    },
}

impl Reach {
    fn from_filter(scope: &AccessScope, filter: RecordScopeFilter) -> Self {
        if scope.is_system() || scope.automation_id().is_some() {
            return Self::All;
        }
        let teams = match filter {
            RecordScopeFilter::Organization => return Self::All,
            RecordScopeFilter::Owner { .. } => Vec::new(),
            RecordScopeFilter::Teams { team_ids, .. } => team_ids
                .iter()
                .filter_map(|team| Uuid::parse_str(team.as_str()).ok())
                .collect(),
        };
        Self::Limited {
            user: Uuid::parse_str(scope.user_id().as_str()).unwrap_or_default(),
            teams,
        }
    }

    pub(crate) fn of(scope: &AccessScope, permission: &Permission) -> Result<Self, AppError> {
        Ok(Self::from_filter(scope, scope.record_filter(permission)?))
    }

    pub(crate) fn granted(scope: &AccessScope, permission: &Permission) -> Option<Self> {
        Self::of(scope, permission).ok()
    }

    pub(crate) fn covers(&self, channel_teams: &[Uuid]) -> bool {
        match self {
            Self::All => true,
            Self::Limited { teams, .. } => channel_teams.iter().any(|team| teams.contains(team)),
        }
    }

    pub(crate) fn is_user(&self, assignee: Option<Uuid>) -> bool {
        match self {
            Self::All => true,
            Self::Limited { user, .. } => assignee == Some(*user),
        }
    }
}

pub(crate) async fn can_access(
    ctx: &Ctx<'_>,
    reach: &Reach,
    conversation: &StoredConversation,
) -> Result<bool, AppError> {
    if reach.is_user(conversation.assignee_user_id)
        || reach.covers(&store::access::teams_of(ctx.pool(), conversation.channel_id).await?)
    {
        return Ok(true);
    }
    for link in conversation
        .links
        .iter()
        .filter(|link| aphel_sdk::messaging::owns_conversations(link.record_type.as_str()))
    {
        if accessible_record(
            ctx,
            link.record_type.as_str(),
            &link.record_id.to_string(),
            RecordAccess::Read,
        )
        .await
        .is_ok()
        {
            return Ok(true);
        }
    }
    Ok(false)
}

pub(crate) async fn conversation(
    ctx: &Ctx<'_>,
    permission: &Permission,
    id: Uuid,
) -> Result<StoredConversation, AppError> {
    let reach = Reach::of(ctx.scope, permission)?;
    let conversation = store::find_conversation(ctx.pool(), id)
        .await?
        .ok_or_else(conversation_not_found)?;
    if !can_access(ctx, &reach, &conversation).await? {
        return Err(conversation_not_found());
    }
    Ok(conversation)
}

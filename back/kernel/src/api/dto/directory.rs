use serde::{Deserialize, Serialize};
use utoipa::{IntoParams, ToSchema};

use crate::application::directory::{DirectoryTeam, DirectoryUser};

#[derive(Debug, Deserialize, IntoParams)]
#[into_params(parameter_in = Query)]
pub struct DirectoryParams {
    pub search: Option<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub struct DirectoryUserResponse {
    pub id: String,
    pub display_name: String,
    pub email: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub struct DirectoryTeamResponse {
    pub id: String,
    #[schema(example = "Financeiro")]
    pub name: String,
    pub parent_id: Option<String>,
}

impl From<DirectoryTeam> for DirectoryTeamResponse {
    fn from(team: DirectoryTeam) -> Self {
        Self {
            id: team.id,
            name: team.name,
            parent_id: team.parent_id,
        }
    }
}

impl From<DirectoryUser> for DirectoryUserResponse {
    fn from(user: DirectoryUser) -> Self {
        Self {
            id: user.id.into_inner(),
            display_name: user.display_name,
            email: user.email,
        }
    }
}

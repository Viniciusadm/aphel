use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::{AppError, Ctx};

pub const KEY: &str = "ai_agents";
pub const ACTOR_KIND: &str = "ai_agent";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AgentMode {
    Manual,
    Assisted,
    Autonomous,
}

impl AgentMode {
    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Manual => "manual",
            Self::Assisted => "assisted",
            Self::Autonomous => "autonomous",
        }
    }

    pub fn parse(value: &str) -> Option<Self> {
        [Self::Manual, Self::Assisted, Self::Autonomous]
            .into_iter()
            .find(|mode| mode.as_str() == value)
    }
}

#[async_trait]
pub trait AgentModeSource: Send + Sync {
    fn applies_to(&self, record_type: &str) -> bool;

    async fn mode(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record: &Value,
    ) -> Result<Option<AgentMode>, AppError>;
}

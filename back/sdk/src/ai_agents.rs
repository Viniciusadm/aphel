use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::Value;

use std::future::Future;

use aphel_kernel::application::shared::RecordRef;
use uuid::Uuid;

use crate::messaging::TranscriptLine;
use crate::{AppError, Ctx};

pub const KEY: &str = "ai_agents";
pub const ACTOR_KIND: &str = "ai_agent";
pub const START_REQUESTED: &str = "ai_agents.start_requested";
pub const RESUME_REQUESTED: &str = "ai_agents.resume_requested";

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

    async fn origin(
        &self,
        _ctx: &Ctx<'_>,
        _record_type: &str,
        _record: &Value,
    ) -> Result<Option<String>, AppError> {
        Ok(None)
    }
}

pub const CONVERSATION_RECORD: &str = "messaging.conversation";

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Behalf {
    pub party: RecordRef,
    pub conversation_id: Option<Uuid>,
}

tokio::task_local! {
    static BEHALF: Behalf;
}

pub async fn on_behalf_of<F: Future>(behalf: Behalf, future: F) -> F::Output {
    BEHALF.scope(behalf, future).await
}

pub fn current_behalf() -> Option<Behalf> {
    BEHALF.try_with(Clone::clone).ok()
}

tokio::task_local! {
    static SUBJECT: RecordRef;
}

pub async fn working_on<F: Future>(record: RecordRef, future: F) -> F::Output {
    SUBJECT.scope(record, future).await
}

pub fn current_subject() -> Option<RecordRef> {
    SUBJECT.try_with(Clone::clone).ok()
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ConverseOutcome {
    Continue,
    Resolved,
    Handoff,
}

#[derive(Debug, Clone)]
pub struct ConverseRequest {
    pub agent_id: Uuid,
    pub conversation_id: Uuid,
    pub party: Option<RecordRef>,
    pub transcript: Vec<TranscriptLine>,
    pub goal: Option<String>,
}

#[derive(Debug, Clone)]
pub struct ConverseReply {
    pub run_id: Uuid,
    pub reply: String,
    pub outcome: ConverseOutcome,
    pub summary: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AgentChoice {
    pub id: Uuid,
    pub name: String,
}

#[async_trait]
pub trait AgentConversations: Send + Sync {
    async fn agents(&self, ctx: &Ctx<'_>) -> Result<Vec<AgentChoice>, AppError>;

    async fn converse(
        &self,
        ctx: &Ctx<'_>,
        request: ConverseRequest,
    ) -> Result<ConverseReply, AppError>;
}

pub fn conversations(
    services: &aphel_kernel::modules::Services,
) -> Option<std::sync::Arc<dyn AgentConversations>> {
    services.get::<dyn AgentConversations>()
}

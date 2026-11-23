use std::sync::Arc;

use async_trait::async_trait;

pub use aphel_contract_ai::*;

use crate::{AppError, Ctx};

pub const AI_UNAVAILABLE: &str = "ai_unavailable";

#[async_trait]
pub trait AiGateway: Send + Sync {
    async fn complete(
        &self,
        ctx: &Ctx<'_>,
        options: AiCallOptions,
        request: AiRequest,
    ) -> Result<AiOutcome, AppError>;

    async fn embed(
        &self,
        ctx: &Ctx<'_>,
        options: AiCallOptions,
        texts: Vec<String>,
    ) -> Result<AiEmbeddings, AppError>;

    async fn transcribe(
        &self,
        ctx: &Ctx<'_>,
        options: AiCallOptions,
        audio: AiAudio,
    ) -> Result<AiTranscript, AppError>;

    async fn is_routed(&self, ctx: &Ctx<'_>, task: &str) -> Result<bool, AppError>;
}

pub fn gateway(ctx: &Ctx<'_>) -> Result<Arc<dyn AiGateway>, AppError> {
    ctx.services()
        .get::<dyn AiGateway>()
        .ok_or_else(|| AppError::unavailable_code(AI_UNAVAILABLE, "the AI module is not enabled"))
}

pub fn tasks(ctx: &Ctx<'_>) -> Vec<Arc<AiTask>> {
    ctx.app().contributions::<AiTask>()
}

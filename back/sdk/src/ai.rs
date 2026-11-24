use std::sync::Arc;

use async_trait::async_trait;
use serde_json::Value;
use uuid::Uuid;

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

const LABEL_KEYS: [&str; 4] = ["name", "display_name", "title", "label"];

#[async_trait]
pub trait AiDataPolicy: Send + Sync {
    async fn clean(&self, ctx: &Ctx<'_>, record_type: &str, value: &Value) -> Value;
}

pub struct AiContextRequest<'a> {
    pub record_type: &'a str,
    pub record_id: Uuid,
    pub values: &'a Value,
    pub include_personal: bool,
    pub policy: &'a dyn AiDataPolicy,
}

#[async_trait]
pub trait AiContextSource: Send + Sync {
    fn key(&self) -> &'static str;

    fn applies_to(&self, record_type: &str) -> bool;

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError>;
}

#[async_trait]
pub trait AiRecordContexts: Send + Sync {
    async fn build(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record_id: &str,
        depth: AiContextDepth,
    ) -> Result<AiRecordContext, AppError>;
}

#[async_trait]
pub trait AiVectorIndex: Send + Sync {
    async fn replace(
        &self,
        ctx: &Ctx<'_>,
        task: &str,
        collection: &str,
        group: AiVectorGroup,
    ) -> Result<(), AppError>;

    async fn remove(&self, ctx: &Ctx<'_>, collection: &str, group: &str) -> Result<(), AppError>;

    async fn nearest(
        &self,
        ctx: &Ctx<'_>,
        task: &str,
        collection: &str,
        query: &str,
        limit: usize,
        groups: Option<&[String]>,
    ) -> Result<Vec<AiVectorMatch>, AppError>;
}

#[async_trait]
pub trait AiVectorSource: Send + Sync {
    fn collection(&self) -> &'static str;

    fn task(&self) -> &'static str;

    async fn groups(&self, ctx: &Ctx<'_>) -> Result<Vec<AiVectorGroup>, AppError>;
}

pub fn context_sources(ctx: &Ctx<'_>) -> Vec<Arc<dyn AiContextSource>> {
    ctx.app().contributions::<dyn AiContextSource>()
}

pub fn record_contexts(ctx: &Ctx<'_>) -> Result<Arc<dyn AiRecordContexts>, AppError> {
    ctx.services()
        .get::<dyn AiRecordContexts>()
        .ok_or_else(|| AppError::unavailable_code(AI_UNAVAILABLE, "the AI module is not enabled"))
}

pub fn vector_index(ctx: &Ctx<'_>) -> Result<Arc<dyn AiVectorIndex>, AppError> {
    ctx.services()
        .get::<dyn AiVectorIndex>()
        .ok_or_else(|| AppError::unavailable_code(AI_UNAVAILABLE, "the AI module is not enabled"))
}

pub fn vector_sources(ctx: &Ctx<'_>) -> Vec<Arc<dyn AiVectorSource>> {
    ctx.app().contributions::<dyn AiVectorSource>()
}

pub fn label_of(value: &Value) -> Option<String> {
    LABEL_KEYS
        .iter()
        .find_map(|key| value.get(*key).and_then(Value::as_str))
        .filter(|label| !label.trim().is_empty())
        .map(str::to_owned)
}

pub fn title_of(ctx: &Ctx<'_>, record_type: &str, item: &Value) -> Option<String> {
    ctx.registry()
        .require(record_type)
        .ok()
        .and_then(|definition| definition.title_field.as_deref())
        .and_then(|field| item.get(field))
        .and_then(Value::as_str)
        .filter(|title| !title.trim().is_empty())
        .map(str::to_owned)
        .or_else(|| label_of(item))
}

pub fn source_of(record_type: &str, item: &Value) -> Option<AiSourceRef> {
    let id = item.get("id").and_then(Value::as_str)?;
    Some(AiSourceRef {
        record_type: record_type.to_owned(),
        record_id: id.to_owned(),
        label: label_of(item),
    })
}

pub fn truncate(text: &str, max: usize) -> String {
    if text.chars().count() <= max {
        text.to_owned()
    } else {
        let mut cut: String = text.chars().take(max).collect();
        cut.push('…');
        cut
    }
}

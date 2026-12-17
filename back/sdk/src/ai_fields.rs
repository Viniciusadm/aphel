use serde::{Deserialize, Serialize};

pub const KEY: &str = "ai_fields";
pub const ACTOR_KIND: &str = "ai";
pub const ACTOR_ID: &str = "ai_fields";
pub const FILL_TASK: &str = "ai_fields.fill";
pub const EXAMPLES_TASK: &str = "ai_fields.examples";
pub const TRUSTED_CORRECTIONS: &str = "ai_fields.trusted_corrections";
pub const DECIDED_EVENT: &str = "ai_fields.decided";
pub const FILL_BLANK_ONLY: &str = "ai_fields.fill_blank_only";
pub const OWN_REVIEW: &str = "ai_fields.own_review";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AiFieldKind {
    Classify,
    Extract,
    Identify,
}

impl AiFieldKind {
    pub const ALL: [Self; 3] = [Self::Classify, Self::Extract, Self::Identify];

    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Classify => "classify",
            Self::Extract => "extract",
            Self::Identify => "identify",
        }
    }

    pub fn parse(value: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|kind| kind.as_str() == value)
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AiFieldsTask {
    pub record_type: &'static str,
    pub task: &'static str,
}

impl AiFieldsTask {
    pub const fn new(record_type: &'static str, task: &'static str) -> Self {
        Self { record_type, task }
    }
}

pub fn fill_task(ctx: &crate::Ctx<'_>, record_type: &str) -> &'static str {
    ctx.app()
        .contributions::<AiFieldsTask>()
        .iter()
        .find(|item| item.record_type == record_type)
        .map_or(FILL_TASK, |item| item.task)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AiFieldDefault {
    pub record_type: &'static str,
    pub field: &'static str,
    pub kind: AiFieldKind,
    pub instructions: &'static str,
    pub threshold: u8,
}

impl AiFieldDefault {
    pub const fn new(
        record_type: &'static str,
        field: &'static str,
        kind: AiFieldKind,
        threshold: u8,
        instructions: &'static str,
    ) -> Self {
        Self {
            record_type,
            field,
            kind,
            instructions,
            threshold,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum FieldScope {
    Open,
    Skip,
    Only(Vec<String>),
}

#[async_trait::async_trait]
pub trait AiFieldScope: Send + Sync {
    fn applies_to(&self, record_type: &str) -> bool;

    async fn scope(
        &self,
        ctx: &crate::Ctx<'_>,
        record: &serde_json::Value,
        field: &str,
    ) -> Result<FieldScope, crate::AppError>;
}

pub async fn field_scope(
    ctx: &crate::Ctx<'_>,
    record_type: &str,
    record: &serde_json::Value,
    field: &str,
) -> Result<FieldScope, crate::AppError> {
    for source in ctx.app().contributions::<dyn AiFieldScope>() {
        if source.applies_to(record_type) {
            let scope = source.scope(ctx, record, field).await?;
            if scope != FieldScope::Open {
                return Ok(scope);
            }
        }
    }
    Ok(FieldScope::Open)
}

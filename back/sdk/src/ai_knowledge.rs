use std::sync::Arc;

use aphel_kernel::application::shared::{RecordRef, RecordType};
use aphel_kernel::database::transaction::Tx;
use aphel_kernel::records::PendingCommit;
use async_trait::async_trait;
use chrono::{DateTime, Utc};
use serde_json::{Value, json};

use crate::{AppError, Ctx};

pub const RULE: &str = "rule";
pub const PROCEDURE: &str = "procedure";
pub const SERVICE: &str = "service";
pub const EXAMPLE: &str = "example";
pub const SCOPE_ALL: &str = "all";
pub const SCOPE_TASK: &str = "task";
pub const WRITING: &str = "writing";
pub const SCOPE_AGENT: &str = "agent";

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct KnowledgeTarget {
    pub id: String,
    pub label: String,
}

#[async_trait]
pub trait KnowledgeScope: Send + Sync {
    fn kind(&self) -> &'static str;

    fn label(&self, locale: &str) -> String;

    fn reference(&self) -> Option<crate::configuration::ConfigReferenceKind> {
        None
    }

    async fn targets(&self, ctx: &Ctx<'_>) -> Result<Vec<KnowledgeTarget>, AppError>;

    async fn of_record(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record: &Value,
    ) -> Result<Vec<String>, AppError>;
}

pub fn scopes(ctx: &Ctx<'_>) -> Vec<Arc<dyn KnowledgeScope>> {
    ctx.app().contributions::<dyn KnowledgeScope>()
}

#[derive(Debug, Clone)]
pub struct KnowledgeItem {
    pub kind: &'static str,
    pub origin: &'static str,
    pub id: String,
    pub title: String,
    pub text: String,
    pub scope: Option<String>,
    pub updated_at: Option<DateTime<Utc>>,
    pub path: Option<String>,
}

#[async_trait]
pub trait KnowledgeSource: Send + Sync {
    async fn items(&self, ctx: &Ctx<'_>, limit: usize) -> Result<Vec<KnowledgeItem>, AppError>;

    async fn for_message(
        &self,
        _ctx: &Ctx<'_>,
        _message: &str,
        _limit: usize,
    ) -> Result<Vec<KnowledgeItem>, AppError> {
        Ok(Vec::new())
    }
}

pub fn sources(ctx: &Ctx<'_>) -> Vec<Arc<dyn KnowledgeSource>> {
    ctx.app().contributions::<dyn KnowledgeSource>()
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct KnowledgeUse {
    pub kind: &'static str,
    pub id: String,
    pub title: String,
}

#[async_trait]
pub trait KnowledgeLog: Send + Sync {
    async fn used(
        &self,
        ctx: &Ctx<'_>,
        record: &RecordRef,
        task: &str,
        uses: &[KnowledgeUse],
    ) -> Result<(), AppError>;
}

pub async fn note_use(ctx: &Ctx<'_>, task: &str, uses: &[KnowledgeUse]) {
    let (Some(record), Some(log)) = (
        crate::ai_agents::current_subject(),
        ctx.services().get::<dyn KnowledgeLog>(),
    ) else {
        return;
    };
    if uses.is_empty() {
        return;
    }
    if let Err(error) = log.used(ctx, &record, task, uses).await {
        tracing::warn!(%error, "could not note the knowledge an AI task used");
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ProcedureDraft {
    pub title: String,
    pub summary: String,
    pub body: String,
    pub team_id: Option<String>,
}

pub const PROCEDURE_RECORD: &str = "knowledge.article";
const PROCEDURES_MODULE: &str = "knowledge";

pub fn procedures_enabled(ctx: &Ctx<'_>) -> bool {
    ctx.app().is_enabled(PROCEDURES_MODULE)
        && ctx.registry().require(PROCEDURE_RECORD).is_ok()
        && crate::publication::publisher(ctx.services()).is_some()
}

pub async fn publish_procedure_in_tx(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    draft: &ProcedureDraft,
    reason: &str,
) -> Result<PendingCommit, AppError> {
    let publisher = crate::publication::publisher(ctx.services()).ok_or_else(|| {
        AppError::Configuration("the knowledge base needs the publication module".to_owned())
    })?;
    let optional = |text: String| Some(text).filter(|text| !text.is_empty());
    let commit = ctx
        .create_record_in_tx(
            tx,
            PROCEDURE_RECORD,
            json!({
                "draft_title": crate::ai::truncate(draft.title.trim(), 200),
                "draft_summary": optional(crate::ai::truncate(draft.summary.trim(), 600)),
                "draft_body": draft.body.trim(),
                "team_id": draft.team_id,
            }),
        )
        .await?;
    publisher
        .publish_in_tx(
            ctx,
            tx,
            &RecordRef::new(
                RecordType::from_static(PROCEDURE_RECORD),
                commit.record.record_id,
            ),
            reason,
        )
        .await?;
    Ok(commit)
}

use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

use crate::fields::fill::{self, FillPreview};
use crate::knowledge::TEACH;
use crate::knowledge::compose;
use crate::knowledge::scopes::Labels;
use crate::knowledge::service::INVALID_RULE;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::ai::AiCallOptions;
use aphel_sdk::ai_fields::fill_task;
use aphel_sdk::platform::application::access::Authorizer;

const MAX_MESSAGE_CHARS: usize = 8_000;
const MAX_FOUND: usize = 3;

#[derive(Debug, Clone, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct KnowledgeTrialInput {
    text: String,
    record_type: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct TrialRule {
    id: String,
    text: String,
    scope_label: String,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct TrialItem {
    kind: String,
    id: String,
    title: String,
    text: String,
    path: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeTrial {
    decisions: Vec<FillPreview>,
    rules: Vec<TrialRule>,
    found: Vec<TrialItem>,
}

pub(crate) async fn run(
    ctx: &Ctx<'_>,
    input: KnowledgeTrialInput,
) -> Result<KnowledgeTrial, AppError> {
    ctx.scope.require(&TEACH)?;
    let text = input.text.trim();
    if text.is_empty() || text.chars().count() > MAX_MESSAGE_CHARS {
        return Err(AppError::invalid_fields_code(
            INVALID_RULE,
            "invalid message",
            vec![FieldViolation::new(
                "text",
                format!("write between 1 and {MAX_MESSAGE_CHARS} characters"),
            )],
        ));
    }
    let definition = ctx.registry().require(&input.record_type)?;
    ctx.scope.require(&definition.read_permission)?;
    let labels = Labels::load(ctx).await?;
    let rules = compose::rules_for(
        ctx,
        &AiCallOptions::task(fill_task(ctx, &input.record_type)),
    )
    .await?
    .into_iter()
    .map(|rule| TrialRule {
        id: rule.id.to_string(),
        scope_label: labels
            .describe(&rule.scope_kind, &rule.scope_id)
            .unwrap_or_default(),
        text: rule.text,
    })
    .collect();
    let mut found = Vec::new();
    for source in aphel_sdk::ai_knowledge::sources(ctx) {
        match source.for_message(ctx, text, MAX_FOUND).await {
            Ok(items) => found.extend(items.into_iter().map(|item| TrialItem {
                kind: item.kind.to_owned(),
                id: item.id,
                title: item.title,
                text: item.text,
                path: item.path,
            })),
            Err(error) => tracing::warn!(%error, "a knowledge source could not be searched"),
        }
    }
    Ok(KnowledgeTrial {
        decisions: fill::preview(ctx, &input.record_type, text).await?,
        rules,
        found,
    })
}

use async_trait::async_trait;

use crate::fields::model::{EXAMPLE_APPROVED, Example};
use crate::fields::{REVIEW, examples, rules};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::truncate;
use aphel_sdk::ai_knowledge::{EXAMPLE, KnowledgeItem, KnowledgeSource, RULE};
use aphel_sdk::platform::application::access::Authorizer;

const FIELD_ORIGIN: &str = "field";
const AGENT_ORIGIN: &str = "agent";
const EXAMPLE_ORIGIN: &str = "example";
const FIELDS_PATH: &str = "/integrations/ai?tab=classification";
const AGENTS_PATH: &str = "/integrations/ai?tab=agents";
const REVIEW_PATH: &str = "/ai-review?tab=corrections";

pub(crate) struct FieldRules;

#[async_trait]
impl KnowledgeSource for FieldRules {
    async fn items(&self, ctx: &Ctx<'_>, _limit: usize) -> Result<Vec<KnowledgeItem>, AppError> {
        let locale = rules::locale(ctx).await;
        let mut items = Vec::new();
        for rule in rules::effective(ctx, None).await? {
            if !rule.enabled || rule.instructions.trim().is_empty() {
                continue;
            }
            let Ok(definition) = ctx.registry().require(&rule.record_type) else {
                continue;
            };
            let Ok(fields) = ctx.field_set(ctx.scope, &rule.record_type).await else {
                continue;
            };
            let label = fields
                .active()
                .find(|field| field.key() == rule.field_key)
                .map(|field| rules::field_label(field, &locale));
            let Some(label) = label else {
                continue;
            };
            items.push(KnowledgeItem {
                kind: RULE,
                origin: FIELD_ORIGIN,
                id: format!("{}.{}", rule.record_type, rule.field_key),
                title: label,
                text: rule.instructions,
                scope: Some(rules::entity_label(definition, &locale)),
                updated_at: None,
                path: Some(FIELDS_PATH.to_owned()),
            });
        }
        Ok(items)
    }
}

pub(crate) struct AgentInstructions;

#[async_trait]
impl KnowledgeSource for AgentInstructions {
    async fn items(&self, ctx: &Ctx<'_>, _limit: usize) -> Result<Vec<KnowledgeItem>, AppError> {
        Ok(crate::agents::store::agents(ctx.pool())
            .await?
            .into_iter()
            .filter_map(|agent| {
                let text = agent.instructions.filter(|text| !text.trim().is_empty())?;
                Some(KnowledgeItem {
                    kind: RULE,
                    origin: AGENT_ORIGIN,
                    id: agent.id.to_string(),
                    title: agent.name.clone(),
                    text,
                    scope: Some(agent.name),
                    updated_at: None,
                    path: Some(AGENTS_PATH.to_owned()),
                })
            })
            .collect())
    }
}

pub(crate) struct Examples;

fn example_item(example: Example) -> KnowledgeItem {
    KnowledgeItem {
        kind: EXAMPLE,
        origin: EXAMPLE_ORIGIN,
        id: example.id.to_string(),
        title: example.correct_label.unwrap_or_default(),
        text: match example.note {
            Some(note) => format!("{}\n\n{note}", truncate(example.input_text.trim(), 600)),
            None => truncate(example.input_text.trim(), 600),
        },
        scope: None,
        updated_at: Some(example.updated_at),
        path: Some(REVIEW_PATH.to_owned()),
    }
}

#[async_trait]
impl KnowledgeSource for Examples {
    async fn items(&self, ctx: &Ctx<'_>, limit: usize) -> Result<Vec<KnowledgeItem>, AppError> {
        if ctx.scope.require(&REVIEW).is_err() {
            return Ok(Vec::new());
        }
        let limit = u64::try_from(limit).unwrap_or(u64::MAX);
        Ok(examples::list(ctx, EXAMPLE_APPROVED, 0, limit)
            .await?
            .0
            .into_iter()
            .map(example_item)
            .collect())
    }
}

pub(crate) fn example_title(example: &Example) -> String {
    example.correct_label.clone().unwrap_or_default()
}

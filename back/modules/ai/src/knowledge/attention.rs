use std::collections::BTreeSet;

use chrono::{Duration, Utc};
use serde::Serialize;
use utoipa::ToSchema;

use crate::knowledge::TEACH;
use crate::knowledge::compose::{MAX_CHARS, overlaps};
use crate::knowledge::model::Rule;
use crate::knowledge::scopes::Labels;
use crate::knowledge::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_knowledge::SCOPE_ALL;
use aphel_sdk::platform::application::access::Authorizer;

const UNUSED_DAYS: i64 = 30;
const GAP_DAYS: i64 = 30;
const MAX_GAPS: u32 = 20;
const SAME: f64 = 0.75;
const MIN_WORD_CHARS: usize = 3;

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AttentionRule {
    id: String,
    text: String,
    scope_label: String,
    other_id: Option<String>,
    other_text: Option<String>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct AttentionGap {
    record_type: String,
    record_id: String,
    agent: String,
    text: String,
    #[schema(value_type = String, format = "date-time")]
    at: chrono::DateTime<Utc>,
}

#[derive(Debug, Clone, Serialize, ToSchema)]
pub(crate) struct KnowledgeAttention {
    repeated: Vec<AttentionRule>,
    unused: Vec<AttentionRule>,
    without_place: Vec<AttentionRule>,
    general_rules_full: bool,
    gaps: Vec<AttentionGap>,
}

fn words(text: &str) -> BTreeSet<String> {
    aphel_sdk::text::fold(text)
        .split(|character: char| !character.is_alphanumeric())
        .filter(|word| word.chars().count() >= MIN_WORD_CHARS)
        .map(str::to_owned)
        .collect()
}

fn likeness(left: &BTreeSet<String>, right: &BTreeSet<String>) -> f64 {
    let shared = left.intersection(right).count();
    let all = left.union(right).count();
    if all == 0 {
        0.0
    } else {
        shared as f64 / all as f64
    }
}

fn describe(rule: &Rule, labels: &Labels, other: Option<&Rule>) -> AttentionRule {
    AttentionRule {
        id: rule.id.to_string(),
        text: rule.text.clone(),
        scope_label: labels
            .describe(&rule.scope_kind, &rule.scope_id)
            .unwrap_or_default(),
        other_id: other.map(|other| other.id.to_string()),
        other_text: other.map(|other| other.text.clone()),
    }
}

pub(crate) async fn attention(ctx: &Ctx<'_>) -> Result<KnowledgeAttention, AppError> {
    ctx.scope.require(&TEACH)?;
    let labels = Labels::load(ctx).await?;
    let rules = store::active(ctx.pool()).await?;
    let bags: Vec<BTreeSet<String>> = rules.iter().map(|rule| words(&rule.text)).collect();
    let mut repeated = Vec::new();
    for (index, rule) in rules.iter().enumerate() {
        let twin = (0..index).find(|other| {
            overlaps(rule, &rules[*other]) && likeness(&bags[index], &bags[*other]) >= SAME
        });
        if let Some(twin) = twin {
            repeated.push(describe(rule, &labels, Some(&rules[twin])));
        }
    }
    let old = Utc::now() - Duration::days(UNUSED_DAYS);
    let mut gaps = Vec::new();
    for gap in crate::agents::store::handoffs(
        ctx.pool(),
        Utc::now() - Duration::days(GAP_DAYS),
        MAX_GAPS * 5,
    )
    .await?
    {
        if gaps.len() == MAX_GAPS as usize {
            break;
        }
        let seen = gaps
            .iter()
            .any(|known: &AttentionGap| known.record_id == gap.record_id);
        if seen || gap.text.is_empty() {
            continue;
        }
        let readable = aphel_sdk::records::accessible_record(
            ctx,
            &gap.record_type,
            &gap.record_id,
            aphel_sdk::records::RecordAccess::Read,
        )
        .await
        .is_ok();
        if readable {
            gaps.push(AttentionGap {
                record_type: gap.record_type,
                record_id: gap.record_id,
                agent: gap.agent,
                text: gap.text,
                at: gap.at,
            });
        }
    }
    Ok(KnowledgeAttention {
        repeated,
        unused: rules
            .iter()
            .filter(|rule| rule.last_used_at.unwrap_or(rule.updated_at) < old)
            .map(|rule| describe(rule, &labels, None))
            .collect(),
        without_place: rules
            .iter()
            .filter(|rule| labels.describe(&rule.scope_kind, &rule.scope_id).is_none())
            .map(|rule| describe(rule, &labels, None))
            .collect(),
        general_rules_full: rules
            .iter()
            .filter(|rule| rule.scope_kind == SCOPE_ALL)
            .map(|rule| rule.text.chars().count() + 3)
            .sum::<usize>()
            > MAX_CHARS / 2,
        gaps,
    })
}

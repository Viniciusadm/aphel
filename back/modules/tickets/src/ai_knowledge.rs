use async_trait::async_trait;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_knowledge::{KnowledgeItem, KnowledgeSource, RULE};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::Permission;

use crate::triage;

const ORIGIN: &str = "senders";
const REVIEW_PATH: &str = "/ai-review?tab=separated";

pub(crate) struct Senders;

#[async_trait]
impl KnowledgeSource for Senders {
    async fn items(&self, ctx: &Ctx<'_>, _limit: usize) -> Result<Vec<KnowledgeItem>, AppError> {
        if ctx
            .scope
            .record_filter(&Permission::from_static(aphel_sdk::tickets::TRIAGE))
            .is_err()
        {
            return Ok(Vec::new());
        }
        let portuguese = ctx
            .organization_locale()
            .await?
            .to_ascii_lowercase()
            .starts_with("pt");
        let senders = triage::store::senders(ctx.pool()).await?;
        let mut items = Vec::new();
        for (verdict, pt, en) in [
            (
                triage::VERDICT_BLOCK,
                "Remetentes bloqueados",
                "Blocked senders",
            ),
            (
                triage::VERDICT_ALLOW,
                "Remetentes liberados",
                "Allowed senders",
            ),
        ] {
            let patterns: Vec<&str> = senders
                .iter()
                .filter(|sender| sender.verdict == verdict)
                .map(|sender| sender.pattern.as_str())
                .collect();
            if patterns.is_empty() {
                continue;
            }
            items.push(KnowledgeItem {
                kind: RULE,
                origin: ORIGIN,
                id: format!("senders_{verdict}"),
                title: format!("{} ({})", if portuguese { pt } else { en }, patterns.len()),
                text: patterns.join(", "),
                scope: None,
                updated_at: None,
                path: Some(REVIEW_PATH.to_owned()),
            });
        }
        Ok(items)
    }
}

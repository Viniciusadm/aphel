use std::collections::BTreeMap;
use std::sync::Arc;

use async_trait::async_trait;
use serde_json::Value;

use crate::knowledge::model::{KnowledgeScopeResponse, KnowledgeTargetResponse};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_knowledge::{
    KnowledgeScope, KnowledgeTarget, SCOPE_AGENT, SCOPE_ALL, SCOPE_TASK, WRITING,
};

fn pick(locale: &str, portuguese: &str, english: &str) -> String {
    if locale.to_ascii_lowercase().starts_with("pt") {
        portuguese
    } else {
        english
    }
    .to_owned()
}

pub(crate) fn all_label(locale: &str) -> String {
    pick(locale, "Toda a IA", "All AI")
}

struct Tasks {
    locale: String,
}

#[async_trait]
impl KnowledgeScope for Tasks {
    fn kind(&self) -> &'static str {
        SCOPE_TASK
    }

    fn label(&self, locale: &str) -> String {
        pick(locale, "Tarefa da IA", "AI task")
    }

    async fn targets(&self, ctx: &Ctx<'_>) -> Result<Vec<KnowledgeTarget>, AppError> {
        let mut targets: Vec<KnowledgeTarget> = aphel_sdk::ai::tasks(ctx)
            .into_iter()
            .filter(|task| task.tier.capability() == aphel_sdk::ai::AiCapability::Chat)
            .map(|task| KnowledgeTarget {
                id: task.key.to_owned(),
                label: pick(&self.locale, task.label_pt, task.label_en),
            })
            .collect();
        targets.sort_by(|left, right| left.label.cmp(&right.label));
        targets.insert(
            0,
            KnowledgeTarget {
                id: WRITING.to_owned(),
                label: pick(
                    &self.locale,
                    "Escrever para clientes",
                    "Writing to customers",
                ),
            },
        );
        Ok(targets)
    }

    async fn of_record(
        &self,
        _ctx: &Ctx<'_>,
        _record_type: &str,
        _record: &Value,
    ) -> Result<Vec<String>, AppError> {
        Ok(Vec::new())
    }
}

struct Agents;

#[async_trait]
impl KnowledgeScope for Agents {
    fn kind(&self) -> &'static str {
        SCOPE_AGENT
    }

    fn label(&self, locale: &str) -> String {
        pick(locale, "Agente", "Agent")
    }

    fn reference(&self) -> Option<aphel_sdk::configuration::ConfigReferenceKind> {
        Some(crate::agents::AGENT_REFERENCE)
    }

    async fn targets(&self, ctx: &Ctx<'_>) -> Result<Vec<KnowledgeTarget>, AppError> {
        Ok(crate::agents::store::agents(ctx.pool())
            .await?
            .into_iter()
            .map(|agent| KnowledgeTarget {
                id: agent.id.to_string(),
                label: agent.name,
            })
            .collect())
    }

    async fn of_record(
        &self,
        _ctx: &Ctx<'_>,
        _record_type: &str,
        _record: &Value,
    ) -> Result<Vec<String>, AppError> {
        Ok(Vec::new())
    }
}

pub(crate) struct Labels {
    locale: String,
    kinds: Vec<(String, String, Vec<KnowledgeTarget>)>,
}

impl Labels {
    pub(crate) async fn load(ctx: &Ctx<'_>) -> Result<Self, AppError> {
        let locale = ctx.organization_locale().await?;
        let mut sources: Vec<Arc<dyn KnowledgeScope>> = vec![Arc::new(Agents)];
        sources.extend(aphel_sdk::ai_knowledge::scopes(ctx));
        sources.push(Arc::new(Tasks {
            locale: locale.clone(),
        }));
        let mut kinds = Vec::new();
        for source in sources {
            kinds.push((
                source.kind().to_owned(),
                source.label(&locale),
                source.targets(ctx).await?,
            ));
        }
        Ok(Self { locale, kinds })
    }

    pub(crate) fn find(&self, kind: &str, id: &str) -> Option<&KnowledgeTarget> {
        self.kinds
            .iter()
            .find(|(known, _, _)| known == kind)
            .and_then(|(_, _, targets)| targets.iter().find(|target| target.id == id))
    }

    pub(crate) fn find_label(&self, kind: &str, label: &str) -> Option<&KnowledgeTarget> {
        self.kinds
            .iter()
            .find(|(known, _, _)| known == kind)
            .and_then(|(_, _, targets)| {
                targets
                    .iter()
                    .find(|target| target.label == label || target.id == label)
            })
    }

    pub(crate) fn describe(&self, kind: &str, id: &str) -> Option<String> {
        if kind == SCOPE_ALL {
            return Some(all_label(&self.locale));
        }
        let target = self.find(kind, id)?;
        let label = self
            .kinds
            .iter()
            .find(|(known, _, _)| known == kind)
            .map(|(_, label, _)| label.as_str())
            .unwrap_or_default();
        Some(format!("{label}: {}", target.label))
    }

    pub(crate) fn by_label(&self) -> BTreeMap<String, Vec<String>> {
        self.kinds
            .iter()
            .map(|(kind, _, targets)| {
                (
                    kind.clone(),
                    targets.iter().map(|target| target.label.clone()).collect(),
                )
            })
            .collect()
    }

    pub(crate) fn response(&self) -> Vec<KnowledgeScopeResponse> {
        let mut out = vec![KnowledgeScopeResponse {
            kind: SCOPE_ALL.to_owned(),
            label: all_label(&self.locale),
            targets: Vec::new(),
        }];
        out.extend(
            self.kinds
                .iter()
                .filter(|(_, _, targets)| !targets.is_empty())
                .map(|(kind, label, targets)| KnowledgeScopeResponse {
                    kind: kind.clone(),
                    label: label.clone(),
                    targets: targets
                        .iter()
                        .map(|target| KnowledgeTargetResponse {
                            id: target.id.clone(),
                            label: target.label.clone(),
                        })
                        .collect(),
                }),
        );
        out
    }
}

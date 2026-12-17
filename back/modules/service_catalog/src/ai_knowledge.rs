use async_trait::async_trait;
use serde_json::Value;

use crate::section::SERVICE_KIND;
use crate::{labels, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_knowledge::{
    KnowledgeItem, KnowledgeScope, KnowledgeSource, KnowledgeTarget, SERVICE,
};
use aphel_sdk::configuration::ConfigReferenceKind;

const SERVICE_FIELD: &str = "service_id";
const SERVICES_PATH: &str = "/settings/services";

pub(crate) struct Services;

#[async_trait]
impl KnowledgeScope for Services {
    fn kind(&self) -> &'static str {
        SERVICE
    }

    fn label(&self, locale: &str) -> String {
        labels("Service").get(locale).to_owned()
    }

    fn reference(&self) -> Option<ConfigReferenceKind> {
        Some(SERVICE_KIND)
    }

    async fn targets(&self, ctx: &Ctx<'_>) -> Result<Vec<KnowledgeTarget>, AppError> {
        Ok(store::active(ctx.pool())
            .await?
            .into_iter()
            .map(|service| KnowledgeTarget {
                id: service.id.to_string(),
                label: service.name,
            })
            .collect())
    }

    async fn of_record(
        &self,
        _ctx: &Ctx<'_>,
        _record_type: &str,
        record: &Value,
    ) -> Result<Vec<String>, AppError> {
        Ok(record
            .get(SERVICE_FIELD)
            .and_then(Value::as_str)
            .map(str::to_owned)
            .into_iter()
            .collect())
    }
}

#[async_trait]
impl KnowledgeSource for Services {
    async fn items(&self, ctx: &Ctx<'_>, limit: usize) -> Result<Vec<KnowledgeItem>, AppError> {
        Ok(store::active(ctx.pool())
            .await?
            .into_iter()
            .take(limit)
            .map(|service| KnowledgeItem {
                kind: SERVICE,
                origin: "service",
                id: service.id.to_string(),
                title: service.name,
                text: [service.description, service.ai_instructions]
                    .into_iter()
                    .flatten()
                    .filter(|text| !text.trim().is_empty())
                    .collect::<Vec<_>>()
                    .join("\n\n"),
                scope: None,
                updated_at: None,
                path: Some(SERVICES_PATH.to_owned()),
            })
            .collect())
    }
}

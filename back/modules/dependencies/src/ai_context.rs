use serde_json::{Value, json};

use crate::service::{self, Linked, is_open};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiContextRequest, AiContextSection, AiContextSource, AiSourceRef};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};

pub(crate) struct AiDependencies;

fn describe(items: &[Linked], sources: &mut Vec<AiSourceRef>) -> Value {
    Value::Array(
        items
            .iter()
            .filter(|item| item.visible)
            .map(|item| {
                sources.push(AiSourceRef {
                    record_type: item.other.record_type.as_str().to_owned(),
                    record_id: item.other.record_id.to_string(),
                    label: item.title.clone(),
                });
                json!({
                    "title": item.title,
                    "stage": item.stage.as_ref().map(|stage| stage.name.clone()),
                    "open": is_open(item.stage.as_ref()),
                })
            })
            .collect(),
    )
}

#[async_trait::async_trait]
impl AiContextSource for AiDependencies {
    fn key(&self) -> &'static str {
        "dependencies.links"
    }

    fn applies_to(&self, _record_type: &str) -> bool {
        true
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError> {
        let record = RecordRef::new(RecordType::parse(request.record_type)?, request.record_id);
        let overview = service::overview(ctx, record).await?;
        let mut sources = Vec::new();
        let depends_on = describe(&overview.depends_on, &mut sources);
        let blocking = describe(&overview.dependents, &mut sources);
        Ok(vec![
            AiContextSection::new("waiting_on", depends_on),
            AiContextSection::new("blocking", blocking).with_sources(sources),
        ])
    }
}

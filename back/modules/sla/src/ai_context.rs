use serde_json::{Value, json};

use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiContextRequest, AiContextSection, AiContextSource};

pub(crate) struct AiDeadlines;

#[async_trait::async_trait]
impl AiContextSource for AiDeadlines {
    fn key(&self) -> &'static str {
        "sla.deadlines"
    }

    fn applies_to(&self, _record_type: &str) -> bool {
        true
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError> {
        let clocks = store::clocks_of(ctx.pool(), request.record_type, request.record_id).await?;
        let deadlines = clocks
            .iter()
            .map(|clock| {
                json!({
                    "goal": clock.metric,
                    "due_at": clock.due_at,
                    "state": clock.state.as_str(),
                    "level": clock.level,
                    "completed_at": clock.completed_at,
                })
            })
            .collect();
        Ok(vec![AiContextSection::new(
            "deadlines",
            Value::Array(deadlines),
        )])
    }
}

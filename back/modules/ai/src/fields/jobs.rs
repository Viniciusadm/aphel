use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::fields::fill::{self, FillCommand, NOT_CONFIGURED};
use aphel_kernel::errors::AppError;
use aphel_sdk::ai_fields::{ACTOR_ID, ACTOR_KIND};
use aphel_sdk::module::WorkerEnv;
use aphel_sdk::platform::application::shared::{Job, JobContext, JobHandler};
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const FILL_JOB: &str = "ai_fields.fill";

#[derive(Debug, Clone, Serialize, Deserialize)]
struct FillPayload {
    record_type: String,
    record_id: Uuid,
    trigger: String,
    overwrite: bool,
    #[serde(default)]
    text: Option<String>,
    #[serde(default)]
    file_ids: Vec<Uuid>,
    #[serde(default)]
    requested_by: Option<String>,
}

pub(crate) fn fill_job(
    record_type: &str,
    record_id: Uuid,
    trigger: &'static str,
    overwrite: bool,
    text: Option<String>,
    file_ids: Vec<Uuid>,
    requested_by: Option<String>,
) -> Job {
    Job::new(
        FILL_JOB,
        json!(FillPayload {
            record_type: record_type.to_owned(),
            record_id,
            trigger: trigger.to_owned(),
            overwrite,
            text,
            file_ids,
            requested_by,
        }),
    )
    .with_unique_key(format!("{FILL_JOB}:{record_type}:{record_id}:{trigger}"))
}

pub(crate) fn ai_scope() -> AccessScope {
    AccessScope::system().acting_as(ACTOR_KIND, ACTOR_ID)
}

fn trigger_of(value: &str) -> &'static str {
    match value {
        crate::fields::model::TRIGGER_CREATED => crate::fields::model::TRIGGER_CREATED,
        crate::fields::model::TRIGGER_MANUAL => crate::fields::model::TRIGGER_MANUAL,
        _ => crate::fields::model::TRIGGER_OPERATION,
    }
}

pub(crate) struct Fill {
    env: WorkerEnv,
}

impl Fill {
    pub(crate) fn new(env: WorkerEnv) -> Self {
        Self { env }
    }
}

#[async_trait]
impl JobHandler for Fill {
    fn kind(&self) -> &str {
        FILL_JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let payload: FillPayload = serde_json::from_value(payload)
            .map_err(|error| AppError::Validation(format!("invalid AI fill job: {error}")))?;
        let scope = ai_scope();
        let ctx = self.env.ctx(&scope).await?;
        let result = fill::fill(
            &ctx,
            FillCommand {
                record_type: payload.record_type,
                record_id: payload.record_id,
                trigger: trigger_of(&payload.trigger),
                overwrite: payload.overwrite,
                text: payload.text,
                file_ids: payload.file_ids,
                requested_by: payload.requested_by,
            },
        )
        .await;
        match result {
            Ok(_) => Ok(()),
            Err(AppError::Coded { code, .. }) if code == NOT_CONFIGURED => Ok(()),
            Err(AppError::Coded { code, .. }) if code == fill::RECORD_NOT_FOUND => Ok(()),
            Err(error) => Err(error),
        }
    }
}

use std::sync::Arc;

use async_trait::async_trait;

use crate::domain::CreatePipelineCommand;
use crate::service;
use crate::store::PipelineStore;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{DomainEvent, EventConsumer};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;

const CONSUMER: &str = "workflow.default_pipelines";
const STAGED_TYPE_EVENTS: [&str; 2] = ["custom_object.created", "custom_object.updated"];

pub(crate) async fn ensure_default_pipeline(
    ctx: &Ctx<'_>,
    record_type: &str,
) -> Result<(), AppError> {
    if service::staged_mapping(ctx, record_type).is_err()
        || !PipelineStore::of(ctx)
            .list_pipelines(record_type)
            .await?
            .is_empty()
    {
        return Ok(());
    }
    let locale = service::organization_locale(ctx).await?;
    let name = if locale.starts_with("en") {
        "Default pipeline"
    } else {
        "Funil padrão"
    };
    service::create_pipeline(
        ctx,
        CreatePipelineCommand {
            record_type: record_type.to_owned(),
            name: name.to_owned(),
            ..CreatePipelineCommand::default()
        },
    )
    .await
    .map(|_| ())
}

pub(crate) struct DefaultPipelines {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl DefaultPipelines {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn EventConsumer> {
        Arc::new(Self { pool, catalog })
    }
}

#[async_trait]
impl EventConsumer for DefaultPipelines {
    fn name(&self) -> &str {
        CONSUMER
    }

    fn accepts(&self, event_type: &str) -> bool {
        STAGED_TYPE_EVENTS.contains(&event_type)
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let Some(record_type) = event
            .payload
            .get("record_type")
            .and_then(serde_json::Value::as_str)
        else {
            return Ok(());
        };
        self.catalog.invalidate();
        let scope = AccessScope::system();
        let ctx = Ctx::from_parts(
            &scope,
            self.pool.clone(),
            self.catalog.registry().await?,
            Arc::new(MySqlEventPublisher::new()),
            Arc::new(MySqlAuditLog::new()),
        );
        ensure_default_pipeline(&ctx, record_type).await
    }
}

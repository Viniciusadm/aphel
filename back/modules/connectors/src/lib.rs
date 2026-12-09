mod agent_http;
mod dto;
mod filing;
mod http;
mod model;
mod service;
mod store;

use std::sync::Arc;

use async_trait::async_trait;
use serde_json::Value;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, Manifest, Migration, Module, OperationFuture, OperationSpec, WorkerParts,
    operation_input,
};
use aphel_sdk::connectors::{KEY, QUERY_OPERATION, QueryRequest};
use aphel_sdk::platform::application::files::{FileReferenceColumn, FileReferenceSource};
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::shared::{JobContext, JobHandler};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::{OperationKey, operation};

const DESCRIPTION: &str = "Agents installed on the organization's own computers: watched folders whose files go to the modules and plugins that receive them, and queries on local data sources (such as an on-premises ERP database) that plugins ask for";
const PURGE_JOB: &str = "connectors.purge";
const PURGE_CRON: &str = "0 30 4 * * *";
const OP_QUERY: OperationKey<Value, Value> = operation!(QUERY_OPERATION);

pub struct ConnectorsModule;

struct ReceivedFiles;

impl FileReferenceSource for ReceivedFiles {
    fn file_columns(&self) -> Vec<FileReferenceColumn> {
        vec![FileReferenceColumn::new("connector_files", "file_id")]
    }
}

struct PurgeHandler;

#[async_trait]
impl JobHandler for PurgeHandler {
    fn kind(&self) -> &str {
        PURGE_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let state = aphel_sdk::runtime()?;
        service::purge(&state.db()?).await
    }
}

fn query<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let request: QueryRequest = operation_input(input)?;
        let result = service::query(ctx, request).await?;
        Ok(serde_json::to_value(result).unwrap_or(Value::Null))
    })
}

impl Module for ConnectorsModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Local connectors", APHEL_VERSION)
            .description(DESCRIPTION)
            .owned_tables(&[
                "connectors",
                "connector_folders",
                "connector_files",
                "connector_requests",
            ])
            .migration(Migration::new(
                1,
                "create local connectors",
                include_str!("../migrations/0001_create_connectors.sql"),
            ))
            .migration(Migration::new(
                2,
                "file what agents read into folders",
                include_str!("../migrations/0002_folder_filing.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute::<dyn FileReferenceSource>(Arc::new(ReceivedFiles));
        app.operation(
            OP_QUERY,
            OperationSpec::read(
                "Run a query that a module or plugin declared on a local data source through a connected agent, and wait for its rows: { source, query, params?, connector_id?, timeout_seconds? } -> { rows }. Fails with connector_offline when no online agent has the source configured, connector_query_timeout after the wait (8 s by default, up to 60 s; a plugin route or hook has its own call time, so keep it shorter there) and connector_query_failed when the source answers an error",
            ),
            query,
        );
        app.openapi_tag(http::TAG, DESCRIPTION)
            .routes(|_| http::router().merge(agent_http::router()))
            .worker(|_| {
                WorkerParts::default()
                    .handler(Arc::new(PurgeHandler))
                    .schedule(
                        ScheduledJobDefinition::new(PURGE_JOB, PURGE_CRON)
                            .expect("the connectors purge cron expression is valid")
                            .with_max_attempts(1),
                    )
            });
        Ok(())
    }
}

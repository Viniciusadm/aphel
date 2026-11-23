use aphel_kernel::modules::OperationSpec;
use aphel_sdk::{OperationKey, operation};

use serde_json::{Value, json};

use crate::http::PipelineResponse;
use crate::service;
use aphel_kernel::Ctx;
use aphel_kernel::modules::{OperationFuture, operation_output};

fn list<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let record_type = input
            .get("record_type")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        let workflow: Vec<PipelineResponse> = service::list_pipelines(ctx, &record_type)
            .await?
            .into_iter()
            .map(Into::into)
            .collect();
        Ok(json!({ "data": operation_output(workflow)? }))
    })
}

const OP_WORKFLOW_LIST: OperationKey<Value, Value> = operation!("workflow.list");

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(
        OP_WORKFLOW_LIST,
        OperationSpec::read("Pipelines of a record type visible to the actor, with their stages: { record_type } -> { data }"),
        list,
    );
}

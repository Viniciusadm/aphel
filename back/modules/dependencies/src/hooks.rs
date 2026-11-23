use serde_json::json;

use crate::service::{is_open, open_count, open_error};
use crate::store;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{HookCtx, Services};
use aphel_kernel::records::{ChangedRecord, RemovedRecord};
use aphel_sdk::dependencies::DEPENDENCY_RESOLVED;
use aphel_sdk::platform::application::shared::{Actor, DomainEvent, EventPublisher};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::workflow::{PipelineStage, StageKind, WorkflowReader, WorkflowTraits, stage_change};

async fn target_stage(
    pool: &Db,
    services: &Services,
    args: &ChangedRecord,
) -> Result<Option<(Option<PipelineStage>, PipelineStage, WorkflowReader)>, AppError> {
    let Some(change) = stage_change(args) else {
        return Ok(None);
    };
    let Some(to) = change.to else {
        return Ok(None);
    };
    let workflow = WorkflowReader::new(pool.clone(), services)?;
    let Some(to) = workflow.find_stage(to).await? else {
        return Ok(None);
    };
    let from = match change.from {
        Some(from) => workflow.find_stage(from).await?,
        None => None,
    };
    Ok(Some((from, to, workflow)))
}

pub(crate) async fn block_done_with_open_dependencies(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    let Some((_, to, workflow)) = target_stage(ctx.pool, ctx.services, args).await? else {
        return Ok(());
    };
    if to.kind != StageKind::Done {
        return Ok(());
    }
    let open = open_count(ctx.pool, &workflow, &args.record, None).await?;
    if open == 0 {
        return Ok(());
    }
    let stage_field = args
        .registry
        .get(&args.record_type)
        .and_then(|definition| definition.capabilities.stage_mapping())
        .map(|mapping| mapping.stage_field)
        .unwrap_or_default();
    Err(open_error(&stage_field, open))
}

pub(crate) async fn announce_resolved(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    let Some((from, to, workflow)) = target_stage(ctx.pool, ctx.services, args).await? else {
        return Ok(());
    };
    if to.kind == StageKind::Open || (from.is_some() && !is_open(from.as_ref())) {
        return Ok(());
    }
    let dependents = store::dependents(ctx.pool, &args.record).await?;
    if dependents.is_empty() {
        return Ok(());
    }
    let publisher = MySqlEventPublisher::new();
    let now = chrono::Utc::now();
    for dependency in dependents {
        let remaining =
            open_count(ctx.pool, &workflow, &dependency.record, Some(&args.record)).await?;
        publisher
            .publish(
                ctx.tx,
                DomainEvent::new(Actor::from_scope(ctx.scope), DEPENDENCY_RESOLVED, now)
                    .with_record(dependency.record.clone())
                    .with_payload(json!({
                        "dependency_id": dependency.id.to_string(),
                        "depends_on": {
                            "record_type": args.record_type.as_str(),
                            "record_id": args.record.record_id.to_string(),
                        },
                        "stage_kind": to.kind.as_str(),
                        "open_remaining": remaining,
                    })),
            )
            .await?;
    }
    Ok(())
}

pub(crate) async fn forget(ctx: &mut HookCtx<'_>, args: &RemovedRecord) -> Result<(), AppError> {
    store::purge_record(ctx.tx, &args.record).await
}

use std::sync::Arc;

use async_trait::async_trait;
use serde_json::Value;
use uuid::Uuid;

use crate::engine;
use crate::model::Clock;
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::HookCtx;
use aphel_kernel::records::{ChangedRecord, RemovedRecord};
use aphel_sdk::platform::application::fields::WriteMode;
use aphel_sdk::platform::application::shared::{Actor, RecordRef};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::sla::{METRIC_RESOLUTION, SlaExemption, SlaMilestones};
use aphel_sdk::workflow::{StageKind, WorkflowReader, stage_change};

fn text(value: &Value) -> Option<String> {
    match value {
        Value::String(text) => Some(text.clone()),
        Value::Number(number) => Some(number.to_string()),
        Value::Bool(flag) => Some(flag.to_string()),
        _ => None,
    }
}

fn hook_ctx<'a>(scope: &'a AccessScope, pool: &Db, args: &ChangedRecord) -> Ctx<'a> {
    Ctx::from_parts(
        scope,
        pool.clone(),
        args.registry.clone(),
        Arc::new(MySqlEventPublisher::new()),
        Arc::new(MySqlAuditLog::new()),
    )
}

async fn save_all(
    tx: &mut Tx,
    actor: &Actor,
    clocks: Vec<(Clock, String)>,
) -> Result<(), AppError> {
    let now = chrono::Utc::now();
    for (mut clock, previous) in clocks {
        engine::announce(tx, actor.clone(), &mut clock, &previous, now).await?;
        store::save_clock(tx, &clock, now).await?;
    }
    Ok(())
}

async fn start_clocks(ctx: &mut HookCtx<'_>, args: &ChangedRecord) -> Result<(), AppError> {
    let policies = store::active_policies(ctx.pool, args.record_type.as_str()).await?;
    if policies.is_empty() {
        return Ok(());
    }
    let Some(definition) = args.registry.get(&args.record_type) else {
        return Ok(());
    };
    let value = |field: &str| aphel_sdk::workflow::record_value(&args.values, field).and_then(text);
    let Some(mut policy) = policies.into_iter().find(|policy| policy.matches(value)) else {
        return Ok(());
    };
    let record_ctx = hook_ctx(ctx.scope, ctx.pool, args);
    let exemptions = record_ctx.app().contributions::<dyn SlaExemption>();
    policy.targets.retain(|target| {
        !exemptions.iter().any(|exemption| {
            exemption.exempt(args.record_type.as_str(), &args.values, &target.metric)
        })
    });
    if policy.targets.is_empty() {
        return Ok(());
    }
    let team = definition
        .team_column
        .as_deref()
        .and_then(|column| {
            definition
                .system_fields
                .iter()
                .find(|field| field.column == column)
        })
        .and_then(|field| value(field.key.as_str()))
        .and_then(|team| Uuid::parse_str(&team).ok());
    let stage = stage_change(args).and_then(|change| change.to);
    let working = engine::working(&record_ctx, policy.calendar_id, team).await?;
    let now = chrono::Utc::now();
    let clocks = engine::start(
        &working,
        &policy,
        &args.record,
        team,
        policy.pauses_on(stage),
        now,
    );
    for clock in &clocks {
        store::save_clock(ctx.tx, clock, now).await?;
    }
    Ok(())
}

async fn follow_stage(ctx: &mut HookCtx<'_>, args: &ChangedRecord) -> Result<(), AppError> {
    let Some(change) = stage_change(args) else {
        return Ok(());
    };
    let mut clocks =
        store::lock_clocks(ctx.tx, args.record_type.as_str(), args.record.record_id).await?;
    let Some(first) = clocks.first() else {
        return Ok(());
    };
    let Some(policy) = store::find_policy(ctx.pool, first.policy_id).await? else {
        return Ok(());
    };
    let workflow = WorkflowReader::new(ctx.pool.clone(), ctx.services)?;
    let kind = match change.to {
        Some(stage) => workflow.find_stage(stage).await?.map(|stage| stage.kind),
        None => None,
    };
    let working = engine::working(
        &hook_ctx(ctx.scope, ctx.pool, args),
        first.calendar_id,
        first.team_id,
    )
    .await?;
    let now = chrono::Utc::now();
    let mut changed = Vec::new();
    for clock in clocks.iter_mut() {
        let previous = clock.level.clone();
        let touched = match kind {
            Some(StageKind::Done) => engine::complete(&working, clock, now, false),
            Some(StageKind::Canceled) => engine::complete(&working, clock, now, true),
            Some(StageKind::Open) => {
                let reopened =
                    clock.metric == METRIC_RESOLUTION && engine::reopen(&working, clock, now);
                let moved = if policy.pauses_on(change.to) {
                    engine::pause(clock, now)
                } else {
                    engine::resume(&working, clock, now)
                };
                reopened || moved
            }
            None => false,
        };
        if touched {
            changed.push((clock.clone(), previous));
        }
    }
    save_all(ctx.tx, &Actor::from_scope(ctx.scope), changed).await
}

pub(crate) async fn on_saved(ctx: &mut HookCtx<'_>, args: &ChangedRecord) -> Result<(), AppError> {
    match args.mode {
        WriteMode::Create => start_clocks(ctx, args).await,
        WriteMode::Update => follow_stage(ctx, args).await,
    }
}

pub(crate) async fn forget(ctx: &mut HookCtx<'_>, args: &RemovedRecord) -> Result<(), AppError> {
    store::forget_record(
        ctx.tx,
        args.record.record_type.as_str(),
        args.record.record_id,
    )
    .await
}

pub(crate) struct Milestones;

pub(crate) struct Reader;

#[async_trait::async_trait]
impl aphel_sdk::sla::SlaReader for Reader {
    async fn running(
        &self,
        pool: &aphel_sdk::platform::database::Db,
        record_type: &str,
        limit: u32,
    ) -> Result<Vec<aphel_sdk::sla::SlaClockView>, AppError> {
        Ok(
            crate::store::open_clocks(pool, record_type, limit.min(1000))
                .await?
                .into_iter()
                .map(|clock| aphel_sdk::sla::SlaClockView {
                    record_id: clock.record_id,
                    metric: clock.metric,
                    due_at: clock.due_at,
                    paused: clock.paused_at.is_some(),
                    level: clock.level,
                })
                .collect(),
        )
    }
}

#[async_trait]
impl SlaMilestones for Milestones {
    async fn reach(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        record: &RecordRef,
        metric: &str,
    ) -> Result<(), AppError> {
        let mut clocks =
            store::lock_clocks(tx, record.record_type.as_str(), record.record_id).await?;
        let Some(clock) = clocks.iter_mut().find(|clock| clock.metric == metric) else {
            return Ok(());
        };
        let working = engine::working(ctx, clock.calendar_id, clock.team_id).await?;
        let previous = clock.level.clone();
        if engine::complete(&working, clock, chrono::Utc::now(), false) {
            save_all(
                tx,
                &Actor::from_scope(ctx.scope),
                vec![(clock.clone(), previous)],
            )
            .await?;
        }
        Ok(())
    }
}

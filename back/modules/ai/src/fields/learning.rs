use std::sync::Arc;

use serde_json::{Value, json};
use uuid::Uuid;

use crate::fields::examples;
use crate::fields::jobs;
use crate::fields::model::{
    DECISION_ACCEPTED, DECISION_CORRECTED, DECISION_SUGGESTED, Decision, EXAMPLE_APPROVED,
    EXAMPLE_PENDING, Example, TRIGGER_CREATED,
};
use crate::fields::options;
use crate::fields::rules;
use crate::fields::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::HookCtx;
use aphel_kernel::records::ChangedRecord;
use aphel_sdk::ai_fields::{ACTOR_ID, ACTOR_KIND};
use aphel_sdk::platform::application::fields::WriteMode;
use aphel_sdk::platform::application::shared::JobQueue;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::platform::infrastructure::jobs::MySqlJobQueue;

pub(crate) fn is_ai(scope: &AccessScope) -> bool {
    scope.service() == Some((ACTOR_KIND, ACTOR_ID))
}

fn is_person(scope: &AccessScope) -> bool {
    !scope.is_system() && scope.service().is_none()
}

fn hook_ctx<'a>(
    scope: &'a AccessScope,
    pool: &aphel_sdk::platform::database::Db,
    args: &ChangedRecord,
) -> Ctx<'a> {
    Ctx::from_parts(
        scope,
        pool.clone(),
        args.registry.clone(),
        Arc::new(MySqlEventPublisher::new()),
        Arc::new(MySqlAuditLog::new()),
    )
}

fn same(left: &Value, right: Option<&Value>) -> bool {
    let text = |value: &Value| match value {
        Value::String(text) => text.trim().to_lowercase(),
        Value::Null => String::new(),
        other => other.to_string(),
    };
    text(left) == right.map(text).unwrap_or_default()
}

pub(crate) async fn after_save(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    if is_ai(ctx.scope) {
        return Ok(());
    }
    let record_ctx = hook_ctx(ctx.scope, ctx.pool, args);
    let record_type = args.record_type.as_str();
    match args.mode {
        WriteMode::Create => {
            if rules::enabled_for(&record_ctx, record_type)
                .await?
                .is_empty()
            {
                return Ok(());
            }
            let blank_only = args.registry.require(record_type).is_ok_and(|definition| {
                definition
                    .capabilities
                    .has_trait(aphel_sdk::ai_fields::FILL_BLANK_ONLY)
            });
            MySqlJobQueue::new(ctx.pool.clone())
                .enqueue(
                    ctx.tx,
                    jobs::fill_job(
                        record_type,
                        args.record.record_id,
                        TRIGGER_CREATED,
                        !is_person(ctx.scope) && !blank_only,
                        None,
                        Vec::new(),
                        is_person(ctx.scope).then(|| ctx.scope.user_id().as_str().to_owned()),
                    ),
                )
                .await
                .map(|_| ())
        }
        WriteMode::Update if is_person(ctx.scope) => {
            let trusted = args.registry.require(record_type).is_ok_and(|definition| {
                definition
                    .capabilities
                    .has_trait(aphel_sdk::ai_fields::TRUSTED_CORRECTIONS)
            });
            for change in &args.changes {
                let Some(decision) =
                    store::open_decision(ctx.tx, record_type, args.record.record_id, &change.field)
                        .await?
                else {
                    continue;
                };
                learn(&record_ctx, ctx.tx, decision, &change.new, trusted).await?;
            }
            Ok(())
        }
        WriteMode::Update => Ok(()),
    }
}

async fn learn(
    ctx: &Ctx<'_>,
    tx: &mut aphel_sdk::platform::database::Tx,
    decision: Decision,
    new_value: &Value,
    trusted: bool,
) -> Result<(), AppError> {
    let user = ctx.scope.user_id().as_str().to_owned();
    let now = ctx.now();
    let unchanged = decision
        .value
        .as_ref()
        .is_some_and(|value| same(value, Some(new_value)));
    if unchanged {
        if decision.status == DECISION_SUGGESTED {
            store::resolve_decision(
                tx,
                decision.id,
                DECISION_SUGGESTED,
                DECISION_ACCEPTED,
                Some(&user),
                now,
            )
            .await?;
        }
        return Ok(());
    }
    if !store::resolve_decision(
        tx,
        decision.id,
        &decision.status,
        DECISION_CORRECTED,
        Some(&user),
        now,
    )
    .await?
        || decision.value.is_none()
    {
        return Ok(());
    }
    let input_text = store::input_text_of(ctx.pool(), decision.run_id)
        .await?
        .unwrap_or_default();
    let correct = (!new_value.is_null()).then(|| new_value.clone());
    let approved = trusted && correct.is_some();
    let correct_label = match &correct {
        Some(value) => label(ctx, &decision, value).await,
        None => None,
    };
    let example = Example {
        id: Uuid::now_v7(),
        record_type: decision.record_type.clone(),
        field_key: decision.field_key.clone(),
        record_id: Some(decision.record_id.to_string()),
        decision_id: Some(decision.id),
        input_text,
        ai_value: decision.value.clone(),
        ai_label: decision.value_label.clone(),
        correct_value: correct,
        correct_label,
        note: None,
        status: if approved {
            EXAMPLE_APPROVED
        } else {
            EXAMPLE_PENDING
        }
        .to_owned(),
        version: 1,
        created_by: Some(user.clone()),
        reviewed_by: approved.then(|| user.clone()),
        reviewed_at: approved.then_some(now),
        created_at: now,
        updated_at: now,
    };
    examples::create(ctx, tx, &example).await
}

async fn label(ctx: &Ctx<'_>, decision: &Decision, value: &Value) -> Option<String> {
    let rule = rules::effective(ctx, Some(&decision.record_type))
        .await
        .ok()?
        .into_iter()
        .find(|rule| rule.field_key == decision.field_key)?;
    let locale = rules::locale(ctx).await;
    let fields = ctx.field_set(ctx.scope, &decision.record_type).await.ok()?;
    let targets = options::targets(ctx, &fields, &[rule], &locale)
        .await
        .ok()?;
    match targets.first() {
        Some(target) => options::label_for(ctx, target, value).await,
        None => Some(json!(value).to_string()),
    }
}

pub(crate) async fn forget(
    ctx: &mut HookCtx<'_>,
    args: &aphel_kernel::records::RemovedRecord,
) -> Result<(), AppError> {
    store::forget_record(ctx.tx, args.record_type.as_str(), args.record.record_id).await
}

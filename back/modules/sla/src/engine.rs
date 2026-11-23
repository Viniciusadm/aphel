use chrono::{DateTime, Duration, Utc};
use serde_json::json;
use uuid::Uuid;

use crate::model::{Clock, ClockState, Policy};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::calendar::working_time::WorkingTime;
use aphel_sdk::calendar::{CalendarSelector, business_time};
use aphel_sdk::platform::application::shared::{
    Actor, DomainEvent, EventPublisher, RecordRef, RecordType,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::sla::{
    LEVEL_BREACHED, LEVEL_CRITICAL, LEVEL_NORMAL, LEVEL_WARNING, SLA_BREACHED, SLA_WARNING,
};

pub(crate) async fn working(
    ctx: &Ctx<'_>,
    calendar: Option<Uuid>,
    team: Option<Uuid>,
) -> Result<WorkingTime, AppError> {
    let selector = calendar
        .map(CalendarSelector::Calendar)
        .or(team.map(CalendarSelector::Team))
        .unwrap_or(CalendarSelector::Default);
    match business_time(ctx, selector).await? {
        Some(working) => Ok(working),
        None => Ok(WorkingTime::always_open(ctx.organization_timezone().await?)),
    }
}

fn minutes(value: u32) -> Duration {
    Duration::minutes(i64::from(value))
}

fn due_of(working: &WorkingTime, clock: &Clock) -> DateTime<Utc> {
    let budget = minutes(clock.target_minutes + clock.paused_minutes);
    working
        .add(clock.started_at, budget)
        .unwrap_or(clock.started_at + budget)
}

fn end_of(clock: &Clock, now: DateTime<Utc>) -> DateTime<Utc> {
    clock.completed_at.or(clock.paused_at).unwrap_or(now)
}

pub(crate) fn level(working: &WorkingTime, clock: &Clock, now: DateTime<Utc>) -> &'static str {
    let end = end_of(clock, now);
    if end > clock.due_at {
        return LEVEL_BREACHED;
    }
    if clock.target_minutes == 0 {
        return LEVEL_NORMAL;
    }
    let spent = (working.elapsed(clock.started_at, end).num_seconds()
        - i64::from(clock.paused_minutes) * 60)
        .max(0);
    let percent = spent * 100 / (i64::from(clock.target_minutes) * 60);
    if percent >= i64::from(clock.critical_percent) {
        LEVEL_CRITICAL
    } else if percent >= i64::from(clock.warning_percent) {
        LEVEL_WARNING
    } else {
        LEVEL_NORMAL
    }
}

pub(crate) fn start(
    working: &WorkingTime,
    policy: &Policy,
    record: &RecordRef,
    team: Option<Uuid>,
    paused: bool,
    now: DateTime<Utc>,
) -> Vec<Clock> {
    policy
        .targets
        .iter()
        .map(|target| {
            let mut clock = Clock {
                id: Uuid::now_v7(),
                policy_id: policy.id,
                record_type: record.record_type.as_str().to_owned(),
                record_id: record.record_id,
                metric: target.metric.clone(),
                target_minutes: target.minutes,
                warning_percent: target.warning_percent,
                critical_percent: target.critical_percent,
                calendar_id: policy.calendar_id,
                team_id: team,
                started_at: now,
                due_at: now,
                paused_at: paused.then_some(now),
                paused_minutes: 0,
                completed_at: None,
                state: if paused {
                    ClockState::Paused
                } else {
                    ClockState::Running
                },
                level: LEVEL_NORMAL.to_owned(),
                breach_announced: false,
            };
            clock.due_at = due_of(working, &clock);
            clock
        })
        .collect()
}

pub(crate) fn pause(clock: &mut Clock, now: DateTime<Utc>) -> bool {
    if clock.state != ClockState::Running {
        return false;
    }
    clock.state = ClockState::Paused;
    clock.paused_at = Some(now);
    true
}

pub(crate) fn resume(working: &WorkingTime, clock: &mut Clock, now: DateTime<Utc>) -> bool {
    if clock.state != ClockState::Paused {
        return false;
    }
    if let Some(paused_at) = clock.paused_at.take() {
        let paused = working.elapsed(paused_at, now).num_minutes().max(0);
        clock.paused_minutes += u32::try_from(paused).unwrap_or(u32::MAX);
    }
    clock.state = ClockState::Running;
    clock.due_at = due_of(working, clock);
    true
}

pub(crate) fn complete(
    working: &WorkingTime,
    clock: &mut Clock,
    now: DateTime<Utc>,
    canceled: bool,
) -> bool {
    if !clock.state.is_open() {
        return false;
    }
    resume(working, clock, now);
    clock.completed_at = Some(now);
    clock.state = if canceled {
        ClockState::Canceled
    } else if now <= clock.due_at {
        ClockState::Met
    } else {
        ClockState::Breached
    };
    clock.level = level(working, clock, now).to_owned();
    true
}

pub(crate) fn reopen(working: &WorkingTime, clock: &mut Clock, now: DateTime<Utc>) -> bool {
    if clock.state.is_open() {
        return false;
    }
    clock.completed_at = None;
    clock.state = ClockState::Running;
    clock.level = level(working, clock, now).to_owned();
    true
}

pub(crate) async fn announce(
    tx: &mut Tx,
    actor: Actor,
    clock: &mut Clock,
    previous_level: &str,
    now: DateTime<Utc>,
) -> Result<(), AppError> {
    let event = match clock.level.as_str() {
        LEVEL_BREACHED if !clock.breach_announced => {
            clock.breach_announced = true;
            SLA_BREACHED
        }
        LEVEL_WARNING | LEVEL_CRITICAL if clock.level != previous_level => SLA_WARNING,
        _ => return Ok(()),
    };
    let Ok(record_type) = RecordType::parse(clock.record_type.clone()) else {
        return Ok(());
    };
    MySqlEventPublisher::new()
        .publish(
            tx,
            DomainEvent::new(actor, event, now)
                .with_record(RecordRef::new(record_type, clock.record_id))
                .with_payload(json!({
                    "metric": clock.metric,
                    "level": clock.level,
                    "due_at": clock.due_at.to_rfc3339_opts(chrono::SecondsFormat::Micros, true),
                    "policy_id": clock.policy_id.to_string(),
                })),
        )
        .await
}

use std::collections::BTreeSet;

use aphel_sdk::calendar::CalendarSelector;
use aphel_sdk::calendar::working_time::{
    WeeklyHoursEntry, WorkingTime, business_week, parse_timezone, validate_weekly_hours,
};
use chrono::{DateTime, NaiveDate, Utc};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::domain::{BusinessCalendar, Closure, MAX_CALENDARS, MAX_CLOSURES, normalize_name};
use crate::store::CalendarStore;
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::audit::{DiffOptions, diff_values};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType, ensure_version};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::Permission;

pub(crate) const CALENDAR_NOT_FOUND: &str = "business_calendar_not_found";
pub(crate) const CALENDAR_NAME_TAKEN: &str = "business_calendar_name_taken";
pub(crate) const DEFAULT_REQUIRED: &str = "business_calendar_default_required";
pub(crate) const TOO_MANY_CALENDARS: &str = "too_many_business_calendars";

pub(crate) const CALENDAR_CREATED: &str = "business_calendar.created";
pub(crate) const CALENDAR_UPDATED: &str = "business_calendar.updated";
pub(crate) const CALENDAR_DELETED: &str = "business_calendar.deleted";

pub(crate) const CALENDAR_RECORD_TYPE: RecordType =
    RecordType::from_static("business_calendar.calendar");

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ClosureInput {
    pub(crate) date: String,
    pub(crate) name: String,
    pub(crate) yearly: bool,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct SaveCalendarCommand {
    pub(crate) name: Option<String>,
    pub(crate) timezone: Option<String>,
    pub(crate) weekly_hours: Option<Vec<WeeklyHoursEntry>>,
    pub(crate) closures: Option<Vec<ClosureInput>>,
    pub(crate) team_ids: Option<Vec<String>>,
    pub(crate) is_default: Option<bool>,
    pub(crate) ip: Option<String>,
    pub(crate) expected_updated_at: Option<DateTime<Utc>>,
}

fn not_found() -> AppError {
    AppError::not_found_code(CALENDAR_NOT_FOUND, "the business calendar was not found")
}

fn require_manage(ctx: &Ctx<'_>) -> Result<(), AppError> {
    ctx.scope.require(&Permission::SETTINGS_MANAGE).map(|_| ())
}

pub(crate) async fn list(ctx: &Ctx<'_>) -> Result<Vec<BusinessCalendar>, AppError> {
    CalendarStore::of(ctx).list().await
}

pub(crate) async fn get(ctx: &Ctx<'_>, id: &str) -> Result<BusinessCalendar, AppError> {
    let id = Uuid::parse_str(id.trim()).map_err(|_| not_found())?;
    CalendarStore::of(ctx).find(id).await?.ok_or_else(not_found)
}

pub(crate) fn closures(
    inputs: &[ClosureInput],
    violations: &mut Vec<FieldViolation>,
) -> Vec<Closure> {
    if inputs.len() > MAX_CLOSURES {
        violations.push(FieldViolation::new(
            "closures",
            format!("at most {MAX_CLOSURES} closed days"),
        ));
        return Vec::new();
    }
    let mut seen = BTreeSet::new();
    let mut closures = Vec::new();
    for (index, input) in inputs.iter().enumerate() {
        let field = format!("closures.{index}");
        let Ok(date) = NaiveDate::parse_from_str(input.date.trim(), "%Y-%m-%d") else {
            violations.push(FieldViolation::new(
                format!("{field}.date"),
                "must be a date as YYYY-MM-DD",
            ));
            continue;
        };
        let name = match normalize_name(&input.name) {
            Ok(name) => name,
            Err(message) => {
                violations.push(FieldViolation::new(format!("{field}.name"), message));
                continue;
            }
        };
        if !seen.insert(date) {
            violations.push(FieldViolation::new(
                format!("{field}.date"),
                "this date is already closed",
            ));
            continue;
        }
        closures.push(Closure {
            date,
            name,
            yearly: input.yearly,
        });
    }
    closures.sort_by_key(|closure| closure.date);
    closures
}

async fn team_ids(
    ctx: &Ctx<'_>,
    inputs: &[String],
    violations: &mut Vec<FieldViolation>,
) -> Result<Vec<Uuid>, AppError> {
    let mut ids = Vec::new();
    for (index, input) in inputs.iter().enumerate() {
        match Uuid::parse_str(input.trim()) {
            Ok(id) if !ids.contains(&id) => ids.push(id),
            Ok(_) => {}
            Err(_) => violations.push(FieldViolation::new(
                format!("team_ids.{index}"),
                "must be a team id",
            )),
        }
    }
    let existing = CalendarStore::of(ctx).existing_teams(&ids).await?;
    for (index, id) in ids.iter().enumerate() {
        if !existing.contains(id) {
            violations.push(FieldViolation::new(
                format!("team_ids.{index}"),
                "the team does not exist",
            ));
        }
    }
    Ok(ids)
}

async fn apply(
    ctx: &Ctx<'_>,
    mut calendar: BusinessCalendar,
    command: &SaveCalendarCommand,
) -> Result<BusinessCalendar, AppError> {
    let mut violations = Vec::new();
    if let Some(name) = &command.name {
        match normalize_name(name) {
            Ok(name) => calendar.name = name,
            Err(message) => violations.push(FieldViolation::new("name", message)),
        }
    }
    if let Some(timezone) = &command.timezone {
        match parse_timezone(timezone) {
            Some(timezone) => calendar.timezone = timezone,
            None => violations.push(FieldViolation::new(
                "timezone",
                "must be an IANA time zone such as America/Sao_Paulo",
            )),
        }
    }
    if let Some(weekly) = &command.weekly_hours {
        calendar.weekly = validate_weekly_hours("weekly_hours", weekly, &mut violations);
    }
    if let Some(inputs) = &command.closures {
        calendar.closures = closures(inputs, &mut violations);
    }
    if let Some(inputs) = &command.team_ids {
        calendar.team_ids = team_ids(ctx, inputs, &mut violations).await?;
    }
    if let Some(is_default) = command.is_default {
        calendar.is_default = is_default;
    }
    if !violations.is_empty() {
        return Err(AppError::invalid_fields(
            "invalid business calendar",
            violations,
        ));
    }
    if CalendarStore::of(ctx)
        .name_taken(&calendar.name, Some(calendar.id))
        .await?
    {
        return Err(AppError::conflict_code(
            CALENDAR_NAME_TAKEN,
            "another business calendar already has this name",
        ));
    }
    Ok(calendar)
}

pub(crate) async fn create(
    ctx: &Ctx<'_>,
    command: SaveCalendarCommand,
) -> Result<BusinessCalendar, AppError> {
    require_manage(ctx)?;
    let store = CalendarStore::of(ctx);
    let count = store.count().await?;
    if count >= MAX_CALENDARS {
        return Err(AppError::validation_code(
            TOO_MANY_CALENDARS,
            format!("an organization can have at most {MAX_CALENDARS} business calendars"),
        ));
    }
    if command.name.is_none() {
        return Err(AppError::invalid_fields(
            "invalid business calendar",
            vec![FieldViolation::new("name", "must not be empty")],
        ));
    }
    let now = ctx.now();
    let blank = BusinessCalendar {
        id: Uuid::now_v7(),
        name: String::new(),
        timezone: ctx.organization_timezone().await?,
        weekly: business_week(),
        closures: Vec::new(),
        team_ids: Vec::new(),
        is_default: count == 0,
        created_at: now,
        updated_at: now,
    };
    let mut calendar = apply(ctx, blank, &command).await?;
    calendar.is_default = calendar.is_default || count == 0;
    let mut tx = ctx.begin().await?;
    store.save(&mut tx, &calendar).await?;
    let changes = diff_values(
        &Value::Null,
        &json!(calendar.snapshot()),
        &DiffOptions::default(),
    )?;
    publish(
        ctx,
        &mut tx,
        &calendar,
        CALENDAR_CREATED,
        changes,
        command.ip,
    )
    .await?;
    tx.commit().await?;
    Ok(calendar)
}

pub(crate) async fn update(
    ctx: &Ctx<'_>,
    id: &str,
    command: SaveCalendarCommand,
) -> Result<BusinessCalendar, AppError> {
    require_manage(ctx)?;
    let current = get(ctx, id).await?;
    ensure_version(command.expected_updated_at, current.updated_at)?;
    if current.is_default && command.is_default == Some(false) {
        return Err(AppError::validation_code(
            DEFAULT_REQUIRED,
            "choose another calendar as the default instead",
        ));
    }
    let mut calendar = apply(ctx, current.clone(), &command).await?;
    calendar.updated_at = ctx.now();
    let changes = diff_values(
        &json!(current.snapshot()),
        &json!(calendar.snapshot()),
        &DiffOptions::default(),
    )?;
    if changes.is_empty() {
        return Ok(current);
    }
    let mut tx = ctx.begin().await?;
    CalendarStore::of(ctx).save(&mut tx, &calendar).await?;
    publish(
        ctx,
        &mut tx,
        &calendar,
        CALENDAR_UPDATED,
        changes,
        command.ip,
    )
    .await?;
    tx.commit().await?;
    Ok(calendar)
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: &str, ip: Option<String>) -> Result<(), AppError> {
    require_manage(ctx)?;
    let calendar = get(ctx, id).await?;
    if calendar.is_default {
        return Err(AppError::validation_code(
            DEFAULT_REQUIRED,
            "the default calendar cannot be deleted; choose another default first",
        ));
    }
    let changes = diff_values(
        &json!(calendar.snapshot()),
        &Value::Null,
        &DiffOptions::default(),
    )?;
    let mut tx = ctx.begin().await?;
    CalendarStore::of(ctx).delete(&mut tx, calendar.id).await?;
    publish(ctx, &mut tx, &calendar, CALENDAR_DELETED, changes, ip).await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn working_time(
    ctx: &Ctx<'_>,
    selector: CalendarSelector,
) -> Result<WorkingTime, AppError> {
    let store = CalendarStore::of(ctx);
    let chosen = match selector {
        CalendarSelector::Default => None,
        CalendarSelector::Calendar(id) => Some(id),
        CalendarSelector::Team(team_id) => store.for_team(team_id).await?,
    };
    let calendar = match chosen {
        Some(id) => match store.find(id).await? {
            Some(calendar) => Some(calendar),
            None => store.find_default().await?,
        },
        None => store.find_default().await?,
    };
    Ok(match calendar {
        Some(calendar) => calendar.working_time(),
        None => WorkingTime::new(ctx.organization_timezone().await?, business_week(), &[]),
    })
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    calendar: &BusinessCalendar,
    event_type: &'static str,
    changes: Vec<aphel_sdk::platform::application::shared::FieldChange>,
    ip: Option<String>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(CALENDAR_RECORD_TYPE, calendar.id),
            event_type,
            payload: json!({ "name": calendar.name, "is_default": calendar.is_default }),
            changes,
            ip,
        },
    )
    .await
}

use aphel_sdk::calendar::working_time::{
    ClosedDay, WeeklyHoursEntry, WeeklyInterval, WorkingTime, entries,
};
use chrono::{DateTime, NaiveDate, Utc};
use chrono_tz::Tz;
use serde::Serialize;
use uuid::Uuid;

pub(crate) const MAX_CALENDARS: usize = 50;
pub(crate) const MAX_CLOSURES: usize = 200;
pub(crate) const MAX_NAME_CHARS: usize = 120;

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub(crate) struct Closure {
    pub(crate) date: NaiveDate,
    pub(crate) name: String,
    pub(crate) yearly: bool,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct BusinessCalendar {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) timezone: Tz,
    pub(crate) weekly: Vec<WeeklyInterval>,
    pub(crate) closures: Vec<Closure>,
    pub(crate) team_ids: Vec<Uuid>,
    pub(crate) is_default: bool,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

#[derive(Serialize)]
pub(crate) struct CalendarSnapshot {
    name: String,
    timezone: String,
    weekly_hours: Vec<WeeklyHoursEntry>,
    closures: Vec<Closure>,
    team_ids: Vec<String>,
    is_default: bool,
}

impl BusinessCalendar {
    pub(crate) fn working_time(&self) -> WorkingTime {
        let closed: Vec<ClosedDay> = self
            .closures
            .iter()
            .map(|closure| ClosedDay {
                date: closure.date,
                yearly: closure.yearly,
            })
            .collect();
        WorkingTime::new(self.timezone, self.weekly.clone(), &closed)
    }

    pub(crate) fn snapshot(&self) -> CalendarSnapshot {
        CalendarSnapshot {
            name: self.name.clone(),
            timezone: self.timezone.name().to_owned(),
            weekly_hours: entries(&self.weekly),
            closures: self.closures.clone(),
            team_ids: self.team_ids.iter().map(ToString::to_string).collect(),
            is_default: self.is_default,
        }
    }
}

pub(crate) fn normalize_name(value: &str) -> Result<String, &'static str> {
    let name = value.split_whitespace().collect::<Vec<_>>().join(" ");
    if name.is_empty() {
        return Err("must not be empty");
    }
    if name.chars().count() > MAX_NAME_CHARS {
        return Err("must have at most 120 characters");
    }
    Ok(name)
}

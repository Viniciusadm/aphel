use std::collections::BTreeSet;

use chrono::{DateTime, Datelike, Duration, NaiveDate, NaiveTime, TimeZone, Utc};
use chrono_tz::Tz;
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

use crate::FieldViolation;

pub const MAX_WEEKLY_INTERVALS: usize = 28;
pub const MINUTES_PER_DAY: u16 = 24 * 60;
const DEFAULT_OPEN_MINUTE: u16 = 9 * 60;
const DEFAULT_CLOSE_MINUTE: u16 = 18 * 60;
const MAX_SEARCH_DAYS: i64 = 3 * 366;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub struct WeeklyHoursEntry {
    #[schema(minimum = 1, maximum = 7, example = 1)]
    pub weekday: u8,
    #[schema(example = "09:00")]
    pub start: String,
    #[schema(example = "18:00")]
    pub end: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
pub struct WeeklyInterval {
    pub weekday: u8,
    pub start_minute: u16,
    pub end_minute: u16,
}

impl WeeklyInterval {
    pub fn start_text(&self) -> String {
        clock_text(self.start_minute)
    }

    pub fn end_text(&self) -> String {
        clock_text(self.end_minute)
    }

    pub fn entry(&self) -> WeeklyHoursEntry {
        WeeklyHoursEntry {
            weekday: self.weekday,
            start: self.start_text(),
            end: self.end_text(),
        }
    }

    pub fn summary(&self) -> String {
        format!("{} {}-{}", self.weekday, self.start_text(), self.end_text())
    }
}

pub fn clock_text(minute: u16) -> String {
    format!("{:02}:{:02}", minute / 60, minute % 60)
}

pub fn parse_clock(value: &str) -> Option<u16> {
    let (hours, minutes) = value.trim().split_once(':')?;
    if hours.len() != 2 || minutes.len() != 2 {
        return None;
    }
    let hours: u16 = hours.parse().ok()?;
    let minutes: u16 = minutes.parse().ok()?;
    match (hours, minutes) {
        (24, 0) => Some(MINUTES_PER_DAY),
        (0..=23, 0..=59) => Some(hours * 60 + minutes),
        _ => None,
    }
}

pub fn business_week() -> Vec<WeeklyInterval> {
    (1..=5)
        .map(|weekday| WeeklyInterval {
            weekday,
            start_minute: DEFAULT_OPEN_MINUTE,
            end_minute: DEFAULT_CLOSE_MINUTE,
        })
        .collect()
}

pub fn entries(intervals: &[WeeklyInterval]) -> Vec<WeeklyHoursEntry> {
    intervals.iter().map(WeeklyInterval::entry).collect()
}

pub fn from_entries(entries: &[WeeklyHoursEntry]) -> Vec<WeeklyInterval> {
    entries
        .iter()
        .filter_map(|entry| {
            Some(WeeklyInterval {
                weekday: entry.weekday,
                start_minute: parse_clock(&entry.start)?,
                end_minute: parse_clock(&entry.end)?,
            })
        })
        .collect()
}

pub fn validate_weekly_hours(
    field: &str,
    inputs: &[WeeklyHoursEntry],
    violations: &mut Vec<FieldViolation>,
) -> Vec<WeeklyInterval> {
    if inputs.len() > MAX_WEEKLY_INTERVALS {
        violations.push(FieldViolation::new(
            field,
            format!("at most {MAX_WEEKLY_INTERVALS} intervals"),
        ));
        return Vec::new();
    }
    let mut intervals = Vec::new();
    for (index, input) in inputs.iter().enumerate() {
        let path = format!("{field}.{index}");
        if !(1..=7).contains(&input.weekday) {
            violations.push(FieldViolation::new(
                format!("{path}.weekday"),
                "must be between 1 (Monday) and 7 (Sunday)",
            ));
            continue;
        }
        let (Some(start_minute), Some(end_minute)) =
            (parse_clock(&input.start), parse_clock(&input.end))
        else {
            violations.push(FieldViolation::new(
                path,
                "start and end must be times in the HH:MM format",
            ));
            continue;
        };
        if start_minute >= end_minute {
            violations.push(FieldViolation::new(path, "end must be after start"));
            continue;
        }
        intervals.push(WeeklyInterval {
            weekday: input.weekday,
            start_minute,
            end_minute,
        });
    }
    intervals.sort_by_key(|interval| (interval.weekday, interval.start_minute));
    if intervals
        .windows(2)
        .any(|pair| pair[0].weekday == pair[1].weekday && pair[1].start_minute < pair[0].end_minute)
    {
        violations.push(FieldViolation::new(
            field,
            "intervals of the same weekday cannot overlap",
        ));
    }
    intervals
}

pub fn parse_timezone(value: &str) -> Option<Tz> {
    value.trim().parse().ok()
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub struct ClosedDay {
    pub date: NaiveDate,
    pub yearly: bool,
}

#[derive(Debug, Clone, PartialEq)]
pub struct WorkingTime {
    timezone: Tz,
    weekly: Vec<WeeklyInterval>,
    closed_dates: BTreeSet<NaiveDate>,
    closed_yearly: BTreeSet<(u32, u32)>,
}

impl WorkingTime {
    pub fn new(timezone: Tz, weekly: Vec<WeeklyInterval>, closed: &[ClosedDay]) -> Self {
        let mut weekly = weekly;
        weekly.sort_by_key(|interval| (interval.weekday, interval.start_minute));
        Self {
            timezone,
            weekly,
            closed_dates: closed
                .iter()
                .filter(|day| !day.yearly)
                .map(|day| day.date)
                .collect(),
            closed_yearly: closed
                .iter()
                .filter(|day| day.yearly)
                .map(|day| (day.date.month(), day.date.day()))
                .collect(),
        }
    }

    pub fn always_open(timezone: Tz) -> Self {
        Self::new(
            timezone,
            (1..=7)
                .map(|weekday| WeeklyInterval {
                    weekday,
                    start_minute: 0,
                    end_minute: MINUTES_PER_DAY,
                })
                .collect(),
            &[],
        )
    }

    pub fn closed_days(&self) -> Vec<ClosedDay> {
        self.closed_dates
            .iter()
            .map(|date| ClosedDay {
                date: *date,
                yearly: false,
            })
            .chain(self.closed_yearly.iter().filter_map(|(month, day)| {
                Some(ClosedDay {
                    date: NaiveDate::from_ymd_opt(2000, *month, *day)?,
                    yearly: true,
                })
            }))
            .collect()
    }

    pub fn closed_on(mut self, days: &[ClosedDay]) -> Self {
        for day in days {
            if day.yearly {
                self.closed_yearly
                    .insert((day.date.month(), day.date.day()));
            } else {
                self.closed_dates.insert(day.date);
            }
        }
        self
    }

    pub fn timezone(&self) -> Tz {
        self.timezone
    }

    pub fn weekly(&self) -> &[WeeklyInterval] {
        &self.weekly
    }

    pub fn is_closed_day(&self, date: NaiveDate) -> bool {
        self.closed_dates.contains(&date)
            || self.closed_yearly.contains(&(date.month(), date.day()))
    }

    pub fn local_date(&self, instant: DateTime<Utc>) -> NaiveDate {
        instant.with_timezone(&self.timezone).date_naive()
    }

    pub fn local_instant(&self, date: NaiveDate, minute: u16) -> Option<DateTime<Utc>> {
        let base = date.and_time(NaiveTime::MIN) + Duration::minutes(i64::from(minute));
        self.timezone
            .from_local_datetime(&base)
            .earliest()
            .map(|instant| instant.with_timezone(&Utc))
    }

    pub fn day_intervals(&self, date: NaiveDate) -> Vec<(DateTime<Utc>, DateTime<Utc>)> {
        if self.is_closed_day(date) {
            return Vec::new();
        }
        let weekday = u8::try_from(date.weekday().number_from_monday()).unwrap_or(0);
        self.weekly
            .iter()
            .filter(|interval| interval.weekday == weekday)
            .filter_map(|interval| {
                let open = self.local_instant(date, interval.start_minute)?;
                let close = self.local_instant(date, interval.end_minute)?;
                (open < close).then_some((open, close))
            })
            .collect()
    }

    pub fn open_between(
        &self,
        from: DateTime<Utc>,
        to: DateTime<Utc>,
    ) -> Vec<(DateTime<Utc>, DateTime<Utc>)> {
        if from >= to {
            return Vec::new();
        }
        let mut day = self.local_date(from).pred_opt().unwrap_or(NaiveDate::MIN);
        let last = self.local_date(to).succ_opt().unwrap_or(NaiveDate::MAX);
        let mut open = Vec::new();
        while day <= last {
            for (start, end) in self.day_intervals(day) {
                let start = start.max(from);
                let end = end.min(to);
                if start < end {
                    open.push((start, end));
                }
            }
            let Some(next) = day.succ_opt() else {
                break;
            };
            day = next;
        }
        open
    }

    pub fn elapsed(&self, from: DateTime<Utc>, to: DateTime<Utc>) -> Duration {
        self.open_between(from, to)
            .into_iter()
            .fold(Duration::zero(), |total, (start, end)| {
                total + (end - start)
            })
    }

    pub fn is_open(&self, at: DateTime<Utc>) -> bool {
        self.day_intervals(self.local_date(at))
            .into_iter()
            .any(|(start, end)| start <= at && at < end)
    }

    pub fn add(&self, start: DateTime<Utc>, amount: Duration) -> Option<DateTime<Utc>> {
        let mut remaining = amount.max(Duration::zero());
        let mut day = self.local_date(start).pred_opt()?;
        let last = day + Duration::days(MAX_SEARCH_DAYS);
        while day <= last {
            for (open, close) in self.day_intervals(day) {
                let open = open.max(start);
                if open >= close {
                    continue;
                }
                let available = close - open;
                if remaining <= available {
                    return Some(open + remaining);
                }
                remaining -= available;
            }
            day = day.succ_opt()?;
        }
        None
    }

    pub fn next_open(&self, at: DateTime<Utc>) -> Option<DateTime<Utc>> {
        self.add(at, Duration::zero())
    }

    pub fn next_day_open(&self, at: DateTime<Utc>) -> Option<DateTime<Utc>> {
        let tomorrow = self.local_date(at).succ_opt()?;
        self.next_open(super::local_midnight(self.timezone, tomorrow))
    }

    pub fn is_working_day(&self, date: NaiveDate) -> bool {
        let weekday = u8::try_from(date.weekday().number_from_monday()).unwrap_or(0);
        !self.is_closed_day(date)
            && self
                .weekly
                .iter()
                .any(|interval| interval.weekday == weekday)
    }

    pub fn add_working_days(&self, start: DateTime<Utc>, days: u32) -> Option<DateTime<Utc>> {
        let local = start.with_timezone(&self.timezone).naive_local();
        let mut date = local.date();
        let last = date + Duration::days(MAX_SEARCH_DAYS);
        let mut remaining = days;
        while remaining > 0 {
            date = date.succ_opt()?;
            if date > last {
                return None;
            }
            if self.is_working_day(date) {
                remaining -= 1;
            }
        }
        self.timezone
            .from_local_datetime(&date.and_time(local.time()))
            .earliest()
            .map(|instant| instant.with_timezone(&Utc))
    }
}

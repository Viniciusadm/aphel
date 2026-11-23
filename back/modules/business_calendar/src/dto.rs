use aphel_sdk::calendar::working_time::{WeeklyHoursEntry, entries};
use chrono::{DateTime, SecondsFormat, Utc};
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

use crate::domain::BusinessCalendar;
use crate::service::{ClosureInput, SaveCalendarCommand};

#[derive(Debug, Clone, Serialize, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct BusinessCalendarClosure {
    #[schema(example = "2026-12-25")]
    pub(crate) date: String,
    #[schema(example = "Natal")]
    pub(crate) name: String,
    #[serde(default)]
    pub(crate) yearly: bool,
}

#[derive(Debug, Default, Deserialize, ToSchema)]
#[serde(deny_unknown_fields)]
pub(crate) struct SaveBusinessCalendarRequest {
    #[schema(example = "Atendimento")]
    pub(crate) name: Option<String>,
    #[schema(example = "America/Sao_Paulo")]
    pub(crate) timezone: Option<String>,
    pub(crate) weekly_hours: Option<Vec<WeeklyHoursEntry>>,
    pub(crate) closures: Option<Vec<BusinessCalendarClosure>>,
    pub(crate) team_ids: Option<Vec<String>>,
    pub(crate) is_default: Option<bool>,
}

impl SaveBusinessCalendarRequest {
    pub(crate) fn into_command(
        self,
        ip: Option<String>,
        expected_updated_at: Option<DateTime<Utc>>,
    ) -> SaveCalendarCommand {
        SaveCalendarCommand {
            name: self.name,
            timezone: self.timezone,
            weekly_hours: self.weekly_hours,
            closures: self.closures.map(|closures| {
                closures
                    .into_iter()
                    .map(|closure| ClosureInput {
                        date: closure.date,
                        name: closure.name,
                        yearly: closure.yearly,
                    })
                    .collect()
            }),
            team_ids: self.team_ids,
            is_default: self.is_default,
            ip,
            expected_updated_at,
        }
    }
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct BusinessCalendarResponse {
    pub(crate) id: String,
    pub(crate) name: String,
    #[schema(example = "America/Sao_Paulo")]
    pub(crate) timezone: String,
    pub(crate) weekly_hours: Vec<WeeklyHoursEntry>,
    pub(crate) closures: Vec<BusinessCalendarClosure>,
    pub(crate) team_ids: Vec<String>,
    pub(crate) is_default: bool,
    pub(crate) created_at: String,
    pub(crate) updated_at: String,
}

impl From<BusinessCalendar> for BusinessCalendarResponse {
    fn from(calendar: BusinessCalendar) -> Self {
        Self {
            id: calendar.id.to_string(),
            name: calendar.name,
            timezone: calendar.timezone.name().to_owned(),
            weekly_hours: entries(&calendar.weekly),
            closures: calendar
                .closures
                .into_iter()
                .map(|closure| BusinessCalendarClosure {
                    date: closure.date.format("%Y-%m-%d").to_string(),
                    name: closure.name,
                    yearly: closure.yearly,
                })
                .collect(),
            team_ids: calendar.team_ids.iter().map(ToString::to_string).collect(),
            is_default: calendar.is_default,
            created_at: calendar
                .created_at
                .to_rfc3339_opts(SecondsFormat::Micros, true),
            updated_at: calendar
                .updated_at
                .to_rfc3339_opts(SecondsFormat::Micros, true),
        }
    }
}

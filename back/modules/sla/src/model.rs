use std::collections::BTreeMap;

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use uuid::Uuid;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Target {
    pub(crate) metric: String,
    pub(crate) minutes: u32,
    pub(crate) warning_percent: u8,
    pub(crate) critical_percent: u8,
}

#[derive(Debug, Clone)]
pub(crate) struct Policy {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) record_type: String,
    pub(crate) match_rules: BTreeMap<String, Vec<String>>,
    pub(crate) calendar_id: Option<Uuid>,
    pub(crate) paused_stage_ids: Vec<Uuid>,
    pub(crate) targets: Vec<Target>,
    pub(crate) position: i32,
    pub(crate) is_active: bool,
    pub(crate) created_at: DateTime<Utc>,
    pub(crate) updated_at: DateTime<Utc>,
}

impl Policy {
    pub(crate) fn matches(&self, value: impl Fn(&str) -> Option<String>) -> bool {
        self.match_rules.iter().all(|(field, accepted)| {
            accepted.is_empty() || value(field).is_some_and(|value| accepted.contains(&value))
        })
    }

    pub(crate) fn pauses_on(&self, stage: Option<Uuid>) -> bool {
        stage.is_some_and(|stage| self.paused_stage_ids.contains(&stage))
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum ClockState {
    Running,
    Paused,
    Met,
    Breached,
    Canceled,
}

impl ClockState {
    pub(crate) fn as_str(self) -> &'static str {
        match self {
            Self::Running => "running",
            Self::Paused => "paused",
            Self::Met => "met",
            Self::Breached => "breached",
            Self::Canceled => "canceled",
        }
    }

    pub(crate) fn parse(value: &str) -> Option<Self> {
        [
            Self::Running,
            Self::Paused,
            Self::Met,
            Self::Breached,
            Self::Canceled,
        ]
        .into_iter()
        .find(|state| state.as_str() == value)
    }

    pub(crate) fn is_open(self) -> bool {
        matches!(self, Self::Running | Self::Paused)
    }
}

#[derive(Debug, Clone)]
pub(crate) struct Clock {
    pub(crate) id: Uuid,
    pub(crate) policy_id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: Uuid,
    pub(crate) metric: String,
    pub(crate) target_minutes: u32,
    pub(crate) warning_percent: u8,
    pub(crate) critical_percent: u8,
    pub(crate) calendar_id: Option<Uuid>,
    pub(crate) team_id: Option<Uuid>,
    pub(crate) started_at: DateTime<Utc>,
    pub(crate) due_at: DateTime<Utc>,
    pub(crate) paused_at: Option<DateTime<Utc>>,
    pub(crate) paused_minutes: u32,
    pub(crate) completed_at: Option<DateTime<Utc>>,
    pub(crate) state: ClockState,
    pub(crate) level: String,
    pub(crate) breach_announced: bool,
}

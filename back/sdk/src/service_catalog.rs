use std::sync::Arc;

use async_trait::async_trait;
use uuid::Uuid;

use aphel_kernel::database::Db;

use crate::{AppError, Ctx};

pub const KEY: &str = "service_catalog";
pub const SERVICE: &str = "service_catalog.service";
pub const READ: &str = "service_catalog.read";
pub const MANAGE: &str = "service_catalog.manage";
pub const AUDIENCE_CUSTOMER: &str = "customer";
pub const AUDIENCE_INTERNAL: &str = "internal";
pub const AUDIENCE_BOTH: &str = "both";
pub const EXECUTION_MANUAL: &str = "manual";
pub const EXECUTION_ASSISTED: &str = "assisted";
pub const EXECUTION_AUTONOMOUS: &str = "autonomous";

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CatalogService {
    pub id: Uuid,
    pub name: String,
    pub description: Option<String>,
    pub team_id: Option<Uuid>,
    pub default_priority: String,
    pub execution_mode: String,
    pub required_info: Vec<String>,
    pub ai_instructions: Option<String>,
    pub customer_requestable: bool,
    pub audience: String,
    pub tasks: Vec<String>,
    pub archived: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ServiceTask {
    pub key: String,
    pub title: String,
    pub due_in_days: Option<u32>,
    pub ai_can_complete: bool,
}

const AI_MARKERS: [&str; 2] = ["[ia]", "[ai]"];
const DAY_UNITS: [&str; 5] = ["dias", "dia", "days", "day", "d"];
const MAX_DUE_DAYS: u32 = 365;

fn strip_marker(line: &str) -> (bool, &str) {
    let lower = line.to_lowercase();
    AI_MARKERS
        .iter()
        .find(|marker| lower.starts_with(*marker))
        .map_or((false, line), |marker| {
            (true, line[marker.len()..].trim_start())
        })
}

fn strip_due(line: &str) -> (Option<u32>, &str) {
    let Some(inner) = line
        .strip_suffix(')')
        .and_then(|rest| rest.rfind('(').map(|open| (open, &rest[open + 1..])))
    else {
        return (None, line);
    };
    let (open, inner) = inner;
    let inner = inner.trim().to_lowercase();
    let digits: String = inner.chars().take_while(char::is_ascii_digit).collect();
    let unit = inner[digits.len()..].trim();
    match digits.parse::<u32>() {
        Ok(days) if DAY_UNITS.contains(&unit) && days <= MAX_DUE_DAYS => {
            (Some(days), line[..open].trim_end())
        }
        _ => (None, line),
    }
}

pub fn task_key(title: &str) -> String {
    crate::text::fold(title)
        .chars()
        .map(|c| if c.is_alphanumeric() { c } else { '_' })
        .collect::<String>()
        .split('_')
        .filter(|part| !part.is_empty())
        .collect::<Vec<_>>()
        .join("_")
}

pub fn parse_task(line: &str) -> Option<ServiceTask> {
    let (ai_can_complete, rest) = strip_marker(line.trim());
    let (due_in_days, title) = strip_due(rest.trim());
    let title = title.trim();
    if title.is_empty() {
        return None;
    }
    Some(ServiceTask {
        key: task_key(title),
        title: title.to_owned(),
        due_in_days,
        ai_can_complete,
    })
}

impl CatalogService {
    pub fn serves(&self, internal: bool) -> bool {
        match self.audience.as_str() {
            AUDIENCE_INTERNAL => internal,
            AUDIENCE_BOTH => true,
            _ => !internal,
        }
    }

    pub fn task_templates(&self) -> Vec<ServiceTask> {
        let mut seen = std::collections::BTreeSet::new();
        self.tasks
            .iter()
            .filter_map(|line| parse_task(line))
            .filter(|task| !task.key.is_empty() && seen.insert(task.key.clone()))
            .collect()
    }
}

#[async_trait]
pub trait ServiceCatalog: Send + Sync {
    async fn find(&self, pool: &Db, id: Uuid) -> Result<Option<CatalogService>, AppError>;
    async fn active(&self, pool: &Db) -> Result<Vec<CatalogService>, AppError>;
}

pub fn catalog(ctx: &Ctx<'_>) -> Option<Arc<dyn ServiceCatalog>> {
    ctx.services().get::<dyn ServiceCatalog>()
}

pub fn catalog_in(services: &aphel_kernel::modules::Services) -> Option<Arc<dyn ServiceCatalog>> {
    services.get::<dyn ServiceCatalog>()
}

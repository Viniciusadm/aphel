use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use chrono_tz::Tz;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::domain::{BusinessCalendar, Closure, MAX_CALENDARS, normalize_name};
use crate::service::{ClosureInput, closures};
use crate::store::CalendarStore;
use aphel_kernel::errors::AppError;
use aphel_sdk::calendar::working_time::{
    WeeklyHoursEntry, entries, parse_timezone, validate_weekly_hours,
};
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, KeyedItem, PackageIssue, PlanAction, PlanChange, PlanItem,
    assign_keys, package_reference_keys, parse_section, reference_keys,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::text::fold;

pub(crate) const CALENDARS_SECTION: &str = "business_calendars";
pub(crate) const CALENDAR_KIND: ConfigReferenceKind =
    ConfigReferenceKind::new("business_calendar.calendar");
const TEAM_KIND: ConfigReferenceKind = ConfigReferenceKind::new("teams.team");
const CALENDAR_ITEM: &str = "business_calendar";
const NAME_TAKEN: &str = "business_calendar_name_taken";

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageClosure {
    date: String,
    name: String,
    #[serde(default)]
    yearly: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageCalendar {
    pub(crate) key: String,
    name: String,
    timezone: String,
    weekly_hours: Vec<WeeklyHoursEntry>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    closures: Vec<PackageClosure>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    teams: Vec<String>,
    #[serde(default)]
    default: bool,
}

struct CalendarPlan {
    item: PlanItem,
    calendar: BusinessCalendar,
    teams: Vec<String>,
    key: String,
}

pub(crate) struct CalendarsSection {
    store: CalendarStore,
    keys: ConfigKeyClient,
    pool: Db,
}

fn closure_inputs(entries: &[PackageClosure]) -> Vec<ClosureInput> {
    entries
        .iter()
        .map(|closure| ClosureInput {
            date: closure.date.clone(),
            name: closure.name.clone(),
            yearly: closure.yearly,
        })
        .collect()
}

fn unique_keys(values: &[String]) -> Vec<String> {
    values
        .iter()
        .map(|value| value.trim().to_owned())
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect()
}

fn snapshot(calendar: &BusinessCalendar, teams: &[String]) -> Vec<(String, Value)> {
    let closures: Vec<Value> = calendar
        .closures
        .iter()
        .map(|closure| {
            json!({
                "date": closure.date.format("%Y-%m-%d").to_string(),
                "name": closure.name,
                "yearly": closure.yearly,
            })
        })
        .collect();
    vec![
        ("name".to_owned(), json!(calendar.name)),
        ("timezone".to_owned(), json!(calendar.timezone.name())),
        ("weekly_hours".to_owned(), json!(entries(&calendar.weekly))),
        ("closures".to_owned(), json!(closures)),
        ("teams".to_owned(), json!(teams)),
        ("default".to_owned(), json!(calendar.is_default)),
    ]
}

fn parse(content: &Value) -> Result<Vec<PackageCalendar>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

fn team_id(
    context: &ApplyContext,
    stored: &HashMap<String, Uuid>,
    key: &str,
) -> Result<Uuid, AppError> {
    context
        .resolved(TEAM_KIND, key)
        .or_else(|| stored.get(key).copied())
        .ok_or_else(|| {
            AppError::Validation(format!(
                "the business calendar references the team {key}, which was not applied"
            ))
        })
}

impl CalendarsSection {
    pub(crate) fn new(pool: Db) -> Self {
        Self {
            store: CalendarStore::new(pool.clone()),
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
        }
    }

    async fn keyed(&self) -> Result<Vec<(BusinessCalendar, KeyedItem)>, AppError> {
        let mut calendars = self.store.list().await?;
        calendars.sort_by(|left, right| {
            left.created_at
                .cmp(&right.created_at)
                .then(left.id.cmp(&right.id))
        });
        let stored = self.keys.keys(CALENDAR_KIND).await?;
        let keyed = assign_keys(
            calendars
                .iter()
                .map(|calendar| (calendar.id, calendar.name.as_str())),
            &stored,
        );
        Ok(calendars.into_iter().zip(keyed).collect())
    }

    async fn team_keys(&self) -> Result<HashMap<Uuid, String>, AppError> {
        reference_keys(&self.pool, TEAM_KIND).await
    }

    async fn reconcile(
        &self,
        package: &[PackageCalendar],
        at: DateTime<Utc>,
    ) -> Result<Vec<CalendarPlan>, AppError> {
        let existing = self.keyed().await?;
        let team_keys = self.team_keys().await?;
        let mut has_default = existing.iter().any(|(calendar, _)| calendar.is_default);
        let mut plans = Vec::new();
        for entry in package {
            let mut violations = Vec::new();
            let name = normalize_name(&entry.name).unwrap_or_else(|_| entry.name.trim().to_owned());
            let timezone: Option<Tz> = parse_timezone(&entry.timezone);
            let weekly =
                validate_weekly_hours("weekly_hours", &entry.weekly_hours, &mut violations);
            let closed: Vec<Closure> = closures(&closure_inputs(&entry.closures), &mut violations);
            let teams = unique_keys(&entry.teams);
            let item = PlanItem::new(
                CALENDARS_SECTION,
                CALENDAR_ITEM,
                entry.key.clone(),
                name.clone(),
            );
            let name_owner = existing.iter().any(|(calendar, keyed)| {
                keyed.key != entry.key && fold(&calendar.name) == fold(&name)
            });
            let conflict = |item: PlanItem, changes: Vec<PlanChange>| {
                item.conflicting(
                    changes,
                    NAME_TAKEN,
                    format!("the organization already has another business calendar named {name}"),
                    false,
                )
            };
            match existing.iter().find(|(_, keyed)| keyed.key == entry.key) {
                None => {
                    let is_default = entry.default || !has_default;
                    has_default |= is_default;
                    let created = BusinessCalendar {
                        id: Uuid::now_v7(),
                        name: name.clone(),
                        timezone: timezone.unwrap_or(chrono_tz::UTC),
                        weekly,
                        closures: closed,
                        team_ids: Vec::new(),
                        is_default,
                        created_at: at,
                        updated_at: at,
                    };
                    let changes: Vec<PlanChange> = snapshot(&created, &teams)
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect();
                    plans.push(CalendarPlan {
                        item: if name_owner {
                            conflict(item, changes)
                        } else {
                            item.created(changes)
                        },
                        calendar: created,
                        teams,
                        key: entry.key.clone(),
                    });
                }
                Some((current, _)) => {
                    let current_teams: Vec<String> = current
                        .team_ids
                        .iter()
                        .map(|id| team_keys.get(id).cloned().unwrap_or_else(|| id.to_string()))
                        .collect::<BTreeSet<_>>()
                        .into_iter()
                        .collect();
                    let updated = BusinessCalendar {
                        name: name.clone(),
                        timezone: timezone.unwrap_or(current.timezone),
                        weekly,
                        closures: closed,
                        is_default: current.is_default || entry.default,
                        updated_at: at,
                        ..current.clone()
                    };
                    let changes = diff(
                        &snapshot(current, &current_teams),
                        &snapshot(&updated, &teams),
                    );
                    plans.push(CalendarPlan {
                        item: if name_owner && updated.name != current.name {
                            conflict(item, changes)
                        } else {
                            item.compared(changes)
                        },
                        calendar: updated,
                        teams,
                        key: entry.key.clone(),
                    });
                }
            }
        }
        Ok(plans)
    }
}

#[async_trait]
impl ConfigSection<Tx> for CalendarsSection {
    fn key(&self) -> &'static str {
        CALENDARS_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let team_keys = self.team_keys().await?;
        let calendars: Vec<PackageCalendar> = self
            .keyed()
            .await?
            .into_iter()
            .map(|(calendar, keyed)| PackageCalendar {
                key: keyed.key,
                name: calendar.name,
                timezone: calendar.timezone.name().to_owned(),
                weekly_hours: entries(&calendar.weekly),
                closures: calendar
                    .closures
                    .iter()
                    .map(|closure| PackageClosure {
                        date: closure.date.format("%Y-%m-%d").to_string(),
                        name: closure.name.clone(),
                        yearly: closure.yearly,
                    })
                    .collect(),
                teams: unique_keys(
                    &calendar
                        .team_ids
                        .iter()
                        .filter_map(|id| team_keys.get(id).cloned())
                        .collect::<Vec<_>>(),
                ),
                default: calendar.is_default,
            })
            .collect();
        Ok(Some(json!(calendars)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let calendars: Vec<PackageCalendar> = match parse_section(content) {
            Ok(calendars) => calendars,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        let existing = self.keyed().await?;
        let new_count = calendars
            .iter()
            .filter(|entry| !existing.iter().any(|(_, keyed)| keyed.key == entry.key))
            .count();
        if existing.len() + new_count > MAX_CALENDARS {
            issues.push(PackageIssue::new(
                "",
                "too_many_business_calendars",
                format!("an organization can have at most {MAX_CALENDARS} business calendars"),
            ));
        }
        if calendars.iter().filter(|entry| entry.default).count() > 1 {
            issues.push(PackageIssue::new(
                "",
                "multiple_default_calendars",
                "only one business calendar can be the default",
            ));
        }
        let known_teams: BTreeSet<String> = package_reference_keys(package, TEAM_KIND)
            .into_iter()
            .chain(self.team_keys().await?.into_values())
            .collect();
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        let mut assigned = BTreeSet::new();
        for (index, entry) in calendars.iter().enumerate() {
            let path = |field: &str| format!("{index}.{field}");
            check_key(&entry.key, &path("key"), &mut keys, &mut issues);
            match normalize_name(&entry.name) {
                Err(message) => {
                    issues.push(PackageIssue::new(path("name"), "invalid_name", message))
                }
                Ok(name) if !names.insert(fold(&name)) => issues.push(PackageIssue::new(
                    path("name"),
                    "duplicated_name",
                    "is declared more than once",
                )),
                Ok(_) => {}
            }
            if parse_timezone(&entry.timezone).is_none() {
                issues.push(PackageIssue::new(
                    path("timezone"),
                    "invalid_timezone",
                    "must be an IANA time zone such as America/Sao_Paulo",
                ));
            }
            let mut violations = Vec::new();
            validate_weekly_hours("weekly_hours", &entry.weekly_hours, &mut violations);
            closures(&closure_inputs(&entry.closures), &mut violations);
            for violation in violations {
                issues.push(PackageIssue::new(
                    format!("{index}.{}", violation.field),
                    "invalid_value",
                    violation.message,
                ));
            }
            for (team_index, team) in entry.teams.iter().enumerate() {
                let team = team.trim();
                let team_path = format!("{index}.teams.{team_index}");
                if !known_teams.contains(team) {
                    issues.push(PackageIssue::new(
                        team_path,
                        "unknown_team",
                        "must be the key of a team in the package or in the organization",
                    ));
                } else if !assigned.insert(team.to_owned()) {
                    issues.push(PackageIssue::new(
                        team_path,
                        "team_in_several_calendars",
                        "a team can follow only one business calendar",
                    ));
                }
            }
        }
        Ok(issues)
    }

    async fn plan(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PlanItem>, AppError> {
        Ok(self
            .reconcile(&parse(content)?, DateTime::<Utc>::UNIX_EPOCH)
            .await?
            .into_iter()
            .map(|plan| plan.item)
            .collect())
    }

    async fn apply(
        &self,
        tx: &mut Tx,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
        decisions: &Decisions,
        context: &mut ApplyContext,
    ) -> Result<(), AppError> {
        let stored_teams: HashMap<String, Uuid> = self
            .team_keys()
            .await?
            .into_iter()
            .map(|(id, key)| (key, id))
            .collect();
        for mut plan in self.reconcile(&parse(content)?, context.at).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                plan.calendar.team_ids = plan
                    .teams
                    .iter()
                    .map(|key| team_id(context, &stored_teams, key))
                    .collect::<Result<_, _>>()?;
                self.store.save(tx, &plan.calendar).await?;
            }
            self.keys
                .assign(tx, CALENDAR_KIND, plan.calendar.id, &plan.key)
                .await?;
            context.resolve(CALENDAR_KIND, &plan.key, plan.calendar.id);
        }
        Ok(())
    }
}

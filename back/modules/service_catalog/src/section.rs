use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, KeyedItem, PackageIssue, PlanAction, PlanChange, PlanItem,
    assign_keys, package_reference_keys, parse_section, reference_keys,
};
use aphel_sdk::platform::application::fields::builtin::{PRIORITIES, PRIORITY_NORMAL};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::service_catalog::{
    AUDIENCE_BOTH, AUDIENCE_CUSTOMER, AUDIENCE_INTERNAL, CatalogService, EXECUTION_ASSISTED,
    EXECUTION_AUTONOMOUS, EXECUTION_MANUAL, SERVICE,
};
use aphel_sdk::text::fold;

pub(crate) const SERVICES_SECTION: &str = "services";
pub(crate) const SERVICE_KIND: ConfigReferenceKind = ConfigReferenceKind::new(SERVICE);
const TEAM_KIND: ConfigReferenceKind = ConfigReferenceKind::new("teams.team");
const SERVICE_ITEM: &str = "service";
const EXECUTION_MODES: [&str; 3] = [EXECUTION_MANUAL, EXECUTION_ASSISTED, EXECUTION_AUTONOMOUS];
const AUDIENCES: [&str; 3] = [AUDIENCE_CUSTOMER, AUDIENCE_INTERNAL, AUDIENCE_BOTH];
const MAX_SERVICES: usize = 500;
const MAX_NAME_CHARS: usize = 160;
const MAX_TEXT_CHARS: usize = 20_000;
const MAX_REQUIRED_INFO: usize = 50;
const MAX_REQUIRED_INFO_CHARS: usize = 300;

fn default_priority() -> String {
    PRIORITY_NORMAL.to_owned()
}

fn default_audience() -> String {
    AUDIENCE_CUSTOMER.to_owned()
}

fn is_default_audience(audience: &String) -> bool {
    audience == AUDIENCE_CUSTOMER
}

fn default_execution_mode() -> String {
    EXECUTION_MANUAL.to_owned()
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageService {
    pub(crate) key: String,
    name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    description: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    team: Option<String>,
    #[serde(default = "default_priority")]
    default_priority: String,
    #[serde(default = "default_execution_mode")]
    execution_mode: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    required_info: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    tasks: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    ai_instructions: Option<String>,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    customer_requestable: bool,
    #[serde(
        default = "default_audience",
        skip_serializing_if = "is_default_audience"
    )]
    audience: String,
}

struct ServicePlan {
    item: PlanItem,
    service: CatalogService,
    team: Option<String>,
    is_new: bool,
    key: String,
}

pub(crate) struct ServicesSection {
    pool: Db,
    keys: ConfigKeyClient,
}

fn text(value: Option<&str>) -> Option<String> {
    value
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
}

fn lines(values: &[String]) -> Vec<String> {
    values
        .iter()
        .flat_map(|value| value.lines())
        .map(str::trim)
        .filter(|line| !line.is_empty())
        .map(str::to_owned)
        .collect()
}

fn snapshot(service: &CatalogService, team: Option<&str>) -> Vec<(String, Value)> {
    vec![
        ("name".to_owned(), json!(service.name)),
        ("description".to_owned(), json!(service.description)),
        ("team".to_owned(), json!(team)),
        (
            "default_priority".to_owned(),
            json!(service.default_priority),
        ),
        ("execution_mode".to_owned(), json!(service.execution_mode)),
        ("required_info".to_owned(), json!(service.required_info)),
        ("tasks".to_owned(), json!(service.tasks)),
        ("ai_instructions".to_owned(), json!(service.ai_instructions)),
        (
            "customer_requestable".to_owned(),
            json!(service.customer_requestable),
        ),
        ("audience".to_owned(), json!(service.audience)),
        ("archived".to_owned(), json!(service.archived)),
    ]
}

fn parse(content: &Value) -> Result<Vec<PackageService>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

fn too_long(value: Option<&str>, max: usize) -> bool {
    value.is_some_and(|value| value.trim().chars().count() > max)
}

impl ServicesSection {
    pub(crate) fn new(pool: Db) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
        }
    }

    async fn keyed(&self) -> Result<Vec<(CatalogService, KeyedItem)>, AppError> {
        let services = store::all(&self.pool).await?;
        let stored = self.keys.keys(SERVICE_KIND).await?;
        let keyed = assign_keys(
            services
                .iter()
                .map(|service| (service.id, service.name.as_str())),
            &stored,
        );
        Ok(services.into_iter().zip(keyed).collect())
    }

    async fn team_keys(&self) -> Result<HashMap<Uuid, String>, AppError> {
        reference_keys(&self.pool, TEAM_KIND).await
    }

    async fn reconcile(&self, package: &[PackageService]) -> Result<Vec<ServicePlan>, AppError> {
        let existing = self.keyed().await?;
        let team_keys = self.team_keys().await?;
        let mut plans = Vec::new();
        for entry in package {
            let name = entry.name.trim().to_owned();
            let team = text(entry.team.as_deref());
            let item = PlanItem::new(
                SERVICES_SECTION,
                SERVICE_ITEM,
                entry.key.clone(),
                name.clone(),
            );
            let current = existing.iter().find(|(_, keyed)| keyed.key == entry.key);
            let proposed = CatalogService {
                id: current.map_or_else(Uuid::now_v7, |(service, _)| service.id),
                name,
                description: text(entry.description.as_deref()),
                team_id: current.and_then(|(service, _)| service.team_id),
                default_priority: entry.default_priority.trim().to_owned(),
                execution_mode: entry.execution_mode.trim().to_owned(),
                required_info: lines(&entry.required_info),
                tasks: lines(&entry.tasks),
                ai_instructions: text(entry.ai_instructions.as_deref()),
                customer_requestable: entry.customer_requestable,
                audience: entry.audience.trim().to_owned(),
                archived: false,
            };
            let plan = match current {
                None => ServicePlan {
                    item: item.created(
                        snapshot(&proposed, team.as_deref())
                            .into_iter()
                            .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                            .collect(),
                    ),
                    service: proposed,
                    team,
                    is_new: true,
                    key: entry.key.clone(),
                },
                Some((service, _)) => {
                    let current_team = service.team_id.map(|id| {
                        team_keys
                            .get(&id)
                            .cloned()
                            .unwrap_or_else(|| id.to_string())
                    });
                    ServicePlan {
                        item: item.compared(diff(
                            &snapshot(service, current_team.as_deref()),
                            &snapshot(&proposed, team.as_deref()),
                        )),
                        service: proposed,
                        team,
                        is_new: false,
                        key: entry.key.clone(),
                    }
                }
            };
            plans.push(plan);
        }
        Ok(plans)
    }
}

#[async_trait]
impl ConfigSection<Tx> for ServicesSection {
    fn key(&self) -> &'static str {
        SERVICES_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let team_keys = self.team_keys().await?;
        let services: Vec<PackageService> = self
            .keyed()
            .await?
            .into_iter()
            .filter(|(service, _)| !service.archived)
            .map(|(service, keyed)| PackageService {
                key: keyed.key,
                name: service.name,
                description: service.description,
                team: service.team_id.and_then(|id| team_keys.get(&id).cloned()),
                default_priority: service.default_priority,
                execution_mode: service.execution_mode,
                required_info: service.required_info,
                tasks: service.tasks,
                ai_instructions: service.ai_instructions,
                customer_requestable: service.customer_requestable,
                audience: service.audience,
            })
            .collect();
        Ok(Some(json!(services)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let services: Vec<PackageService> = match parse_section(content) {
            Ok(services) => services,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if services.len() > MAX_SERVICES {
            issues.push(PackageIssue::new(
                "",
                "too_many_services",
                format!("a package can have at most {MAX_SERVICES} services"),
            ));
        }
        let known_teams: BTreeSet<String> = package_reference_keys(package, TEAM_KIND)
            .into_iter()
            .chain(self.team_keys().await?.into_values())
            .collect();
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, entry) in services.iter().enumerate() {
            let path = |field: &str| format!("{index}.{field}");
            check_key(&entry.key, &path("key"), &mut keys, &mut issues);
            let name = entry.name.trim();
            let length = name.chars().count();
            if length == 0 || length > MAX_NAME_CHARS {
                issues.push(PackageIssue::new(
                    path("name"),
                    "invalid_name",
                    format!("must have between 1 and {MAX_NAME_CHARS} characters"),
                ));
            } else if !names.insert(fold(name)) {
                issues.push(PackageIssue::new(
                    path("name"),
                    "duplicated_name",
                    "is declared more than once",
                ));
            }
            for (field, value) in [
                ("description", entry.description.as_deref()),
                ("ai_instructions", entry.ai_instructions.as_deref()),
            ] {
                if too_long(value, MAX_TEXT_CHARS) {
                    issues.push(PackageIssue::new(
                        path(field),
                        "too_long",
                        format!("must have at most {MAX_TEXT_CHARS} characters"),
                    ));
                }
            }
            if let Some(team) = text(entry.team.as_deref())
                && !known_teams.contains(&team)
            {
                issues.push(PackageIssue::new(
                    path("team"),
                    "unknown_team",
                    "must be the key of a team in the package or in the organization",
                ));
            }
            if !PRIORITIES.contains(&entry.default_priority.trim()) {
                issues.push(PackageIssue::new(
                    path("default_priority"),
                    "invalid_priority",
                    format!("must be one of {}", PRIORITIES.join(", ")),
                ));
            }
            if !EXECUTION_MODES.contains(&entry.execution_mode.trim()) {
                issues.push(PackageIssue::new(
                    path("execution_mode"),
                    "invalid_execution_mode",
                    format!("must be one of {}", EXECUTION_MODES.join(", ")),
                ));
            }
            if !AUDIENCES.contains(&entry.audience.trim()) {
                issues.push(PackageIssue::new(
                    path("audience"),
                    "invalid_audience",
                    format!("must be one of {}", AUDIENCES.join(", ")),
                ));
            }
            let tasks = lines(&entry.tasks);
            if tasks.len() > MAX_REQUIRED_INFO
                || tasks
                    .iter()
                    .any(|line| line.chars().count() > MAX_REQUIRED_INFO_CHARS)
            {
                issues.push(PackageIssue::new(
                    path("tasks"),
                    "invalid_tasks",
                    format!(
                        "at most {MAX_REQUIRED_INFO} tasks of up to {MAX_REQUIRED_INFO_CHARS} characters"
                    ),
                ));
            }
            let required = lines(&entry.required_info);
            if required.len() > MAX_REQUIRED_INFO
                || required
                    .iter()
                    .any(|line| line.chars().count() > MAX_REQUIRED_INFO_CHARS)
            {
                issues.push(PackageIssue::new(
                    path("required_info"),
                    "invalid_required_info",
                    format!(
                        "at most {MAX_REQUIRED_INFO} items of up to {MAX_REQUIRED_INFO_CHARS} characters"
                    ),
                ));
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
            .reconcile(&parse(content)?)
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
        let at: DateTime<Utc> = context.at;
        for mut plan in self.reconcile(&parse(content)?).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                plan.service.team_id = match &plan.team {
                    Some(key) => Some(
                        context
                            .resolved(TEAM_KIND, key)
                            .or_else(|| stored_teams.get(key).copied())
                            .ok_or_else(|| {
                                AppError::Validation(format!(
                                    "the service {} references the team {key}, which was not applied",
                                    plan.key
                                ))
                            })?,
                    ),
                    None => None,
                };
                if plan.is_new {
                    store::insert(tx, &plan.service, at).await?;
                } else {
                    store::update(tx, &plan.service, at).await?;
                }
            }
            self.keys
                .assign(tx, SERVICE_KIND, plan.service.id, &plan.key)
                .await?;
            context.resolve(SERVICE_KIND, &plan.key, plan.service.id);
        }
        Ok(())
    }
}

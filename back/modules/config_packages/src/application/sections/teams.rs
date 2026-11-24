use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::domain::{NonEmptyString, TeamId};
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind, ConfigSection,
    Decisions, KeyedItem, PackageIssue, PlanAction, PlanChange, PlanItem, assign_keys,
    parse_section,
};
use aphel_sdk::platform::application::organization_admin::{
    ListWindow, TeamDraft, TeamMemberAssignment, TeamRepository, TeamView,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

pub const TEAMS_SECTION: &str = "teams";
pub const TEAM_KIND: &str = "teams.team";
const TEAM_ITEM: &str = "team";
const MAX_PACKAGE_TEAMS: usize = 200;
const MAX_TEAM_NAME: usize = 120;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct PackageTeam {
    pub key: String,
    pub name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub parent: Option<String>,
}

struct TeamPlan {
    item: PlanItem,
    id: Uuid,
    name: String,
    parent: Option<String>,
    current: Option<TeamView>,
    key: String,
}

pub struct TeamsSection<R, K> {
    teams: R,
    keys: K,
}

fn team_kind() -> ConfigReferenceKind {
    ConfigReferenceKind::new(TEAM_KIND)
}

impl<R, K> TeamsSection<R, K>
where
    R: TeamRepository<Tx = Tx>,
    K: ConfigKeyRepository<Tx = Tx>,
{
    pub fn new(teams: R, keys: K) -> Self {
        Self { teams, keys }
    }

    async fn keyed(&self) -> Result<Vec<(TeamView, KeyedItem)>, AppError> {
        let teams = self.teams.list(ListWindow::all()).await?.items;
        let stored = self.keys.keys(team_kind()).await?;
        let ids: Vec<(Uuid, &str)> = teams
            .iter()
            .filter_map(|team| Some((Uuid::parse_str(team.id.as_str()).ok()?, team.name.as_str())))
            .collect();
        let keyed = assign_keys(ids, &stored);
        Ok(teams
            .into_iter()
            .filter(|team| Uuid::parse_str(team.id.as_str()).is_ok())
            .zip(keyed)
            .collect())
    }

    async fn reconcile(&self, package: &[PackageTeam]) -> Result<Vec<TeamPlan>, AppError> {
        let existing = self.keyed().await?;
        let key_of = |id: &TeamId| {
            existing
                .iter()
                .find(|(team, _)| &team.id == id)
                .map(|(_, keyed)| keyed.key.clone())
        };
        let mut plans = Vec::new();
        for entry in ordered(package) {
            let name = entry.name.trim().to_owned();
            let item = PlanItem::new(TEAMS_SECTION, TEAM_ITEM, entry.key.clone(), name.clone());
            let proposed = snapshot(&name, entry.parent.as_deref());
            let name_owner = existing.iter().any(|(team, keyed)| {
                keyed.key != entry.key && team.name.to_lowercase() == name.to_lowercase()
            });
            match existing.iter().find(|(_, keyed)| keyed.key == entry.key) {
                None => {
                    let changes: Vec<PlanChange> = proposed
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect();
                    let item = if name_owner {
                        item.conflicting(
                            changes,
                            "team_name_taken",
                            format!("the organization already has another team named {name}"),
                            false,
                        )
                    } else {
                        item.created(changes)
                    };
                    plans.push(TeamPlan {
                        item,
                        id: Uuid::now_v7(),
                        name,
                        parent: entry.parent.clone(),
                        current: None,
                        key: entry.key.clone(),
                    });
                }
                Some((current, keyed)) => {
                    let parent = current.parent_team_id.as_ref().and_then(key_of);
                    let changes = diff(&snapshot(&current.name, parent.as_deref()), &proposed);
                    let item = if name_owner && current.name != name {
                        item.conflicting(
                            changes,
                            "team_name_taken",
                            format!("the organization already has another team named {name}"),
                            false,
                        )
                    } else {
                        item.compared(changes)
                    };
                    plans.push(TeamPlan {
                        item,
                        id: keyed.id,
                        name,
                        parent: entry.parent.clone(),
                        current: Some(current.clone()),
                        key: entry.key.clone(),
                    });
                }
            }
        }
        Ok(plans)
    }

    async fn parent_id(
        &self,
        key: &str,
        created: &HashMap<String, Uuid>,
        context: &ApplyContext,
    ) -> Result<Option<TeamId>, AppError> {
        let id = match created.get(key) {
            Some(id) => Some(*id),
            None => match context.resolved(team_kind(), key) {
                Some(id) => Some(id),
                None => self
                    .keys
                    .keys(team_kind())
                    .await?
                    .into_iter()
                    .find(|(_, known)| known == key)
                    .map(|(id, _)| id),
            },
        };
        Ok(id.and_then(|id| TeamId::new(id.to_string()).ok()))
    }
}

fn ordered(package: &[PackageTeam]) -> Vec<&PackageTeam> {
    let mut ordered: Vec<&PackageTeam> = Vec::new();
    let mut pending: Vec<&PackageTeam> = package.iter().collect();
    while !pending.is_empty() {
        let before = pending.len();
        pending.retain(|team| {
            let ready = team.parent.as_ref().is_none_or(|parent| {
                ordered.iter().any(|done| &done.key == parent)
                    || !package.iter().any(|other| &other.key == parent)
            });
            if ready {
                ordered.push(team);
            }
            !ready
        });
        if pending.len() == before {
            ordered.append(&mut pending);
        }
    }
    ordered
}

fn snapshot(name: &str, parent: Option<&str>) -> Vec<(String, Value)> {
    vec![
        ("name".to_owned(), json!(name)),
        ("parent".to_owned(), json!(parent)),
    ]
}

fn parse(content: &Value) -> Result<Vec<PackageTeam>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

#[async_trait]
impl<R, K> ConfigSection<Tx> for TeamsSection<R, K>
where
    R: TeamRepository<Tx = Tx>,
    K: ConfigKeyRepository<Tx = Tx>,
{
    fn key(&self) -> &'static str {
        TEAMS_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let keyed = self.keyed().await?;
        let teams: Vec<PackageTeam> = keyed
            .iter()
            .map(|(team, item)| PackageTeam {
                key: item.key.clone(),
                name: team.name.clone(),
                parent: team.parent_team_id.as_ref().and_then(|parent| {
                    keyed
                        .iter()
                        .find(|(other, _)| &other.id == parent)
                        .map(|(_, other)| other.key.clone())
                }),
            })
            .collect();
        Ok(Some(json!(teams)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let teams: Vec<PackageTeam> = match parse_section(content) {
            Ok(teams) => teams,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if teams.len() > MAX_PACKAGE_TEAMS {
            issues.push(PackageIssue::new(
                "",
                "too_many_teams",
                format!("a package can have at most {MAX_PACKAGE_TEAMS} teams"),
            ));
        }
        let existing: Vec<String> = self
            .keyed()
            .await?
            .into_iter()
            .map(|(_, keyed)| keyed.key)
            .collect();
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, team) in teams.iter().enumerate() {
            check_key(&team.key, &format!("{index}.key"), &mut keys, &mut issues);
            let name = team.name.trim();
            if name.is_empty() || name.chars().count() > MAX_TEAM_NAME {
                issues.push(PackageIssue::new(
                    format!("{index}.name"),
                    "invalid_name",
                    format!("write a name with 1 to {MAX_TEAM_NAME} characters"),
                ));
            } else if !names.insert(name.to_lowercase()) {
                issues.push(PackageIssue::new(
                    format!("{index}.name"),
                    "duplicated_name",
                    "is declared more than once",
                ));
            }
            if let Some(parent) = &team.parent {
                let known =
                    teams.iter().any(|other| &other.key == parent) || existing.contains(parent);
                if parent == &team.key || !known {
                    issues.push(PackageIssue::new(
                        format!("{index}.parent"),
                        "unknown_team",
                        "must be the key of another team in the package or in the organization",
                    ));
                }
            }
        }
        if ordered_has_cycle(&teams) {
            issues.push(PackageIssue::new(
                "",
                "team_cycle",
                "a team cannot be inside one of its own sub-teams",
            ));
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
        let mut created: HashMap<String, Uuid> = HashMap::new();
        for plan in self.reconcile(&parse(content)?).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                let parent_team_id = match &plan.parent {
                    Some(parent) => self.parent_id(parent, &created, context).await?,
                    None => None,
                };
                let members: Vec<TeamMemberAssignment> = plan
                    .current
                    .as_ref()
                    .map(|current| {
                        current
                            .members
                            .iter()
                            .map(|member| TeamMemberAssignment {
                                user_id: member.user_id.clone(),
                                is_manager: member.is_manager,
                            })
                            .collect()
                    })
                    .unwrap_or_default();
                let draft = TeamDraft {
                    name: NonEmptyString::new(plan.name.clone(), "name")?,
                    parent_team_id,
                    members,
                };
                let team_id = TeamId::new(plan.id.to_string())
                    .map_err(|_| AppError::Validation("invalid team id".to_owned()))?;
                match plan.current {
                    None => self.teams.create(tx, &team_id, draft).await?,
                    Some(_) => self.teams.update(tx, &team_id, draft).await?,
                }
            }
            self.keys
                .assign(tx, team_kind(), plan.id, &plan.key)
                .await?;
            context.resolve(team_kind(), &plan.key, plan.id);
            created.insert(plan.key, plan.id);
        }
        Ok(())
    }
}

fn ordered_has_cycle(teams: &[PackageTeam]) -> bool {
    teams.iter().any(|team| {
        let mut seen = BTreeSet::new();
        let mut current = team.parent.as_deref();
        while let Some(key) = current {
            if key == team.key || !seen.insert(key.to_owned()) {
                return true;
            }
            current = teams
                .iter()
                .find(|other| other.key == key)
                .and_then(|other| other.parent.as_deref());
        }
        false
    })
}

const TEAM_KINDS: &[ConfigReferenceKind] = &[ConfigReferenceKind::new(TEAM_KIND)];

pub struct TeamReferences;

#[async_trait]
impl aphel_sdk::configuration::ConfigurationReferences for TeamReferences {
    fn kinds(&self) -> &'static [ConfigReferenceKind] {
        TEAM_KINDS
    }

    fn package_keys(
        &self,
        package: &ConfigPackage,
        _kind: ConfigReferenceKind,
    ) -> BTreeSet<String> {
        package
            .section(TEAMS_SECTION)
            .and_then(|content| parse_section::<Vec<PackageTeam>>(content).ok())
            .unwrap_or_default()
            .into_iter()
            .map(|team| team.key)
            .collect()
    }

    async fn keys(
        &self,
        pool: &aphel_sdk::platform::database::Db,
        _kind: ConfigReferenceKind,
    ) -> Result<HashMap<Uuid, String>, AppError> {
        let section = TeamsSection::new(
            aphel_sdk::platform::infrastructure::repositories::MySqlTeamRepository::new(
                pool.clone(),
            ),
            aphel_sdk::configuration::ConfigKeyClient::new(pool.clone()),
        );
        Ok(section
            .keyed()
            .await?
            .into_iter()
            .map(|(_, keyed)| (keyed.id, keyed.key))
            .collect())
    }
}

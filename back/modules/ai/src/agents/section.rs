use std::collections::{BTreeSet, HashMap};
use std::sync::Arc;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::agents::model::{Agent, AgentInput};
use crate::agents::service::{build, check, snapshot};
use crate::agents::store;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::check_key;
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, ConfigurationReferences, Decisions, PackageIssue, PlanAction, PlanChange,
    PlanItem, UnavailableFields, assign_keys, parse_section,
};
use aphel_sdk::platform::application::fields::RecordTypeRegistry;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const AGENTS_SECTION: &str = "ai_agents";
pub(crate) const AGENT_KIND: ConfigReferenceKind = ConfigReferenceKind::new("ai_agents.agent");
const AGENT_ITEM: &str = "ai_agent";
const MAX_PACKAGE_AGENTS: usize = 100;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageAgent {
    key: String,
    name: String,
    record_type: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    instructions: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    conditions: Option<Value>,
    #[serde(default)]
    tools: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    success_conditions: Option<Value>,
    #[serde(default = "yes")]
    requires_approval: bool,
    #[serde(default = "crate::agents::model::default_approval_scope")]
    approval_scope: String,
    #[serde(default = "crate::agents::model::default_max_steps")]
    max_steps: u32,
    tier: String,
    #[serde(default)]
    position: i32,
    #[serde(default = "yes")]
    enabled: bool,
}

fn yes() -> bool {
    true
}

impl PackageAgent {
    fn input(&self) -> AgentInput {
        AgentInput {
            name: self.name.clone(),
            record_type: self.record_type.clone(),
            instructions: self.instructions.clone(),
            conditions: self.conditions.clone(),
            tools: self.tools.clone(),
            success_conditions: self.success_conditions.clone(),
            requires_approval: self.requires_approval,
            approval_scope: self.approval_scope.clone(),
            max_steps: self.max_steps,
            tier: self.tier.clone(),
            position: self.position,
            enabled: self.enabled,
            version: None,
        }
    }
}

fn properties(agent: &Agent) -> Vec<(String, Value)> {
    match snapshot(Some(agent)) {
        Value::Object(map) => map.into_iter().collect(),
        _ => Vec::new(),
    }
}

struct AgentPlan {
    item: PlanItem,
    agent: Agent,
    is_new: bool,
    key: String,
}

pub(crate) struct AgentsSection {
    pool: Db,
    registry: Arc<RecordTypeRegistry>,
    keys: ConfigKeyClient,
}

impl AgentsSection {
    pub(crate) fn new(pool: Db, registry: Arc<RecordTypeRegistry>) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
            registry,
        }
    }

    async fn reconcile(&self, package: &[PackageAgent]) -> Result<Vec<AgentPlan>, AppError> {
        let existing = keyed(&self.pool).await?;
        let mut plans = Vec::new();
        for entry in package {
            let current = existing.iter().find(|(_, key)| key == &entry.key);
            let name_owner = existing.iter().any(|(agent, key)| {
                key != &entry.key
                    && aphel_sdk::text::fold(&agent.name)
                        == aphel_sdk::text::fold(entry.name.trim())
            });
            let item = PlanItem::new(
                AGENTS_SECTION,
                AGENT_ITEM,
                entry.key.clone(),
                entry.name.trim().to_owned(),
            );
            match current {
                None => {
                    let agent = build(Uuid::now_v7(), entry.input(), 1);
                    let changes: Vec<PlanChange> = properties(&agent)
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect();
                    let item = if name_owner {
                        item.conflicting(
                            changes,
                            "ai_agent_name_taken",
                            format!("another agent is already named {}", agent.name),
                            false,
                        )
                    } else {
                        item.created(changes)
                    };
                    plans.push(AgentPlan {
                        item,
                        agent,
                        is_new: true,
                        key: entry.key.clone(),
                    });
                }
                Some((agent, _)) => {
                    let proposed = build(agent.id, entry.input(), agent.version);
                    let changes = aphel_sdk::configuration::sections::common::diff(
                        &properties(agent),
                        &properties(&proposed),
                    );
                    let item = if name_owner
                        && aphel_sdk::text::fold(&agent.name)
                            != aphel_sdk::text::fold(&proposed.name)
                    {
                        item.conflicting(
                            changes,
                            "ai_agent_name_taken",
                            format!("another agent is already named {}", proposed.name),
                            false,
                        )
                    } else {
                        item.compared(changes)
                    };
                    plans.push(AgentPlan {
                        item,
                        agent: proposed,
                        is_new: false,
                        key: entry.key.clone(),
                    });
                }
            }
        }
        Ok(plans)
    }
}

async fn keyed(pool: &Db) -> Result<Vec<(Agent, String)>, AppError> {
    let agents = store::agents(pool).await?;
    let stored = ConfigKeyClient::new(pool.clone()).keys(AGENT_KIND).await?;
    let keys = assign_keys(
        agents.iter().map(|agent| (agent.id, agent.name.as_str())),
        &stored,
    );
    Ok(agents
        .into_iter()
        .zip(keys.into_iter().map(|keyed| keyed.key))
        .collect())
}

fn parse(content: &Value) -> Result<Vec<PackageAgent>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

#[async_trait]
impl ConfigSection<Tx> for AgentsSection {
    fn key(&self) -> &'static str {
        AGENTS_SECTION
    }

    fn prune(&self, content: &mut Value, _unavailable: &UnavailableFields) -> Vec<String> {
        let available: Vec<&'static str> = aphel_sdk::platform::modules::app()
            .ai_tools()
            .iter()
            .map(|entry| entry.key)
            .collect();
        prune_tools(content, &available)
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let agents: Vec<PackageAgent> = keyed(&self.pool)
            .await?
            .into_iter()
            .map(|(agent, key)| PackageAgent {
                key,
                name: agent.name,
                record_type: agent.record_type,
                instructions: agent.instructions,
                conditions: agent.conditions,
                tools: agent.tools,
                success_conditions: agent.success_conditions,
                requires_approval: agent.requires_approval,
                approval_scope: agent.approval_scope,
                max_steps: agent.max_steps,
                tier: agent.tier,
                position: agent.position,
                enabled: agent.enabled,
            })
            .collect();
        Ok((!agents.is_empty()).then(|| json!(agents)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let package: Vec<PackageAgent> = match parse_section(content) {
            Ok(package) => package,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if package.len() > MAX_PACKAGE_AGENTS {
            issues.push(PackageIssue::new(
                "",
                "too_many_agents",
                format!("a package can have at most {MAX_PACKAGE_AGENTS} agents"),
            ));
        }
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, entry) in package.iter().enumerate() {
            check_key(&entry.key, &format!("{index}.key"), &mut keys, &mut issues);
            if !names.insert(entry.name.trim().to_lowercase()) {
                issues.push(PackageIssue::new(
                    format!("{index}.name"),
                    "duplicated_name",
                    "is declared more than once",
                ));
            }
            issues.extend(
                check(&self.registry, &entry.input())
                    .into_iter()
                    .map(|violation| {
                        PackageIssue::new(
                            format!("{index}.{}", violation.field),
                            "invalid_agent",
                            violation.message,
                        )
                    }),
            );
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
        for plan in self.reconcile(&parse(content)?).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                if plan.is_new {
                    store::insert_agent(tx, &plan.agent).await?;
                } else if !store::update_agent(tx, &plan.agent).await? {
                    return Err(AppError::conflict_code(
                        crate::agents::service::AGENT_CHANGED,
                        "someone changed this agent in the meantime; plan the package again",
                    ));
                }
            }
            self.keys
                .assign(tx, AGENT_KIND, plan.agent.id, &plan.key)
                .await?;
            context.resolve(AGENT_KIND, &plan.key, plan.agent.id);
        }
        Ok(())
    }
}

const KINDS: &[ConfigReferenceKind] = &[AGENT_KIND];

pub(crate) struct AgentReferences;

#[async_trait]
impl ConfigurationReferences for AgentReferences {
    fn kinds(&self) -> &'static [ConfigReferenceKind] {
        KINDS
    }

    fn package_keys(
        &self,
        package: &ConfigPackage,
        _kind: ConfigReferenceKind,
    ) -> BTreeSet<String> {
        package
            .section(AGENTS_SECTION)
            .and_then(|content| parse_section::<Vec<PackageAgent>>(content).ok())
            .unwrap_or_default()
            .into_iter()
            .map(|agent| agent.key)
            .collect()
    }

    async fn keys(
        &self,
        pool: &Db,
        _kind: ConfigReferenceKind,
    ) -> Result<HashMap<Uuid, String>, AppError> {
        Ok(keyed(pool)
            .await?
            .into_iter()
            .map(|(agent, key)| (agent.id, key))
            .collect())
    }
}

fn prune_tools(content: &mut Value, available: &[&str]) -> Vec<String> {
    let mut removed = Vec::new();
    for agent in content.as_array_mut().into_iter().flatten() {
        let key = agent
            .get("key")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        let Some(tools) = agent.get_mut("tools").and_then(Value::as_array_mut) else {
            continue;
        };
        tools.retain(|tool| match tool.as_str() {
            Some(tool) if !available.contains(&tool) => {
                removed.push(format!("{AGENTS_SECTION}.{key}.tools.{tool}"));
                false
            }
            _ => true,
        });
    }
    removed
}

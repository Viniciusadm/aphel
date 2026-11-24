use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::flows::{check_definition, clean};
use crate::model::{Flow, FlowDefinition};
use crate::store;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, PackageIssue, PlanAction, PlanChange, PlanItem, assign_keys,
    package_reference_keys, parse_section, reference_keys,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::text::fold;

pub(crate) const BOTS_SECTION: &str = "bots";
const FLOW_KIND: ConfigReferenceKind = ConfigReferenceKind::new("bots.flow");
const AGENT_KIND: ConfigReferenceKind = ConfigReferenceKind::new("ai_agents.agent");
const FLOW_ITEM: &str = "bot";
const MAX_PACKAGE_FLOWS: usize = 50;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageFlow {
    key: String,
    name: String,
    #[serde(default)]
    position: i32,
    #[serde(default = "yes")]
    enabled: bool,
    definition: Value,
}

fn yes() -> bool {
    true
}

fn agent_actions(definition: &mut Value) -> Vec<&mut serde_json::Map<String, Value>> {
    definition
        .get_mut("menus")
        .and_then(Value::as_array_mut)
        .into_iter()
        .flatten()
        .filter_map(|menu| menu.get_mut("options").and_then(Value::as_array_mut))
        .flatten()
        .filter_map(|option| option.get_mut("action").and_then(Value::as_object_mut))
        .filter(|action| action.get("type").and_then(Value::as_str) == Some("agent"))
        .collect()
}

fn to_package(definition: &FlowDefinition, agents: &HashMap<Uuid, String>) -> Value {
    let mut value = json!(definition);
    for action in agent_actions(&mut value) {
        let key = action
            .remove("agent_id")
            .and_then(|id| id.as_str().and_then(|id| Uuid::parse_str(id).ok()))
            .and_then(|id| agents.get(&id).cloned());
        action.insert("agent".to_owned(), json!(key));
    }
    value
}

fn from_package(
    definition: &Value,
    agent: &dyn Fn(&str) -> Option<Uuid>,
) -> Result<FlowDefinition, String> {
    let mut value = definition.clone();
    for action in agent_actions(&mut value) {
        let key = action
            .remove("agent")
            .and_then(|key| key.as_str().map(str::to_owned))
            .ok_or_else(|| "an option that talks with an agent needs the agent key".to_owned())?;
        let id = agent(&key).ok_or_else(|| {
            format!("{key} is not an AI agent of the package or the organization")
        })?;
        action.insert("agent_id".to_owned(), json!(id.to_string()));
    }
    serde_json::from_value::<FlowDefinition>(value)
        .map(clean)
        .map_err(|error| format!("the bot definition could not be read: {error}"))
}

fn snapshot(flow: &Flow, agents: &HashMap<Uuid, String>) -> Vec<(String, Value)> {
    vec![
        ("name".to_owned(), json!(flow.name)),
        ("position".to_owned(), json!(flow.position)),
        ("enabled".to_owned(), json!(flow.enabled)),
        (
            "definition".to_owned(),
            to_package(&flow.definition, agents),
        ),
    ]
}

struct FlowPlan {
    item: PlanItem,
    flow: Flow,
    is_new: bool,
    key: String,
}

pub(crate) struct FlowsSection {
    pool: Db,
    keys: ConfigKeyClient,
}

impl FlowsSection {
    pub(crate) fn new(pool: Db) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
        }
    }

    async fn keyed(&self) -> Result<Vec<(Flow, String)>, AppError> {
        let flows = store::flows(&self.pool).await?;
        let stored = self.keys.keys(FLOW_KIND).await?;
        let keys = assign_keys(
            flows.iter().map(|flow| (flow.id, flow.name.as_str())),
            &stored,
        );
        Ok(flows
            .into_iter()
            .zip(keys.into_iter().map(|keyed| keyed.key))
            .collect())
    }

    async fn agent_keys(&self) -> Result<HashMap<Uuid, String>, AppError> {
        reference_keys(&self.pool, AGENT_KIND).await
    }

    async fn reconcile(
        &self,
        package: &[PackageFlow],
        context: Option<&ApplyContext>,
    ) -> Result<Vec<FlowPlan>, AppError> {
        let existing = self.keyed().await?;
        let agents = self.agent_keys().await?;
        let mut names = agents.clone();
        if let Some(context) = context {
            for entry in package {
                let mut definition = entry.definition.clone();
                for action in agent_actions(&mut definition) {
                    if let Some(key) = action.get("agent").and_then(Value::as_str)
                        && let Some(id) = context.resolved(AGENT_KIND, key)
                    {
                        names.insert(id, key.to_owned());
                    }
                }
            }
        }
        let resolve = |key: &str| {
            context
                .and_then(|context| context.resolved(AGENT_KIND, key))
                .or_else(|| {
                    agents
                        .iter()
                        .find(|(_, known)| known.as_str() == key)
                        .map(|(id, _)| *id)
                })
                .or_else(|| context.is_none().then(Uuid::nil))
        };
        let mut plans = Vec::new();
        for entry in package {
            let definition =
                from_package(&entry.definition, &resolve).map_err(AppError::Validation)?;
            let current = existing.iter().find(|(_, key)| key == &entry.key);
            let item = PlanItem::new(
                BOTS_SECTION,
                FLOW_ITEM,
                entry.key.clone(),
                entry.name.trim().to_owned(),
            );
            let name_owner = existing.iter().any(|(flow, key)| {
                key != &entry.key && fold(&flow.name) == fold(entry.name.trim())
            });
            let flow = Flow {
                id: current.map_or_else(Uuid::now_v7, |(flow, _)| flow.id),
                name: entry.name.trim().to_owned(),
                channel_ids: current
                    .map(|(flow, _)| flow.channel_ids.clone())
                    .unwrap_or_default(),
                definition,
                position: entry.position,
                enabled: entry.enabled,
                version: current.map_or(1, |(flow, _)| flow.version),
            };
            let after = snapshot(&flow, &names);
            let (item, is_new) = match current {
                None => {
                    let changes: Vec<PlanChange> = after
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect();
                    let item = if name_owner {
                        item.conflicting(
                            changes,
                            "bots_flow_name_taken",
                            format!("another bot is already named {}", flow.name),
                            false,
                        )
                    } else {
                        item.created(changes)
                    };
                    (item, true)
                }
                Some((before, _)) => {
                    let changes = diff(&snapshot(before, &names), &after);
                    let item = if name_owner && before.name != flow.name {
                        item.conflicting(
                            changes,
                            "bots_flow_name_taken",
                            format!("another bot is already named {}", flow.name),
                            false,
                        )
                    } else {
                        item.compared(changes)
                    };
                    (item, false)
                }
            };
            plans.push(FlowPlan {
                item,
                flow,
                is_new,
                key: entry.key.clone(),
            });
        }
        Ok(plans)
    }
}

fn parse(content: &Value) -> Result<Vec<PackageFlow>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

#[async_trait]
impl ConfigSection<Tx> for FlowsSection {
    fn key(&self) -> &'static str {
        BOTS_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let agents = self.agent_keys().await?;
        let flows: Vec<PackageFlow> = self
            .keyed()
            .await?
            .into_iter()
            .map(|(flow, key)| PackageFlow {
                key,
                name: flow.name,
                position: flow.position,
                enabled: flow.enabled,
                definition: to_package(&flow.definition, &agents),
            })
            .collect();
        Ok((!flows.is_empty()).then(|| json!(flows)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let flows: Vec<PackageFlow> = match parse_section(content) {
            Ok(flows) => flows,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if flows.len() > MAX_PACKAGE_FLOWS {
            issues.push(PackageIssue::new(
                "",
                "too_many_bots",
                format!("a package can have at most {MAX_PACKAGE_FLOWS} bots"),
            ));
        }
        let mut known: BTreeSet<String> = package_reference_keys(package, AGENT_KIND);
        known.extend(self.agent_keys().await?.into_values());
        let agents_on = aphel_sdk::platform::modules::app().is_enabled("ai_agents");
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, entry) in flows.iter().enumerate() {
            check_key(&entry.key, &format!("{index}.key"), &mut keys, &mut issues);
            let name = entry.name.trim();
            if name.is_empty() || name.chars().count() > 120 {
                issues.push(PackageIssue::new(
                    format!("{index}.name"),
                    "invalid_name",
                    "write a name with up to 120 characters",
                ));
            } else if !names.insert(fold(name)) {
                issues.push(PackageIssue::new(
                    format!("{index}.name"),
                    "duplicated_name",
                    "is declared more than once",
                ));
            }
            let unknown = std::cell::RefCell::new(Vec::new());
            let definition = from_package(&entry.definition, &|key| {
                if agents_on && known.contains(key) {
                    Some(Uuid::nil())
                } else {
                    unknown.borrow_mut().push(key.to_owned());
                    Some(Uuid::nil())
                }
            });
            for key in unknown.into_inner() {
                issues.push(PackageIssue::new(
                    format!("{index}.definition"),
                    "unknown_agent",
                    if agents_on {
                        format!("{key} is not an AI agent of the package or the organization")
                    } else {
                        "turn on the AI agents module to talk with an agent".to_owned()
                    },
                ));
            }
            match definition {
                Err(message) => issues.push(PackageIssue::new(
                    format!("{index}.definition"),
                    "invalid_bot",
                    message,
                )),
                Ok(definition) => {
                    issues.extend(check_definition(&definition, &|_| None).into_iter().map(
                        |violation| {
                            PackageIssue::new(
                                format!("{index}.{}", violation.field),
                                "invalid_bot",
                                violation.message,
                            )
                        },
                    ))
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
            .reconcile(&parse(content)?, None)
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
        for plan in self.reconcile(&parse(content)?, Some(context)).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                if plan.is_new {
                    store::insert_flow(tx, &plan.flow).await?;
                } else if !store::update_flow(tx, &plan.flow).await? {
                    return Err(AppError::conflict_code(
                        crate::flows::FLOW_CHANGED,
                        "someone changed this bot in the meantime; plan the package again",
                    ));
                }
            }
            self.keys
                .assign(tx, FLOW_KIND, plan.flow.id, &plan.key)
                .await?;
            context.resolve(FLOW_KIND, &plan.key, plan.flow.id);
        }
        Ok(())
    }
}

use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::sync::Arc;

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::model::{Policy, Target};
use crate::store;
use aphel_contract_crm::keys::{PIPELINE, PIPELINE_STAGE};
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, KeyedItem, PackageIssue, PlanAction, PlanChange, PlanItem,
    UnavailableFields, assign_keys, package_reference_keys, parse_section, reference_keys,
};
use aphel_sdk::platform::application::fields::{EntityDefinition, RecordTypeRegistry};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::domain::fields::FieldType;
use aphel_sdk::sla::METRICS;
use aphel_sdk::text::fold;
use aphel_sdk::workflow::WorkflowTraits;

pub(crate) const POLICIES_SECTION: &str = "sla_policies";
pub(crate) const POLICY_KIND: ConfigReferenceKind = ConfigReferenceKind::new("sla.policy");
const CALENDAR_KIND: ConfigReferenceKind = ConfigReferenceKind::new("business_calendar.calendar");
const CALENDAR_MODULE: &str = "business_calendar";
const STAGE_KIND: ConfigReferenceKind = ConfigReferenceKind::new(PIPELINE_STAGE);
const TEAM_KIND: ConfigReferenceKind = ConfigReferenceKind::new("teams.team");
const RECORD_KINDS: [ConfigReferenceKind; 5] = [
    ConfigReferenceKind::new("service_catalog.service"),
    ConfigReferenceKind::new("business_calendar.calendar"),
    ConfigReferenceKind::new(PIPELINE),
    ConfigReferenceKind::new(PIPELINE_STAGE),
    ConfigReferenceKind::new("teams.team"),
];
const POLICY_ITEM: &str = "sla_policy";
const NAME_TAKEN: &str = "sla_policy_name_taken";
const MAX_POLICIES: usize = 200;
const MAX_NAME_CHARS: usize = 140;
const MAX_RULE_FIELDS: usize = 20;
const MAX_RULE_VALUES: usize = 100;
const MAX_TARGET_MINUTES: u32 = 525_600;

fn active_default() -> bool {
    true
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageTarget {
    metric: String,
    minutes: u32,
    warning_percent: u8,
    critical_percent: u8,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackagePolicy {
    pub(crate) key: String,
    name: String,
    record_type: String,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    match_rules: BTreeMap<String, Vec<String>>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    calendar: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    paused_stages: Vec<String>,
    targets: Vec<PackageTarget>,
    #[serde(default)]
    position: i32,
    #[serde(default = "active_default")]
    active: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Portable {
    match_rules: BTreeMap<String, Vec<String>>,
    calendar: Option<String>,
    paused_stages: Vec<String>,
}

struct PolicyPlan {
    item: PlanItem,
    policy: Policy,
    portable: Portable,
    key: String,
}

#[derive(Default)]
struct KeyIndex(HashMap<&'static str, HashMap<Uuid, String>>);

impl KeyIndex {
    fn key(&self, kind: ConfigReferenceKind, id: &str) -> String {
        Uuid::parse_str(id)
            .ok()
            .and_then(|id| self.0.get(kind.key()).and_then(|keys| keys.get(&id)))
            .cloned()
            .unwrap_or_else(|| id.to_owned())
    }

    fn id(&self, kind: ConfigReferenceKind, key: &str) -> Option<Uuid> {
        self.0.get(kind.key()).and_then(|keys| {
            keys.iter()
                .find(|(_, value)| value.as_str() == key)
                .map(|(id, _)| *id)
        })
    }

    fn keys(&self, kind: ConfigReferenceKind) -> impl Iterator<Item = &String> {
        self.0.get(kind.key()).into_iter().flat_map(HashMap::values)
    }
}

pub(crate) struct PoliciesSection {
    pool: Db,
    keys: ConfigKeyClient,
    registry: Arc<RecordTypeRegistry>,
}

fn definition<'a>(
    registry: &'a RecordTypeRegistry,
    record_type: &str,
) -> Option<&'a EntityDefinition> {
    RecordType::parse(record_type.trim().to_owned())
        .ok()
        .and_then(|record_type| registry.get(&record_type))
}

fn rule_kind(definition: &EntityDefinition, field: &str) -> Option<ConfigReferenceKind> {
    let field = definition
        .system_fields
        .iter()
        .find(|known| known.key.as_str() == field)?;
    match field.field_type {
        FieldType::Team => Some(TEAM_KIND),
        FieldType::Record => {
            let target = field.config.target_record_type.as_deref()?;
            RECORD_KINDS.into_iter().find(|kind| kind.key() == target)
        }
        _ => None,
    }
}

fn normalized_values(values: &[String]) -> Vec<String> {
    values
        .iter()
        .map(|value| value.trim().to_owned())
        .filter(|value| !value.is_empty())
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect()
}

fn normalized_rules(rules: &BTreeMap<String, Vec<String>>) -> BTreeMap<String, Vec<String>> {
    rules
        .iter()
        .map(|(field, values)| (field.trim().to_owned(), normalized_values(values)))
        .collect()
}

fn targets(entries: &[PackageTarget]) -> Vec<Target> {
    entries
        .iter()
        .map(|target| Target {
            metric: target.metric.trim().to_owned(),
            minutes: target.minutes,
            warning_percent: target.warning_percent,
            critical_percent: target.critical_percent,
        })
        .collect()
}

fn snapshot(policy: &Policy, portable: &Portable) -> Vec<(String, Value)> {
    vec![
        ("name".to_owned(), json!(policy.name)),
        ("record_type".to_owned(), json!(policy.record_type)),
        ("match_rules".to_owned(), json!(portable.match_rules)),
        ("calendar".to_owned(), json!(portable.calendar)),
        ("paused_stages".to_owned(), json!(portable.paused_stages)),
        ("targets".to_owned(), json!(policy.targets)),
        ("position".to_owned(), json!(policy.position)),
        ("active".to_owned(), json!(policy.is_active)),
    ]
}

fn parse(content: &Value) -> Result<Vec<PackagePolicy>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

fn unresolved(policy: &str, kind: ConfigReferenceKind, key: &str) -> AppError {
    AppError::Validation(format!(
        "the SLA policy {policy} references {} {key}, which was not applied",
        kind.key()
    ))
}

impl PoliciesSection {
    pub(crate) fn new(pool: Db, registry: Arc<RecordTypeRegistry>) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
            registry,
        }
    }

    async fn keyed(&self) -> Result<Vec<(Policy, KeyedItem)>, AppError> {
        let mut policies = store::policies(&self.pool).await?;
        policies.sort_by(|left, right| {
            left.created_at
                .cmp(&right.created_at)
                .then(left.id.cmp(&right.id))
        });
        let stored = self.keys.keys(POLICY_KIND).await?;
        let keyed = assign_keys(
            policies
                .iter()
                .map(|policy| (policy.id, policy.name.as_str())),
            &stored,
        );
        Ok(policies.into_iter().zip(keyed).collect())
    }

    async fn index(&self) -> Result<KeyIndex, AppError> {
        let mut index = KeyIndex::default();
        for kind in RECORD_KINDS {
            index
                .0
                .insert(kind.key(), reference_keys(&self.pool, kind).await?);
        }
        Ok(index)
    }

    fn portable(&self, index: &KeyIndex, policy: &Policy) -> Portable {
        let definition = definition(&self.registry, &policy.record_type);
        Portable {
            match_rules: policy
                .match_rules
                .iter()
                .map(|(field, values)| {
                    let kind = definition.and_then(|definition| rule_kind(definition, field));
                    let values = match kind {
                        Some(kind) => normalized_values(
                            &values
                                .iter()
                                .map(|value| index.key(kind, value))
                                .collect::<Vec<_>>(),
                        ),
                        None => values.clone(),
                    };
                    (field.clone(), values)
                })
                .collect(),
            calendar: policy
                .calendar_id
                .map(|id| index.key(CALENDAR_KIND, &id.to_string())),
            paused_stages: normalized_values(
                &policy
                    .paused_stage_ids
                    .iter()
                    .map(|id| index.key(STAGE_KIND, &id.to_string()))
                    .collect::<Vec<_>>(),
            ),
        }
    }

    async fn reconcile(
        &self,
        package: &[PackagePolicy],
        at: DateTime<Utc>,
    ) -> Result<Vec<PolicyPlan>, AppError> {
        let existing = self.keyed().await?;
        let index = self.index().await?;
        let mut plans = Vec::new();
        for entry in package {
            let name = entry.name.trim().to_owned();
            let portable = Portable {
                match_rules: normalized_rules(&entry.match_rules),
                calendar: entry
                    .calendar
                    .as_deref()
                    .map(str::trim)
                    .filter(|key| !key.is_empty())
                    .map(str::to_owned),
                paused_stages: normalized_values(&entry.paused_stages),
            };
            let item = PlanItem::new(
                POLICIES_SECTION,
                POLICY_ITEM,
                entry.key.clone(),
                name.clone(),
            );
            let name_owner = existing
                .iter()
                .any(|(policy, keyed)| keyed.key != entry.key && fold(&policy.name) == fold(&name));
            let conflict = |item: PlanItem, changes: Vec<PlanChange>| {
                item.conflicting(
                    changes,
                    NAME_TAKEN,
                    format!("the organization already has another SLA policy named {name}"),
                    false,
                )
            };
            let current = existing.iter().find(|(_, keyed)| keyed.key == entry.key);
            let policy = Policy {
                id: current.map_or_else(Uuid::now_v7, |(policy, _)| policy.id),
                name: name.clone(),
                record_type: entry.record_type.trim().to_owned(),
                match_rules: BTreeMap::new(),
                calendar_id: None,
                paused_stage_ids: Vec::new(),
                targets: targets(&entry.targets),
                position: entry.position,
                is_active: entry.active,
                created_at: current.map_or(at, |(policy, _)| policy.created_at),
                updated_at: at,
            };
            let item = match current {
                None => {
                    let changes: Vec<PlanChange> = snapshot(&policy, &portable)
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect();
                    if name_owner {
                        conflict(item, changes)
                    } else {
                        item.created(changes)
                    }
                }
                Some((current, _)) => {
                    let changes = diff(
                        &snapshot(current, &self.portable(&index, current)),
                        &snapshot(&policy, &portable),
                    );
                    if name_owner && current.name != policy.name {
                        conflict(item, changes)
                    } else {
                        item.compared(changes)
                    }
                }
            };
            plans.push(PolicyPlan {
                item,
                policy,
                portable,
                key: entry.key.clone(),
            });
        }
        Ok(plans)
    }

    fn resolve(
        &self,
        context: &ApplyContext,
        index: &KeyIndex,
        plan: &mut PolicyPlan,
    ) -> Result<(), AppError> {
        let lookup = |kind: ConfigReferenceKind, key: &str| {
            context
                .resolved(kind, key)
                .or_else(|| index.id(kind, key))
                .ok_or_else(|| unresolved(&plan.key, kind, key))
        };
        let definition = definition(&self.registry, &plan.policy.record_type);
        let mut rules = BTreeMap::new();
        for (field, values) in &plan.portable.match_rules {
            let kind = definition.and_then(|definition| rule_kind(definition, field));
            let values = match kind {
                Some(kind) => values
                    .iter()
                    .map(|key| lookup(kind, key).map(|id| id.to_string()))
                    .collect::<Result<Vec<_>, _>>()?,
                None => values.clone(),
            };
            rules.insert(field.clone(), values);
        }
        let calendar_id = plan
            .portable
            .calendar
            .as_deref()
            .map(|key| lookup(CALENDAR_KIND, key))
            .transpose()?;
        let paused = plan
            .portable
            .paused_stages
            .iter()
            .map(|key| lookup(STAGE_KIND, key))
            .collect::<Result<Vec<_>, _>>()?;
        plan.policy.match_rules = rules;
        plan.policy.calendar_id = calendar_id;
        plan.policy.paused_stage_ids = paused;
        Ok(())
    }
}

#[async_trait]
impl ConfigSection<Tx> for PoliciesSection {
    fn key(&self) -> &'static str {
        POLICIES_SECTION
    }

    fn prune(&self, content: &mut Value, _unavailable: &UnavailableFields) -> Vec<String> {
        if aphel_sdk::platform::modules::app().is_enabled(CALENDAR_MODULE) {
            return Vec::new();
        }
        prune_calendars(content)
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let index = self.index().await?;
        let policies: Vec<PackagePolicy> = self
            .keyed()
            .await?
            .into_iter()
            .map(|(policy, keyed)| {
                let portable = self.portable(&index, &policy);
                PackagePolicy {
                    key: keyed.key,
                    name: policy.name,
                    record_type: policy.record_type,
                    match_rules: portable.match_rules,
                    calendar: portable.calendar,
                    paused_stages: portable.paused_stages,
                    targets: policy
                        .targets
                        .into_iter()
                        .map(|target| PackageTarget {
                            metric: target.metric,
                            minutes: target.minutes,
                            warning_percent: target.warning_percent,
                            critical_percent: target.critical_percent,
                        })
                        .collect(),
                    position: policy.position,
                    active: policy.is_active,
                }
            })
            .collect();
        Ok(Some(json!(policies)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let policies: Vec<PackagePolicy> = match parse_section(content) {
            Ok(policies) => policies,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        let existing = self.keyed().await?;
        let new_count = policies
            .iter()
            .filter(|entry| !existing.iter().any(|(_, keyed)| keyed.key == entry.key))
            .count();
        if existing.len() + new_count > MAX_POLICIES {
            issues.push(PackageIssue::new(
                "",
                "too_many_sla_policies",
                format!("an organization can have at most {MAX_POLICIES} SLA policies"),
            ));
        }
        let index = self.index().await?;
        let known = |kind: ConfigReferenceKind| -> BTreeSet<String> {
            package_reference_keys(package, kind)
                .into_iter()
                .chain(index.keys(kind).cloned())
                .collect()
        };
        let known: HashMap<&'static str, BTreeSet<String>> = RECORD_KINDS
            .into_iter()
            .map(|kind| (kind.key(), known(kind)))
            .collect();
        let is_known = |kind: ConfigReferenceKind, key: &str| {
            known.get(kind.key()).is_some_and(|keys| keys.contains(key))
        };
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, entry) in policies.iter().enumerate() {
            let path = |field: &str| format!("{index}.{field}");
            let mut fail = |field: String, code: &str, message: String| {
                issues.push(PackageIssue::new(field, code, message));
            };
            let mut key_issues = Vec::new();
            check_key(&entry.key, &path("key"), &mut keys, &mut key_issues);
            for issue in key_issues {
                fail(issue.path, &issue.code, issue.message);
            }
            let name = entry.name.trim();
            let length = name.chars().count();
            if length == 0 || length > MAX_NAME_CHARS {
                fail(
                    path("name"),
                    "invalid_name",
                    format!("must have between 1 and {MAX_NAME_CHARS} characters"),
                );
            } else if !names.insert(fold(name)) {
                fail(
                    path("name"),
                    "duplicated_name",
                    "is declared more than once".to_owned(),
                );
            }
            let definition = definition(&self.registry, &entry.record_type)
                .filter(|definition| definition.capabilities.stage_mapping().is_some());
            if definition.is_none() {
                fail(
                    path("record_type"),
                    "invalid_record_type",
                    "must be a kind of record with stages".to_owned(),
                );
            }
            if entry.match_rules.len() > MAX_RULE_FIELDS
                || entry
                    .match_rules
                    .values()
                    .any(|values| values.len() > MAX_RULE_VALUES)
            {
                fail(
                    path("match_rules"),
                    "too_many_rules",
                    format!("at most {MAX_RULE_FIELDS} fields with {MAX_RULE_VALUES} values each"),
                );
            }
            if let Some(definition) = definition {
                for (field, values) in normalized_rules(&entry.match_rules) {
                    let rule_path = format!("{index}.match_rules.{field}");
                    if !definition
                        .system_fields
                        .iter()
                        .any(|known| known.key.as_str() == field)
                    {
                        fail(
                            rule_path,
                            "unknown_field",
                            "must be a field of the record".to_owned(),
                        );
                        continue;
                    }
                    if let Some(kind) = rule_kind(definition, &field) {
                        for value in values.iter().filter(|value| !is_known(kind, value)) {
                            fail(
                                rule_path.clone(),
                                "unknown_reference",
                                format!(
                                    "{value} is not the key of a {} in the package or in the organization",
                                    kind.key()
                                ),
                            );
                        }
                    }
                }
            }
            if let Some(calendar) = entry
                .calendar
                .as_deref()
                .map(str::trim)
                .filter(|key| !key.is_empty())
                && !is_known(CALENDAR_KIND, calendar)
            {
                fail(
                    path("calendar"),
                    "unknown_calendar",
                    "must be the key of a business calendar in the package or in the organization"
                        .to_owned(),
                );
            }
            for (stage_index, stage) in entry.paused_stages.iter().enumerate() {
                if !is_known(STAGE_KIND, stage.trim()) {
                    fail(
                        format!("{index}.paused_stages.{stage_index}"),
                        "unknown_stage",
                        "must be a pipeline/stage key in the package or in the organization"
                            .to_owned(),
                    );
                }
            }
            if entry.targets.is_empty() {
                fail(
                    path("targets"),
                    "missing_targets",
                    "add at least one target".to_owned(),
                );
            }
            let mut metrics = BTreeSet::new();
            for (target_index, target) in entry.targets.iter().enumerate() {
                let target_path = |field: &str| format!("{index}.targets.{target_index}.{field}");
                let metric = target.metric.trim();
                if !METRICS.contains(&metric) || !metrics.insert(metric.to_owned()) {
                    fail(
                        target_path("metric"),
                        "invalid_metric",
                        format!("must be one of {} and appear once", METRICS.join(", ")),
                    );
                }
                if target.minutes == 0 || target.minutes > MAX_TARGET_MINUTES {
                    fail(
                        target_path("minutes"),
                        "invalid_minutes",
                        "must be between 1 minute and 1 year".to_owned(),
                    );
                }
                if target.warning_percent == 0
                    || target.warning_percent >= target.critical_percent
                    || target.critical_percent > 100
                {
                    fail(
                        target_path("warning_percent"),
                        "invalid_levels",
                        "attention must be above 0 and below the critical level, which is at most 100"
                            .to_owned(),
                    );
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
        let index = self.index().await?;
        for mut plan in self.reconcile(&parse(content)?, context.at).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                self.resolve(context, &index, &mut plan)?;
                store::save_policy(tx, &plan.policy).await?;
            }
            self.keys
                .assign(tx, POLICY_KIND, plan.policy.id, &plan.key)
                .await?;
            context.resolve(POLICY_KIND, &plan.key, plan.policy.id);
        }
        Ok(())
    }
}

fn prune_calendars(content: &mut Value) -> Vec<String> {
    let mut removed = Vec::new();
    for policy in content.as_array_mut().into_iter().flatten() {
        let key = policy
            .get("key")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        let Some(entry) = policy.as_object_mut() else {
            continue;
        };
        if let Some(calendar) = entry
            .get("calendar")
            .and_then(Value::as_str)
            .filter(|calendar| !calendar.trim().is_empty())
        {
            removed.push(format!("{POLICIES_SECTION}.{key}.calendar.{calendar}"));
            entry.insert("calendar".to_owned(), Value::Null);
        }
    }
    removed
}

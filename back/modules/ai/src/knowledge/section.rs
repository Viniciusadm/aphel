use std::collections::BTreeSet;
use std::sync::Arc;

use async_trait::async_trait;
use chrono::Utc;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::agents::references::{KeyIndex, is_id};
use crate::knowledge::model::{Change, Rule, Snapshot};
use crate::knowledge::service::{CREATED, MAX_TEXT_CHARS, UPDATED};
use crate::knowledge::store;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::AiTask;
use aphel_sdk::ai_knowledge::{KnowledgeScope, SCOPE_AGENT, SCOPE_ALL, SCOPE_TASK, WRITING};
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigPackage, ConfigReferenceKind, ConfigSection, Decisions, PackageIssue,
    PlanChange, PlanItem, package_reference_keys, parse_section,
};
use aphel_sdk::platform::application::fields::RecordTypeRegistry;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

const SECTION: &str = "ai_knowledge_rules";
const ITEM: &str = "ai_knowledge_rule";
const MAX_RULES: usize = 300;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageRule {
    key: String,
    text: String,
    #[serde(default = "everywhere")]
    scope: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    target: Option<String>,
}

fn everywhere() -> String {
    SCOPE_ALL.to_owned()
}

fn references() -> Vec<(&'static str, ConfigReferenceKind)> {
    let mut kinds = vec![(SCOPE_AGENT, crate::agents::AGENT_REFERENCE)];
    kinds.extend(
        aphel_sdk::platform::modules::app()
            .contributions::<dyn KnowledgeScope>()
            .iter()
            .filter_map(|scope| Some((scope.kind(), scope.reference()?))),
    );
    kinds
}

fn reference_of(scope: &str) -> Option<ConfigReferenceKind> {
    references()
        .into_iter()
        .find(|(kind, _)| *kind == scope)
        .map(|(_, reference)| reference)
}

fn known_task(key: &str) -> bool {
    key == WRITING
        || aphel_sdk::platform::modules::app()
            .contributions::<AiTask>()
            .iter()
            .any(|task| task.key == key)
}

fn properties(value: &Snapshot) -> Vec<(String, Value)> {
    vec![
        ("text".to_owned(), json!(value.text)),
        ("scope".to_owned(), json!(value.scope_kind)),
        ("target".to_owned(), json!(value.scope_id)),
    ]
}

pub(crate) struct KnowledgeRulesSection {
    pool: Db,
    _registry: Arc<RecordTypeRegistry>,
}

impl KnowledgeRulesSection {
    pub(crate) fn new(pool: Db, registry: Arc<RecordTypeRegistry>) -> Self {
        Self {
            pool,
            _registry: registry,
        }
    }

    async fn index(&self) -> Result<KeyIndex, AppError> {
        KeyIndex::load(
            &self.pool,
            references().into_iter().map(|(_, kind)| kind).collect(),
        )
        .await
    }

    async fn reconcile(
        &self,
        package: &[PackageRule],
        context: Option<&ApplyContext>,
    ) -> Result<Vec<(PlanItem, Snapshot, Option<Rule>, String)>, AppError> {
        let existing = store::packaged(&self.pool).await?;
        let index = self.index().await?;
        Ok(package
            .iter()
            .map(|entry| {
                let target = entry.target.clone().unwrap_or_default();
                let scope_id = match reference_of(&entry.scope) {
                    Some(kind) if !is_id(&target) => context
                        .and_then(|context| context.resolved(kind, &target))
                        .or_else(|| index.id_of(kind, &target))
                        .map_or(target, |id| id.to_string()),
                    _ => target,
                };
                let proposed = Snapshot {
                    text: entry.text.trim().to_owned(),
                    scope_kind: entry.scope.clone(),
                    scope_id,
                };
                let current = existing
                    .iter()
                    .find(|rule| rule.package_key.as_deref() == Some(entry.key.as_str()))
                    .cloned();
                let item = PlanItem::new(
                    SECTION,
                    ITEM,
                    entry.key.clone(),
                    aphel_sdk::ai::truncate(&proposed.text, 120),
                );
                let item = match &current {
                    None => item.created(
                        properties(&proposed)
                            .into_iter()
                            .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                            .collect(),
                    ),
                    Some(rule) if rule.removed => item.compared(Vec::new()),
                    Some(rule) => {
                        item.compared(diff(&properties(&rule.snapshot()), &properties(&proposed)))
                    }
                };
                (item, proposed, current, entry.key.clone())
            })
            .collect())
    }
}

fn parse(content: &Value) -> Result<Vec<PackageRule>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

#[async_trait]
impl ConfigSection<Tx> for KnowledgeRulesSection {
    fn key(&self) -> &'static str {
        SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let index = self.index().await?;
        let rules: Vec<PackageRule> = store::active(&self.pool)
            .await?
            .into_iter()
            .map(|rule| {
                let target = match reference_of(&rule.scope_kind) {
                    Some(kind) => index
                        .key_of(kind, &rule.scope_id)
                        .unwrap_or_else(|| rule.scope_id.clone()),
                    None => rule.scope_id.clone(),
                };
                PackageRule {
                    key: rule
                        .package_key
                        .clone()
                        .unwrap_or_else(|| format!("rule_{}", rule.id.simple())),
                    text: rule.text,
                    scope: rule.scope_kind,
                    target: Some(target).filter(|target| !target.is_empty()),
                }
            })
            .collect();
        Ok((!rules.is_empty()).then(|| json!(rules)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        config: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let package: Vec<PackageRule> = match parse_section(content) {
            Ok(package) => package,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if package.len() > MAX_RULES {
            issues.push(PackageIssue::new(
                "",
                "too_many_rules",
                format!("a package can have at most {MAX_RULES} rules"),
            ));
        }
        let index = self.index().await?;
        let mut keys = BTreeSet::new();
        for (position, entry) in package.iter().enumerate() {
            check_key(
                &entry.key,
                &format!("{position}.key"),
                &mut keys,
                &mut issues,
            );
            let length = entry.text.trim().chars().count();
            if length == 0 || length > MAX_TEXT_CHARS {
                issues.push(PackageIssue::new(
                    format!("{position}.text"),
                    "invalid_text",
                    format!("write between 1 and {MAX_TEXT_CHARS} characters"),
                ));
            }
            let target = entry.target.as_deref().unwrap_or_default();
            let found = match entry.scope.as_str() {
                SCOPE_ALL => true,
                SCOPE_TASK => known_task(target),
                scope => reference_of(scope).is_some_and(|kind| {
                    is_id(target)
                        || index.id_of(kind, target).is_some()
                        || package_reference_keys(config, kind).contains(target)
                }),
            };
            if !found {
                issues.push(PackageIssue::new(
                    format!("{position}.target"),
                    "unknown_reference",
                    format!("{target} exists neither in the package nor in the organization"),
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
            .reconcile(&parse(content)?, None)
            .await?
            .into_iter()
            .map(|(item, ..)| item)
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
        let now = Utc::now();
        for (item, value, current, key) in self.reconcile(&parse(content)?, Some(&*context)).await?
        {
            if !decisions.executes(&item) {
                continue;
            }
            let (rule_id, before) = match &current {
                Some(rule) => {
                    store::write(tx, rule.id, &value, None, now).await?;
                    (rule.id, Some(rule.snapshot()))
                }
                None => {
                    let id = Uuid::now_v7();
                    store::insert(
                        tx,
                        &Rule {
                            id,
                            text: value.text.clone(),
                            scope_kind: value.scope_kind.clone(),
                            scope_id: value.scope_id.clone(),
                            package_key: Some(key),
                            source_record_type: None,
                            source_record_id: None,
                            created_by: None,
                            updated_by: None,
                            used_count: 0,
                            last_used_at: None,
                            created_at: now,
                            updated_at: now,
                            removed: false,
                        },
                    )
                    .await?;
                    (id, None)
                }
            };
            store::insert_change(
                tx,
                &Change {
                    id: Uuid::now_v7(),
                    rule_id,
                    action: if before.is_some() { UPDATED } else { CREATED }.to_owned(),
                    before,
                    after: Some(value),
                    changed_by: None,
                    created_at: now,
                },
            )
            .await?;
        }
        Ok(())
    }
}

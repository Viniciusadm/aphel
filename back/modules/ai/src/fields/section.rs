use std::collections::BTreeSet;
use std::sync::Arc;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::fields::model::{RuleInput, StoredRule};
use crate::fields::{rules, store};
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::diff;
use aphel_sdk::configuration::{
    ApplyContext, ConfigPackage, ConfigSection, Decisions, PackageIssue, PlanChange, PlanItem,
    parse_section,
};
use aphel_sdk::platform::application::fields::{FieldSet, RecordTypeRegistry};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::fields::MySqlFieldDefinitionRepository;

pub(crate) const RULES_SECTION: &str = "ai_field_rules";
const RULE_ITEM: &str = "ai_field_rule";
const MAX_PACKAGE_RULES: usize = 300;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageRule {
    record_type: String,
    field: String,
    kind: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    instructions: Option<String>,
    threshold: u8,
    #[serde(default = "yes")]
    enabled: bool,
}

fn yes() -> bool {
    true
}

impl PackageRule {
    fn input(&self) -> RuleInput {
        RuleInput {
            record_type: self.record_type.clone(),
            field_key: self.field.clone(),
            kind: self.kind.clone(),
            instructions: self
                .instructions
                .as_deref()
                .map(str::trim)
                .filter(|text| !text.is_empty())
                .map(str::to_owned),
            threshold: self.threshold,
            enabled: self.enabled,
        }
    }

    fn item_key(&self) -> String {
        format!("{}.{}", self.record_type, self.field)
    }
}

fn snapshot(
    kind: &str,
    instructions: Option<&str>,
    threshold: u8,
    enabled: bool,
) -> Vec<(String, Value)> {
    vec![
        ("kind".to_owned(), json!(kind)),
        ("instructions".to_owned(), json!(instructions)),
        ("threshold".to_owned(), json!(threshold)),
        ("enabled".to_owned(), json!(enabled)),
    ]
}

pub(crate) struct RulesSection {
    pool: Db,
    registry: Arc<RecordTypeRegistry>,
}

impl RulesSection {
    pub(crate) fn new(pool: Db, registry: Arc<RecordTypeRegistry>) -> Self {
        Self { pool, registry }
    }

    async fn fields(
        &self,
        scope: &AccessScope,
        record_type: &str,
    ) -> Result<Option<FieldSet>, AppError> {
        let Ok(definition) = self.registry.require(record_type) else {
            return Ok(None);
        };
        Ok(Some(
            FieldSet::for_scope(
                &MySqlFieldDefinitionRepository::new(self.pool.clone()),
                definition,
                scope,
            )
            .await?,
        ))
    }

    async fn reconcile(
        &self,
        package: &[PackageRule],
    ) -> Result<Vec<(PlanItem, StoredRule)>, AppError> {
        let existing = store::rules(&self.pool, None).await?;
        Ok(package
            .iter()
            .map(|entry| {
                let input = entry.input();
                let current = existing.iter().find(|rule| {
                    rule.record_type == entry.record_type && rule.field_key == entry.field
                });
                let proposed = StoredRule {
                    id: current.map_or_else(Uuid::now_v7, |rule| rule.id),
                    record_type: input.record_type.clone(),
                    field_key: input.field_key.clone(),
                    kind: input.kind.clone(),
                    instructions: input.instructions.clone(),
                    threshold: input.threshold,
                    enabled: input.enabled,
                };
                let after = snapshot(
                    &proposed.kind,
                    proposed.instructions.as_deref(),
                    proposed.threshold,
                    proposed.enabled,
                );
                let item =
                    PlanItem::new(RULES_SECTION, RULE_ITEM, entry.item_key(), entry.item_key());
                let item = match current {
                    None => item.created(
                        after
                            .into_iter()
                            .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                            .collect(),
                    ),
                    Some(rule) => item.compared(diff(
                        &snapshot(
                            &rule.kind,
                            rule.instructions.as_deref(),
                            rule.threshold,
                            rule.enabled,
                        ),
                        &after,
                    )),
                };
                (item, proposed)
            })
            .collect())
    }
}

fn parse(content: &Value) -> Result<Vec<PackageRule>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

#[async_trait]
impl ConfigSection<Tx> for RulesSection {
    fn key(&self) -> &'static str {
        RULES_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let rules: Vec<PackageRule> = store::rules(&self.pool, None)
            .await?
            .into_iter()
            .map(|rule| PackageRule {
                record_type: rule.record_type,
                field: rule.field_key,
                kind: rule.kind,
                instructions: rule.instructions,
                threshold: rule.threshold,
                enabled: rule.enabled,
            })
            .collect();
        Ok((!rules.is_empty()).then(|| json!(rules)))
    }

    async fn validate(
        &self,
        scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let package: Vec<PackageRule> = match parse_section(content) {
            Ok(package) => package,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if package.len() > MAX_PACKAGE_RULES {
            issues.push(PackageIssue::new(
                "",
                "too_many_rules",
                format!("a package can have at most {MAX_PACKAGE_RULES} AI field rules"),
            ));
        }
        let mut seen = BTreeSet::new();
        for (index, entry) in package.iter().enumerate() {
            if !seen.insert(entry.item_key()) {
                issues.push(PackageIssue::new(
                    format!("{index}.field"),
                    "duplicated_rule",
                    "this field has more than one rule",
                ));
                continue;
            }
            let Some(fields) = self.fields(scope, &entry.record_type).await? else {
                issues.push(PackageIssue::new(
                    format!("{index}.record_type"),
                    "unknown_record_type",
                    "choose a record type that exists",
                ));
                continue;
            };
            if let Err(error) = rules::check(&self.registry, &fields, &entry.input()) {
                let message = match &error {
                    AppError::CodedFields {
                        fields, message, ..
                    } => fields.first().map_or_else(
                        || message.clone(),
                        |field| format!("{}: {}", field.field, field.message),
                    ),
                    other => other.to_string(),
                };
                issues.push(PackageIssue::new(
                    format!("{index}"),
                    "invalid_rule",
                    message,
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
            .map(|(item, _)| item)
            .collect())
    }

    async fn apply(
        &self,
        tx: &mut Tx,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
        decisions: &Decisions,
        _context: &mut ApplyContext,
    ) -> Result<(), AppError> {
        for (item, rule) in self.reconcile(&parse(content)?).await? {
            if decisions.executes(&item) {
                store::upsert_rule(tx, &rule).await?;
            }
        }
        Ok(())
    }
}

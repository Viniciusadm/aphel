use std::collections::BTreeSet;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::check_key;
use aphel_sdk::configuration::{
    ApplyContext, ConfigPackage, ConfigSection, Decisions, PackageIssue, PlanAction, PlanChange,
    PlanItem, parse_section,
};
use aphel_sdk::platform::application::fields::RecordTypeRegistry;
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

use crate::dto::{OwnerRuleItem, TypeRequest};
use crate::model::{DocumentType, OwnerRule};
use crate::service::{TypeInput, given, validate_owner_rules, validate_type};
use crate::store;

pub(crate) const SECTION: &str = "document_types";
const TYPE_ITEM: &str = "document_type";
const OWNER_RULES_ITEM: &str = "document_owner_rules";
const MAX_TYPES: usize = 300;

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
struct PackageContent {
    #[serde(default)]
    types: Vec<TypeRequest>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    owner_rules: Option<Vec<OwnerRuleItem>>,
}

pub(crate) struct DocumentTypesSection {
    pool: Db,
    registry: std::sync::Arc<RecordTypeRegistry>,
}

fn parse(content: &Value) -> Result<PackageContent, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

fn fields(request: &TypeRequest) -> Vec<(String, Value)> {
    let value = serde_json::to_value(request).unwrap_or(Value::Null);
    let mut pairs: Vec<(String, Value)> = value
        .as_object()
        .map(|object| {
            object
                .iter()
                .map(|(key, value)| (key.clone(), value.clone()))
                .collect()
        })
        .unwrap_or_default();
    for key in [
        "validity_days",
        "rules",
        "extraction",
        "portal_roles",
        "request_assignee_field",
        "request_service",
        "tracking_field",
    ] {
        if !pairs.iter().any(|(existing, _)| existing == key) {
            pairs.push((key.to_owned(), Value::Null));
        }
    }
    pairs
}

fn rule_tuples(rules: &[OwnerRuleItem]) -> Vec<(String, String, String)> {
    rules
        .iter()
        .map(|rule| {
            (
                rule.pattern.clone(),
                rule.record_type.clone(),
                rule.field.clone(),
            )
        })
        .collect()
}

impl DocumentTypesSection {
    pub(crate) fn new(pool: Db, registry: std::sync::Arc<RecordTypeRegistry>) -> Self {
        Self { pool, registry }
    }

    fn known(&self, record_type: &str) -> bool {
        RecordType::parse(record_type.to_owned())
            .ok()
            .is_some_and(|record_type| self.registry.get(&record_type).is_some())
    }

    async fn plans(
        &self,
        content: &PackageContent,
    ) -> Result<Vec<(PlanItem, Option<DocumentType>, Option<TypeRequest>)>, AppError> {
        let existing = store::types(&self.pool).await?;
        let mut plans = Vec::new();
        for entry in &content.types {
            let current = existing.iter().find(|kind| kind.key == entry.key).cloned();
            let item = PlanItem::new(SECTION, TYPE_ITEM, entry.key.clone(), entry.name.clone());
            let after = fields(entry);
            let item = match &current {
                None => item.created(
                    after
                        .into_iter()
                        .map(|(key, value)| PlanChange::new(key, Value::Null, value))
                        .collect(),
                ),
                Some(current) => {
                    let before = fields(&TypeRequest::from(current.clone()));
                    let changes = after
                        .into_iter()
                        .filter_map(|(key, value)| {
                            let old = before
                                .iter()
                                .find(|(name, _)| name == &key)
                                .map(|(_, value)| value.clone())
                                .unwrap_or(Value::Null);
                            (old != value).then(|| PlanChange::new(key, old, value))
                        })
                        .collect();
                    item.compared(changes)
                }
            };
            plans.push((item, current, Some(entry.clone())));
        }
        if let Some(rules) = &content.owner_rules {
            let current: Vec<OwnerRuleItem> = store::owner_rules(&self.pool)
                .await?
                .into_iter()
                .map(Into::into)
                .collect();
            let item = PlanItem::new(
                SECTION,
                OWNER_RULES_ITEM,
                OWNER_RULES_ITEM.to_owned(),
                "Folder owner rules".to_owned(),
            );
            let changes = if &current == rules {
                Vec::new()
            } else {
                vec![PlanChange::new("owner_rules", json!(current), json!(rules))]
            };
            plans.push((item.compared(changes), None, None));
        }
        Ok(plans)
    }
}

#[async_trait]
impl ConfigSection<Tx> for DocumentTypesSection {
    fn key(&self) -> &'static str {
        SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let types: Vec<TypeRequest> = store::types(&self.pool)
            .await?
            .into_iter()
            .map(Into::into)
            .collect();
        let rules: Vec<OwnerRuleItem> = store::owner_rules(&self.pool)
            .await?
            .into_iter()
            .map(Into::into)
            .collect();
        if types.is_empty() && rules.is_empty() {
            return Ok(None);
        }
        let content = PackageContent {
            types,
            owner_rules: (!rules.is_empty()).then_some(rules),
        };
        Ok(Some(
            serde_json::to_value(content).map_err(|error| AppError::Internal(error.to_string()))?,
        ))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let content: PackageContent = match parse_section(content) {
            Ok(content) => content,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if content.types.len() > MAX_TYPES {
            issues.push(PackageIssue::new(
                "types",
                "too_many_types",
                format!("a package can have at most {MAX_TYPES} document types"),
            ));
        }
        let mut keys = BTreeSet::new();
        let known = |record_type: &str| self.known(record_type);
        for (index, entry) in content.types.iter().enumerate() {
            check_key(
                &entry.key,
                &format!("types.{index}.key"),
                &mut keys,
                &mut issues,
            );
            let input: TypeInput = entry.clone().into();
            for violation in validate_type(&known, &input) {
                issues.push(PackageIssue::new(
                    format!("types.{index}.{}", violation.field),
                    "invalid_document_type",
                    violation.message,
                ));
            }
        }
        if let Some(rules) = &content.owner_rules {
            for violation in validate_owner_rules(&known, &rule_tuples(rules)) {
                issues.push(PackageIssue::new(
                    format!("owner_{}", violation.field),
                    "invalid_owner_rule",
                    violation.message,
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
            .plans(&parse(content)?)
            .await?
            .into_iter()
            .map(|(item, _, _)| item)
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
        let content = parse(content)?;
        for (item, current, entry) in self.plans(&content).await? {
            if !decisions.executes(&item) || item.action == PlanAction::Unchanged {
                continue;
            }
            match entry {
                Some(entry) => {
                    let input: TypeInput = entry.into();
                    let kind = DocumentType {
                        id: current
                            .map(|current| current.id)
                            .unwrap_or_else(Uuid::now_v7),
                        key: input.key,
                        name: input.name.trim().to_owned(),
                        group_name: input.group_name.trim().to_owned(),
                        record_types: input.record_types,
                        name_pattern: input.name_pattern.trim().to_owned(),
                        validity: input.validity,
                        validity_days: input.validity_days,
                        versioning: input.versioning,
                        owner_by_root: input.owner_by_root,
                        rules: input.rules,
                        extraction: input.extraction,
                        position: input.position,
                        is_active: input.is_active,
                        is_expected: input.is_expected,
                        warn_days: input.warn_days,
                        portal_roles: input.portal_roles,
                        request_assignee_field: given(input.request_assignee_field),
                        request_service: given(input.request_service),
                        tracking_field: given(input.tracking_field),
                    };
                    store::save_type(tx, &kind).await?;
                }
                None => {
                    let rules: Vec<OwnerRule> = content
                        .owner_rules
                        .iter()
                        .flatten()
                        .enumerate()
                        .map(|(position, rule)| OwnerRule {
                            id: Uuid::now_v7(),
                            pattern: rule.pattern.clone(),
                            record_type: rule.record_type.clone(),
                            field: rule.field.trim().to_owned(),
                            position: position as i32,
                        })
                        .collect();
                    store::replace_owner_rules(tx, &rules).await?;
                }
            }
        }
        Ok(())
    }
}

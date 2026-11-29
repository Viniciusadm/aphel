use std::collections::BTreeSet;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::diff;
use aphel_sdk::configuration::{
    ApplyContext, ConfigPackage, ConfigSection, Decisions, PackageIssue, PlanChange, PlanItem,
    parse_section,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

use crate::store::{self, Plan};

pub(crate) const PLANS_SECTION: &str = "finance_plans";
const PLAN_ITEM: &str = "finance_plan";
const MAX_PLANS: usize = 50;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackagePlan {
    name: String,
    amount_field: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    day_field: Option<String>,
    #[serde(default = "default_day")]
    default_day: i64,
    #[serde(default = "days_ahead")]
    days_ahead: i64,
}

fn default_day() -> i64 {
    10
}

fn days_ahead() -> i64 {
    10
}

impl PackagePlan {
    fn snapshot(&self) -> Vec<(String, Value)> {
        vec![
            ("amount_field".to_owned(), json!(self.amount_field)),
            ("day_field".to_owned(), json!(self.day_field)),
            ("default_day".to_owned(), json!(self.default_day)),
            ("days_ahead".to_owned(), json!(self.days_ahead)),
        ]
    }
}

impl From<&Plan> for PackagePlan {
    fn from(plan: &Plan) -> Self {
        Self {
            name: plan.name.clone(),
            amount_field: plan.amount_field.clone(),
            day_field: plan.day_field.clone(),
            default_day: plan.default_day,
            days_ahead: plan.days_ahead,
        }
    }
}

pub(crate) struct PlansSection {
    pool: Db,
}

impl PlansSection {
    pub(crate) fn new(pool: Db) -> Self {
        Self { pool }
    }

    async fn reconcile(&self, content: &Value) -> Result<Vec<(PlanItem, Plan)>, AppError> {
        let package: Vec<PackagePlan> =
            parse_section(content).map_err(|issue| AppError::Validation(issue.message))?;
        let existing = store::active_plans(&self.pool).await?;
        Ok(package
            .into_iter()
            .map(|entry| {
                let current = existing.iter().find(|plan| plan.name == entry.name);
                let item = PlanItem::new(
                    PLANS_SECTION,
                    PLAN_ITEM,
                    entry.name.clone(),
                    entry.name.clone(),
                );
                let item = match current {
                    None => item.created(
                        entry
                            .snapshot()
                            .into_iter()
                            .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                            .collect(),
                    ),
                    Some(plan) => {
                        item.compared(diff(&PackagePlan::from(plan).snapshot(), &entry.snapshot()))
                    }
                };
                let proposed = Plan {
                    id: current.map_or_else(|| Uuid::now_v7().to_string(), |plan| plan.id.clone()),
                    category_id: current.and_then(|plan| plan.category_id.clone()),
                    account_id: current.and_then(|plan| plan.account_id.clone()),
                    name: entry.name,
                    amount_field: entry.amount_field,
                    day_field: entry.day_field,
                    default_day: entry.default_day,
                    days_ahead: entry.days_ahead,
                };
                (item, proposed)
            })
            .collect())
    }
}

#[async_trait]
impl ConfigSection<Tx> for PlansSection {
    fn key(&self) -> &'static str {
        PLANS_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let plans: Vec<PackagePlan> = store::active_plans(&self.pool)
            .await?
            .iter()
            .map(PackagePlan::from)
            .collect();
        Ok((!plans.is_empty()).then(|| json!(plans)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let package: Vec<PackagePlan> = match parse_section(content) {
            Ok(package) => package,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if package.len() > MAX_PLANS {
            issues.push(PackageIssue::new(
                "",
                "too_many_plans",
                format!("a package can have at most {MAX_PLANS} recurrence plans"),
            ));
        }
        let mut names = BTreeSet::new();
        for (index, plan) in package.iter().enumerate() {
            let mut issue = |field: &str, code: &str, message: &str| {
                issues.push(PackageIssue::new(
                    format!("{index}.{field}"),
                    code,
                    message.to_owned(),
                ));
            };
            if plan.name.trim().is_empty() || plan.name.chars().count() > 150 {
                issue(
                    "name",
                    "invalid_name",
                    "must have between 1 and 150 characters",
                );
            } else if !names.insert(plan.name.as_str()) {
                issue("name", "duplicated_plan", "this name is used twice");
            }
            if plan.amount_field.trim().is_empty() || plan.amount_field.len() > 64 {
                issue("amount_field", "invalid_field", "choose a field key");
            }
            if !(1..=31).contains(&plan.default_day) {
                issue("default_day", "invalid_day", "must be between 1 and 31");
            }
            if !(0..=60).contains(&plan.days_ahead) {
                issue("days_ahead", "invalid_days", "must be between 0 and 60");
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
            .reconcile(content)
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
        for (item, plan) in self.reconcile(content).await? {
            if decisions.executes(&item) {
                store::upsert_plan(tx, &plan).await?;
            }
        }
        Ok(())
    }
}

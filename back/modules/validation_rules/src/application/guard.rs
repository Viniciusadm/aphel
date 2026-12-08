use crate::application::{
    ProposedFieldValues, RECORD_PATH, VALIDATION_RULE_FAILED, ValidationRuleRepository,
    is_validated_record_type,
};
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::formulas::{PredicateInput, ProspectiveRequest, prospective};
use aphel_sdk::platform::application::fields::{RecordTypeRegistry, RecordWrite, WriteMode};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use chrono::{Duration, Utc};
use std::sync::Arc;

fn counts_creations(scope: &AccessScope) -> bool {
    !scope.is_system() && scope.service().is_none()
}

pub struct ValidationRuleGuard<R, V> {
    pool: Db,
    registry: Arc<RecordTypeRegistry>,
    rules: R,
    values: V,
}
impl<R, V> ValidationRuleGuard<R, V> {
    pub fn new(pool: Db, registry: Arc<RecordTypeRegistry>, rules: R, values: V) -> Self {
        Self {
            pool,
            registry,
            rules,
            values,
        }
    }
}
impl<R, V> ValidationRuleGuard<R, V>
where
    R: ValidationRuleRepository<Tx = Tx>,
    V: ProposedFieldValues<Tx = Tx>,
{
    pub async fn check(
        &self,
        tx: &mut Tx,
        scope: &AccessScope,
        write: &RecordWrite<'_>,
    ) -> Result<(), AppError> {
        let record_type = &write.record.record_type;
        if !is_validated_record_type(record_type.as_str()) {
            return Ok(());
        }
        let (limits, rules): (Vec<_>, Vec<_>) = self
            .rules
            .active_for(record_type.as_str())
            .await?
            .into_iter()
            .filter(|rule| rule.applies_on.applies(write.mode))
            .partition(|rule| rule.creation_limit.is_some());
        if write.mode == WriteMode::Create && counts_creations(scope) {
            let now = Utc::now();
            let mut violations = Vec::new();
            for rule in &limits {
                let Some(limit) = rule.creation_limit else {
                    continue;
                };
                let since = now - Duration::minutes(i64::from(limit.window_minutes));
                let created = self
                    .rules
                    .count_creations(tx, record_type.as_str(), scope.user_id(), since)
                    .await?;
                if created >= u64::from(limit.max_records) {
                    violations.push(FieldViolation::new(RECORD_PATH, rule.message.clone()));
                }
            }
            if !violations.is_empty() {
                return Err(AppError::invalid_fields_code(
                    VALIDATION_RULE_FAILED,
                    "the record breaks validation rules",
                    violations,
                ));
            }
        }
        if rules.is_empty() || self.registry.get(record_type).is_none() {
            return Ok(());
        }
        let predicates: Vec<_> = rules
            .iter()
            .map(|rule| PredicateInput {
                id: rule.id,
                expression: rule.expression.clone(),
                field: rule.field.clone(),
            })
            .collect();
        let outcomes = prospective()?
            .evaluate(
                ProspectiveRequest {
                    pool: &self.pool,
                    registry: &self.registry,
                    scope,
                    write,
                    predicates: &predicates,
                },
                tx,
                &self.values,
            )
            .await?;
        let mut violations = Vec::new();
        for rule in &rules {
            let Some(outcome) = outcomes.iter().find(|outcome| outcome.id == rule.id) else {
                continue;
            };
            match outcome.matched {
                None => {
                    tracing::warn!(rule = %rule.key, record_type = %record_type.as_str(), error = ?outcome.error, "validation rule skipped because its condition no longer compiles")
                }
                Some(true) => {
                    violations.push(FieldViolation::new(&outcome.path, rule.message.clone()))
                }
                Some(false) => (),
            }
        }
        if violations.is_empty() {
            return Ok(());
        }
        Err(AppError::invalid_fields_code(
            VALIDATION_RULE_FAILED,
            "the record breaks validation rules",
            violations,
        ))
    }

    pub async fn record_creation(
        &self,
        tx: &mut Tx,
        scope: &AccessScope,
        write: &RecordWrite<'_>,
    ) -> Result<(), AppError> {
        if write.mode != WriteMode::Create || !counts_creations(scope) {
            return Ok(());
        }
        let record_type = write.record.record_type.as_str();
        if !is_validated_record_type(record_type) {
            return Ok(());
        }
        let longest = self
            .rules
            .active_for(record_type)
            .await?
            .iter()
            .filter_map(|rule| rule.creation_limit)
            .map(|limit| limit.window_minutes)
            .max();
        let Some(longest) = longest else {
            return Ok(());
        };
        let now = Utc::now();
        self.rules
            .record_creation(
                tx,
                record_type,
                scope.user_id(),
                now,
                now - Duration::minutes(i64::from(longest)),
            )
            .await
    }
}

use async_trait::async_trait;
use chrono::{DateTime, Utc};

use aphel_kernel::domain::UserId;
use uuid::Uuid;

use crate::application::ValidationRule;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::fields::{FieldDefinitionRepository, RecordTypeRegistry};
use aphel_sdk::platform::application::security::Clock;
use aphel_sdk::platform::application::shared::{AuditLog, EventPublisher, TransactionManager};

#[async_trait]
pub trait ValidationRuleRepository: Send + Sync {
    type Tx: Send;

    async fn list(&self, record_type: Option<&str>) -> Result<Vec<ValidationRule>, AppError>;
    async fn active_for(&self, record_type: &str) -> Result<Vec<ValidationRule>, AppError>;
    async fn find(&self, id: Uuid) -> Result<Option<ValidationRule>, AppError>;
    async fn find_by_key(&self, key: &str) -> Result<Option<ValidationRule>, AppError>;
    async fn insert(&self, tx: &mut Self::Tx, rule: &ValidationRule) -> Result<(), AppError>;
    async fn update(&self, tx: &mut Self::Tx, rule: &ValidationRule) -> Result<(), AppError>;
    async fn delete(&self, tx: &mut Self::Tx, id: Uuid) -> Result<(), AppError>;
    async fn count_creations(
        &self,
        tx: &mut Self::Tx,
        record_type: &str,
        user_id: &UserId,
        since: DateTime<Utc>,
    ) -> Result<u64, AppError>;
    async fn record_creation(
        &self,
        tx: &mut Self::Tx,
        record_type: &str,
        user_id: &UserId,
        at: DateTime<Utc>,
        keep_since: DateTime<Utc>,
    ) -> Result<(), AppError>;
    async fn set_positions(
        &self,
        tx: &mut Self::Tx,
        positions: &[(Uuid, i32)],
    ) -> Result<(), AppError>;
}

pub use aphel_sdk::formulas::ProposedFieldValues;

pub type ValidationRulesTx<P> =
    <<P as ValidationRulePorts>::Transactions as TransactionManager>::Tx;

pub trait ValidationRulePorts: Send + Sync {
    type Transactions: TransactionManager;
    type Rules: ValidationRuleRepository<Tx = ValidationRulesTx<Self>>;
    type Definitions: FieldDefinitionRepository;
    type Events: EventPublisher<ValidationRulesTx<Self>>;
    type Audit: AuditLog<ValidationRulesTx<Self>>;
    type Clock: Clock;

    fn registry(&self) -> &RecordTypeRegistry;
    fn transactions(&self) -> &Self::Transactions;
    fn rules(&self) -> &Self::Rules;
    fn definitions(&self) -> &Self::Definitions;
    fn events(&self) -> &Self::Events;
    fn audit(&self) -> &Self::Audit;
    fn clock(&self) -> &Self::Clock;
}

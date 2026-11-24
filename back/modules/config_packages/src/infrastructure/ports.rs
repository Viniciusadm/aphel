use std::sync::Arc;

use sqlx::MySqlPool;

use crate::application::sections::{FieldsSection, RolesSection, TeamsSection};
use crate::application::{
    ConfigPackagePorts, ConfigSection, ConfigSectionRegistry, UnavailableFields,
};
use crate::infrastructure::{EmbeddedTemplates, MySqlConfigInstallRepository};
use aphel_sdk::platform::application::fields::RecordTypeRegistry;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::infrastructure::auth::SystemClock;
use aphel_sdk::platform::infrastructure::fields::{
    MySqlCustomFieldValueRepository, MySqlFieldDefinitionRepository,
};
use aphel_sdk::platform::infrastructure::jobs::MySqlJobQueue;
use aphel_sdk::platform::infrastructure::platform::{SharedAuditLog, SharedEventPublisher};
use aphel_sdk::platform::infrastructure::repositories::{MySqlRoleRepository, MySqlTeamRepository};
use aphel_sdk::platform::infrastructure::transactions::MySqlTransactionManager;

pub use aphel_sdk::configuration::{ConfigSectionBuild, ConfigSectionFactory};

pub fn builtin_sections(
    pool: &MySqlPool,
    registry: Arc<RecordTypeRegistry>,
) -> ConfigSectionRegistry<Tx> {
    let definitions = || MySqlFieldDefinitionRepository::new(pool.clone());
    let mut sections: Vec<(u16, Arc<dyn ConfigSection<Tx>>)> = vec![(
        20,
        Arc::new(FieldsSection::new(
            registry.clone(),
            definitions(),
            MySqlCustomFieldValueRepository::new(pool.clone()),
            MySqlJobQueue::new(pool.clone()),
        )),
    )];
    sections.push((
        4,
        Arc::new(RolesSection::new(MySqlRoleRepository::new(pool.clone()))),
    ));
    sections.push((
        5,
        Arc::new(TeamsSection::new(
            MySqlTeamRepository::new(pool.clone()),
            crate::infrastructure::mysql_keys::MySqlConfigKeyRepository::new(pool.clone()),
        )),
    ));
    let registry_types = registry.clone();
    let app = aphel_sdk::platform::modules::app();
    let mut unavailable = Vec::new();
    for (module, factory) in app.all_contributions::<ConfigSectionFactory>() {
        let section = (factory.build)(pool, &registry);
        if !app.is_enabled(module) {
            unavailable.push(section.key());
        }
        sections.push((factory.order, section));
    }
    sections.sort_by_key(|(order, _)| *order);
    let mut registry = ConfigSectionRegistry::new()
        .with_all(sections.into_iter().map(|(_, section)| section).collect())
        .with_all(app.contributions::<dyn ConfigSection<Tx>>());
    for key in unavailable {
        registry.mark_unavailable(key);
    }
    let mut fields = UnavailableFields::default();
    for definition in registry_types.definitions() {
        for field in definition
            .system_fields
            .iter()
            .filter(|field| !field.is_available())
        {
            fields.insert(definition.record_type.as_str(), field.key.as_str());
        }
    }
    registry.with_unavailable_fields(fields)
}

pub struct MySqlConfigPackagePorts {
    sections: ConfigSectionRegistry<Tx>,
    transactions: MySqlTransactionManager,
    installs: MySqlConfigInstallRepository,
    events: SharedEventPublisher,
    audit: SharedAuditLog,
}

impl MySqlConfigPackagePorts {
    pub fn new(
        pool: MySqlPool,
        registry: Arc<RecordTypeRegistry>,
        events: SharedEventPublisher,
        audit: SharedAuditLog,
    ) -> Self {
        Self {
            sections: builtin_sections(&pool, registry),
            transactions: MySqlTransactionManager::new(pool.clone()),
            installs: MySqlConfigInstallRepository::new(pool),
            events,
            audit,
        }
    }
}

impl ConfigPackagePorts for MySqlConfigPackagePorts {
    type Transactions = MySqlTransactionManager;
    type Installs = MySqlConfigInstallRepository;
    type Templates = EmbeddedTemplates;
    type Events = SharedEventPublisher;
    type Audit = SharedAuditLog;
    type Clock = SystemClock;

    fn sections(&self) -> &ConfigSectionRegistry<Tx> {
        &self.sections
    }

    fn transactions(&self) -> &Self::Transactions {
        &self.transactions
    }

    fn installs(&self) -> &Self::Installs {
        &self.installs
    }

    fn templates(&self) -> &Self::Templates {
        &EmbeddedTemplates
    }

    fn events(&self) -> &Self::Events {
        &self.events
    }

    fn audit(&self) -> &Self::Audit {
        &self.audit
    }

    fn clock(&self) -> &Self::Clock {
        &SystemClock
    }
}

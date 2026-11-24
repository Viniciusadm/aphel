use std::sync::Arc;

use sqlx::MySqlPool;

use crate::application::NotificationPorts;
use crate::infrastructure::{
    MySqlNotificationDirectory, MySqlNotificationPreferenceRepository, MySqlNotificationRepository,
};
use aphel_sdk::platform::application::fields::RecordTypeRegistry;
use aphel_sdk::platform::infrastructure::auth::SystemClock;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::platform::infrastructure::platform::SharedJobQueue;
use aphel_sdk::platform::infrastructure::transactions::MySqlTransactionManager;

#[derive(Clone)]
pub struct MySqlNotificationPorts {
    transactions: MySqlTransactionManager,
    notifications: MySqlNotificationRepository,
    preferences: MySqlNotificationPreferenceRepository,
    directory: MySqlNotificationDirectory,
    jobs: SharedJobQueue,
    events: MySqlEventPublisher,
}

impl MySqlNotificationPorts {
    pub fn new(pool: MySqlPool, registry: Arc<RecordTypeRegistry>, jobs: SharedJobQueue) -> Self {
        Self {
            transactions: MySqlTransactionManager::new(pool.clone()),
            notifications: MySqlNotificationRepository::new(pool.clone()),
            preferences: MySqlNotificationPreferenceRepository::new(pool.clone()),
            directory: MySqlNotificationDirectory::new(pool, registry),
            jobs,
            events: MySqlEventPublisher::new(),
        }
    }
}

impl NotificationPorts for MySqlNotificationPorts {
    type Transactions = MySqlTransactionManager;
    type Notifications = MySqlNotificationRepository;
    type Preferences = MySqlNotificationPreferenceRepository;
    type Directory = MySqlNotificationDirectory;
    type Jobs = SharedJobQueue;
    type Clock = SystemClock;
    type Events = MySqlEventPublisher;

    fn transactions(&self) -> &Self::Transactions {
        &self.transactions
    }

    fn notifications(&self) -> &Self::Notifications {
        &self.notifications
    }

    fn preferences(&self) -> &Self::Preferences {
        &self.preferences
    }

    fn directory(&self) -> &Self::Directory {
        &self.directory
    }

    fn jobs(&self) -> &Self::Jobs {
        &self.jobs
    }

    fn clock(&self) -> &Self::Clock {
        &SystemClock
    }

    fn events(&self) -> &Self::Events {
        &self.events
    }
}

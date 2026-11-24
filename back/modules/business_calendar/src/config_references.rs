use std::collections::{BTreeSet, HashMap};

use uuid::Uuid;

use crate::section::{CALENDAR_KIND, CALENDARS_SECTION, PackageCalendar};
use crate::store::CalendarStore;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::{
    ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigurationReferences, assign_keys, parse_section,
};
use aphel_sdk::platform::database::Db;

const KINDS: &[ConfigReferenceKind] = &[CALENDAR_KIND];

pub(crate) struct References;

#[async_trait::async_trait]
impl ConfigurationReferences for References {
    fn kinds(&self) -> &'static [ConfigReferenceKind] {
        KINDS
    }

    fn package_keys(
        &self,
        package: &ConfigPackage,
        _kind: ConfigReferenceKind,
    ) -> BTreeSet<String> {
        package
            .section(CALENDARS_SECTION)
            .and_then(|content| parse_section::<Vec<PackageCalendar>>(content).ok())
            .unwrap_or_default()
            .into_iter()
            .map(|entry| entry.key)
            .collect()
    }

    async fn keys(
        &self,
        pool: &Db,
        kind: ConfigReferenceKind,
    ) -> Result<HashMap<Uuid, String>, AppError> {
        let calendars = CalendarStore::new(pool.clone()).names().await?;
        let stored = ConfigKeyClient::new(pool.clone()).keys(kind).await?;
        Ok(assign_keys(
            calendars.iter().map(|(id, name)| (*id, name.as_str())),
            &stored,
        )
        .into_iter()
        .map(|keyed| (keyed.id, keyed.key))
        .collect())
    }
}

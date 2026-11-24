use std::collections::{BTreeSet, HashMap};

use uuid::Uuid;

use crate::section::{PackageService, SERVICE_KIND, SERVICES_SECTION};
use crate::store;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::{
    ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigurationReferences, assign_keys, parse_section,
};
use aphel_sdk::platform::database::Db;

const KINDS: &[ConfigReferenceKind] = &[SERVICE_KIND];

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
            .section(SERVICES_SECTION)
            .and_then(|content| parse_section::<Vec<PackageService>>(content).ok())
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
        let services = store::all(pool).await?;
        let stored = ConfigKeyClient::new(pool.clone()).keys(kind).await?;
        Ok(assign_keys(
            services
                .iter()
                .map(|service| (service.id, service.name.as_str())),
            &stored,
        )
        .into_iter()
        .map(|keyed| (keyed.id, keyed.key))
        .collect())
    }
}

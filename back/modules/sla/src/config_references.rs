use std::collections::{BTreeSet, HashMap};

use uuid::Uuid;

use crate::section::{POLICIES_SECTION, POLICY_KIND, PackagePolicy};
use crate::store;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::{
    ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigurationReferences, assign_keys, parse_section,
};
use aphel_sdk::platform::database::Db;

const KINDS: &[ConfigReferenceKind] = &[POLICY_KIND];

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
            .section(POLICIES_SECTION)
            .and_then(|content| parse_section::<Vec<PackagePolicy>>(content).ok())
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
        let mut policies = store::policies(pool).await?;
        policies.sort_by(|left, right| {
            left.created_at
                .cmp(&right.created_at)
                .then(left.id.cmp(&right.id))
        });
        let stored = ConfigKeyClient::new(pool.clone()).keys(kind).await?;
        Ok(assign_keys(
            policies
                .iter()
                .map(|policy| (policy.id, policy.name.as_str())),
            &stored,
        )
        .into_iter()
        .map(|keyed| (keyed.id, keyed.key))
        .collect())
    }
}

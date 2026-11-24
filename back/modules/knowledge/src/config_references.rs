use std::collections::{BTreeSet, HashMap};

use uuid::Uuid;

use crate::section::{ARTICLE_KIND, ARTICLES_SECTION, PackageArticle, articles, context};
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::{
    ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigurationReferences, assign_keys, parse_section,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;

const KINDS: &[ConfigReferenceKind] = &[ARTICLE_KIND];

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
            .section(ARTICLES_SECTION)
            .and_then(|content| parse_section::<Vec<PackageArticle>>(content).ok())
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
        let scope = AccessScope::system();
        let ctx = context(&scope).await?;
        let found = articles(&ctx).await?;
        let stored = ConfigKeyClient::new(pool.clone()).keys(kind).await?;
        Ok(assign_keys(
            found
                .iter()
                .map(|article| (article.id, article.title.as_str())),
            &stored,
        )
        .into_iter()
        .map(|keyed| (keyed.id, keyed.key))
        .collect())
    }
}

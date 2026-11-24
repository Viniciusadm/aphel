pub mod application;
mod catalog_service;
pub mod dto;
pub mod http;
pub mod infrastructure;
mod key_service;
mod package_service;
pub mod versions_dto;
pub mod versions_http;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Module};
pub const KEY: &str = "config_packages";
pub struct ConfigPackagesModule;
impl Module for ConfigPackagesModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(
            KEY,
            "Configuration packages",
            aphel_sdk::platform::modules::builder::APHEL_VERSION,
        )
        .plugin_toml(include_str!("../plugin.toml"))
        .enabled_by_default()
        .migration(aphel_kernel::modules::Migration::new(
            1,
            "create config package installs",
            include_str!("../migrations/1000_create_config_package_installs.sql"),
        ))
        .migration(aphel_kernel::modules::Migration::new(
            2,
            "create config package versions",
            include_str!("../migrations/2170_create_config_package_versions.sql"),
        ))
        .owned_tables(&[
            "config_package_installs",
            "config_package_versions",
            "config_package_version_items",
        ])
    }
    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contract(aphel_contract_configuration::DESCRIPTOR);
        app.provide::<dyn aphel_sdk::configuration::versioning::ConfigurationVersions>(
            std::sync::Arc::new(package_service::Packages),
        );
        app.provide::<dyn aphel_sdk::configuration::ConfigurationPackages>(std::sync::Arc::new(
            package_service::Packages,
        ));
        app.contribute::<dyn aphel_sdk::platform::application::installer::BlueprintConfigurator>(
            std::sync::Arc::new(package_service::TemplateInstaller),
        );
        app.provide::<dyn aphel_sdk::configuration::ConfigurationCatalog>(std::sync::Arc::new(
            catalog_service::Catalog,
        ));
        app.provide::<dyn aphel_sdk::configuration::ConfigurationKeys>(std::sync::Arc::new(
            key_service::Keys,
        ));
        app.contribute(std::sync::Arc::new(
            crate::application::versioning::fragments::SectionFragmentLayout {
                section: "fields",
                collections: vec![
                    crate::application::versioning::fragments::FragmentCollection {
                        path: None,
                        kind: "field",
                        key_fields: &["record_type", "key"],
                    },
                ],
            },
        ));

        app.contribute::<dyn aphel_sdk::configuration::ConfigurationReferences>(
            std::sync::Arc::new(crate::application::sections::TeamReferences),
        );
        app.openapi_tag("config-packages", "Configuration packages")
            .routes(|_| http::router().merge(versions_http::router()));
        app.contribute::<dyn aphel_kernel::modules::ReferenceKeySource>(std::sync::Arc::new(
            KeySource,
        ));
        Ok(())
    }
}
struct KeySource;
#[async_trait::async_trait]
impl aphel_kernel::modules::ReferenceKeySource for KeySource {
    async fn stable_key(
        &self,
        ctx: &aphel_kernel::Ctx<'_>,
        kind: aphel_contract::ReferenceKind,
        id: &str,
    ) -> Result<Option<String>, AppError> {
        infrastructure::mysql_keys::stable_key(ctx.pool(), kind.key(), id).await
    }
    async fn resolve_key(
        &self,
        ctx: &aphel_kernel::Ctx<'_>,
        kind: aphel_contract::ReferenceKind,
        key: &str,
    ) -> Result<Option<String>, AppError> {
        infrastructure::mysql_keys::item_of_key(ctx.pool(), kind.key(), key).await
    }
}

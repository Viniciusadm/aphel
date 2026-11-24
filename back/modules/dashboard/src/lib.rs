pub mod engine;
pub mod engine_domain;
pub mod repository;
pub use aphel_sdk::dashboard::DashboardWidget;
pub(crate) mod activity;
pub(crate) mod board_http;
pub(crate) mod board_section;
pub(crate) mod boards;
pub mod dto;
pub(crate) mod http;
pub(crate) mod layout;
pub(crate) mod queries;
pub(crate) mod section;
pub(crate) mod service;
pub(crate) mod store;
pub(crate) mod widgets;

use std::sync::Arc;

use aphel_kernel::modules::Migration;

use crate::widgets::{PendingCenterWidget, RecentActivityWidget, ReportTotalsWidget};
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Module};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub const KEY: &str = "dashboard";

pub struct DashboardModule;

impl Module for DashboardModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Dashboard", APHEL_VERSION)
            .description(
                "Home dashboard: widget catalog and data, per-user layout, the organization default layout and named boards for TVs and rooms",
            )
            .enabled_by_default()
            .migration(Migration::new(
                1,
                "create dashboard layouts",
                include_str!("../migrations/0001_create_dashboard_layouts.sql"),
            ))
            .migration(Migration::new(
                2,
                "create dashboard default layouts",
                include_str!("../migrations/0002_create_dashboard_default_layouts.sql"),
            ))
            .migration(Migration::new(
                3,
                "create dashboard boards",
                include_str!("../migrations/0003_create_dashboard_boards.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contribute(std::sync::Arc::new(
            aphel_sdk::configuration::versioning::fragments::SectionFragmentLayout {
                section: "dashboard",
                collections: vec![
                    aphel_sdk::configuration::versioning::fragments::FragmentCollection {
                        path: None,
                        kind: "dashboard_layout",
                        key_fields: &[],
                    },
                ],
            },
        ));

        app.contribute(std::sync::Arc::new(aphel_sdk::configuration::ConfigSectionFactory::new(
            130,
            |pool, registry| {
                let _ = registry;
                std::sync::Arc::new(crate::section::DashboardSection::new(crate::engine::WidgetRegistry::<crate::repository::MySqlDashboardPorts>::builtin().providers().map(|provider| (provider.key().to_owned(), provider.reference_settings())).collect(), crate::store::LayoutStore::new(pool.clone()), pool.clone()))
            },
        )));
        app.contribute(std::sync::Arc::new(aphel_sdk::configuration::ConfigSectionFactory::new(
            131,
            |pool, _registry| {
                std::sync::Arc::new(crate::board_section::BoardsSection::new(
                    crate::engine::WidgetRegistry::<crate::repository::MySqlDashboardPorts>::builtin()
                        .providers()
                        .map(|provider| (provider.key().to_owned(), provider.reference_settings()))
                        .collect(),
                    pool.clone(),
                ))
            },
        )));
        app.openapi_tag(
            http::TAG,
            "Dashboard widgets, their data and the per-user layout",
        )
        .routes(|_| http::router().merge(board_http::router()));
        app.permission(
            aphel_sdk::platform::domain::access::PermissionDefinition::administrative(
                aphel_sdk::platform::domain::access::Permission::from_static(boards::MANAGE_BOARDS),
            ),
        );
        let widgets: [DashboardWidget; 3] = [
            Arc::new(PendingCenterWidget),
            Arc::new(RecentActivityWidget),
            Arc::new(ReportTotalsWidget),
        ];
        for widget in widgets {
            app.contribute::<dyn crate::engine::WidgetProvider<crate::repository::MySqlDashboardPorts>>(widget);
        }
        Ok(())
    }
}

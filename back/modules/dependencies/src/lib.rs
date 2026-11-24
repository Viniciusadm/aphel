mod ai_context;
mod hooks;
mod http;
mod service;
mod store;

use std::sync::Arc;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, DEFAULT_PRIORITY, Manifest, Migration, Module};
use aphel_kernel::records::{RecordPurged, RecordSaved, RecordValidating};
use aphel_sdk::dependencies::{DependencyWriter, KEY};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub struct DependenciesModule;

impl Module for DependenciesModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Dependencies", APHEL_VERSION)
            .description(
                "\"Record A depends on record B\" between staged records of any type: blocks closing while a dependency is open, refuses cycles and announces when dependencies finish",
            )
            .depends_on("workflow", "*")
            .owned_tables(&["record_dependencies"])
            .migration(Migration::new(
                1,
                "create record dependencies",
                include_str!("../migrations/0001_create_record_dependencies.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contract(aphel_sdk::dependencies::DESCRIPTOR);
        app.provide::<dyn DependencyWriter>(Arc::new(service::Writer));
        app.contribute::<dyn aphel_sdk::ai::AiContextSource>(Arc::new(ai_context::AiDependencies));
        app.on(RecordValidating, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::block_done_with_open_dependencies(ctx, args))
        })
        .on(RecordSaved, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::announce_resolved(ctx, args))
        })
        .on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(hooks::forget(ctx, args))
        });
        app.openapi_tag(
            http::TAG,
            "Dependencies between records: what blocks what, and the guard on closing",
        )
        .routes(|_| http::router());
        Ok(())
    }
}

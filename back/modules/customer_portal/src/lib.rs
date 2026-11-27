mod http;
mod roles;
mod sections;
mod service;
mod store;

use async_trait::async_trait;
use serde_json::{Value, json};

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, HookCtx, Manifest, Migration, Module, ModuleCtx,
};
use aphel_kernel::records::{RecordPurged, RemovedRecord};
use aphel_sdk::customer_portal::KEY;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub(crate) const TAG: &str = "customer_portal";
pub(crate) const MANAGE: Permission = Permission::from_static("customer_portal.manage");
const DESCRIPTION: &str = "The customer area on the site: people of a client company sign in with their own account, switch between the companies they reach and see the sections modules and plugins contribute (documents, requests, finance, payroll), each limited by the person's role in that company";

async fn forget(ctx: &mut HookCtx<'_>, args: &RemovedRecord) -> Result<(), AppError> {
    let id = args.record.record_id.to_string();
    match args.record_type.as_str() {
        aphel_sdk::people::RECORD_TYPE => store::delete_person(ctx.tx, &id).await,
        aphel_sdk::organizations::RECORD_TYPE => store::delete_company(ctx.tx, &id).await,
        _ => Ok(()),
    }
}

pub struct CustomerPortalModule;

#[async_trait]
impl Module for CustomerPortalModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Customer area", APHEL_VERSION)
            .description(DESCRIPTION)
            .depends_on("site", "*")
            .depends_on(aphel_sdk::people::KEY, "*")
            .owned_tables(&["customer_portal_access"])
            .migration(Migration::new(
                1,
                "create customer area access",
                include_str!("../migrations/0001_create_customer_portal.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin", "manager"]);
        app.openapi_tag(
            TAG,
            "Customer area: who reaches which company, with which role",
        )
        .routes(|_| http::router());
        app.on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(forget(ctx, args))
        });
        Ok(())
    }

    async fn export_data(&self, ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        Ok(json!({ "accesses_total": store::count(ctx.pool).await? }))
    }

    async fn purge_data(&self, _ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        store::purge(tx).await
    }
}

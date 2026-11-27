mod http;
mod roles;
mod sections;
mod service;
mod site;
mod store;

use async_trait::async_trait;
use serde_json::{Value, json};

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, HookCtx, Manifest, Migration, Module, ModuleCtx, OperationFuture,
    OperationSpec, operation_input, operation_output,
};
use aphel_kernel::records::{RecordPurged, RemovedRecord};
use aphel_sdk::customer_portal::{ACCESS_OPERATION, KEY};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::{OperationKey, operation};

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

const OP_ACCESS: OperationKey<Value, Value> = operation!(ACCESS_OPERATION);

#[derive(serde::Deserialize)]
struct AccessInput {
    person_id: String,
    company_id: String,
}

fn access<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: AccessInput = operation_input(input)?;
        let denied =
            || AppError::forbidden_code("customer_portal_no_access", "no access to this company");
        let person = uuid::Uuid::parse_str(input.person_id.trim()).map_err(|_| denied())?;
        let company = uuid::Uuid::parse_str(input.company_id.trim()).map_err(|_| denied())?;
        let row = store::find_pair(ctx.pool(), person, company)
            .await?
            .ok_or_else(denied)?;
        let sections: Vec<String> = site::section_entries(ctx)
            .into_iter()
            .filter(|entry| site::allowed(entry, &row.role))
            .map(|entry| entry.key)
            .collect();
        operation_output(json!({ "role": row.role, "sections": sections }))
    })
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
        app.contribute::<dyn aphel_contract_site::SiteContentSource>(std::sync::Arc::new(
            site::PortalSite,
        ));
        app.contribute::<dyn aphel_contract_site::SiteApiHandler>(std::sync::Arc::new(
            site::PortalApi,
        ));
        app.operation(
            OP_ACCESS,
            OperationSpec::read(
                "Check that a person reaches a company in the customer area, for plugin sections serving a signed-in customer (request.customer.person_id): { person_id, company_id } -> { role, sections: [section keys the role sees] }, or 403 customer_portal_no_access",
            ),
            access,
        );
        Ok(())
    }

    async fn export_data(&self, ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        Ok(json!({ "accesses_total": store::count(ctx.pool).await? }))
    }

    async fn purge_data(&self, _ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        store::purge(tx).await
    }
}

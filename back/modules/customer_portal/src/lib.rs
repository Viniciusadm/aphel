mod bulk;
mod http;
mod roles;
mod sections;
mod service;
mod sign_in;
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
    #[serde(default)]
    person_id: Option<String>,
    #[serde(default)]
    customer_id: Option<String>,
    company_id: String,
}

async fn person_of_customer(customer_id: &str) -> Result<Option<uuid::Uuid>, AppError> {
    let Ok(id) = uuid::Uuid::parse_str(customer_id.trim()) else {
        return Ok(None);
    };
    let runtime = aphel_sdk::runtime()?;
    let scope = aphel_sdk::platform::domain::access::AccessScope::system();
    let ctx = runtime.ctx(&scope).await?;
    Ok(ctx
        .load_record(aphel_contract_site::CUSTOMER_RECORD_TYPE, id)
        .await?
        .and_then(|customer| {
            customer
                .get("person_id")
                .and_then(Value::as_str)
                .and_then(|person| uuid::Uuid::parse_str(person).ok())
        }))
}

fn access<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: AccessInput = operation_input(input)?;
        let denied =
            || AppError::forbidden_code("customer_portal_no_access", "no access to this company");
        let person = match (input.person_id.as_deref(), input.customer_id.as_deref()) {
            (Some(person), _) if !person.trim().is_empty() => {
                uuid::Uuid::parse_str(person.trim()).map_err(|_| denied())?
            }
            (_, Some(customer)) => person_of_customer(customer).await?.ok_or_else(denied)?,
            _ => return Err(denied()),
        };
        let company = uuid::Uuid::parse_str(input.company_id.trim()).map_err(|_| denied())?;
        let row = store::find_pair(ctx.pool(), person, company)
            .await?
            .ok_or_else(denied)?;
        let visible: Vec<site::SectionEntry> = site::section_entries(ctx)
            .into_iter()
            .filter(|entry| site::allowed(entry, &row.role))
            .collect();
        let mut slots: Vec<String> = visible
            .iter()
            .flat_map(|entry| entry.slots.clone())
            .collect();
        slots.sort();
        slots.dedup();
        let sections: Vec<String> = visible.into_iter().map(|entry| entry.key).collect();
        operation_output(
            json!({ "role": row.role, "sections": sections, "slots": slots, "person_id": person }),
        )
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
        app.job(bulk::handler);
        app.on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(forget(ctx, args))
        });
        app.contribute::<dyn aphel_contract_site::SiteContentSource>(std::sync::Arc::new(
            site::PortalSite,
        ));
        app.contribute::<dyn aphel_contract_site::SiteApiHandler>(std::sync::Arc::new(
            site::PortalApi,
        ));
        app.contribute::<dyn aphel_contract_site::SiteSignInIdentifiers>(std::sync::Arc::new(
            sign_in::PortalSignIn,
        ));
        app.operation(
            OP_ACCESS,
            OperationSpec::read(
                "Check that a person reaches a company in the customer area, for plugin sections serving a signed-in customer: { customer_id (request.customer.id) or person_id, company_id } -> { role, sections: [section keys the role sees], slots: [customer_portal.slot names those sections reserve], person_id }, or 403 customer_portal_no_access",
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

mod http;
mod identity;
mod pkcs12;
mod service;
mod store;
mod triggers;

use std::sync::Arc;

use async_trait::async_trait;
use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_contract_automation::AutomationBuilder;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, DEFAULT_PRIORITY, HookCtx, Manifest, Migration, Module, ModuleCtx, OperationFuture,
    OperationSpec, WorkerParts, operation_input, operation_output,
};
use aphel_kernel::records::{RecordPurged, RemovedRecord};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::public_events::{
    PublicEventDefinition, PublicResource, event,
};
use aphel_sdk::platform::application::shared::{JobContext, JobHandler};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{AccessScope, Permission, PermissionDefinition};
use aphel_sdk::platform::modules::builder::APHEL_VERSION;
use aphel_sdk::{OperationKey, operation};

pub(crate) const KEY: &str = "certificates";
pub(crate) const TAG: &str = "certificates";
pub(crate) const VIEW: Permission = Permission::from_static("certificates.view");
pub(crate) const MANAGE: Permission = Permission::from_static("certificates.manage");
pub(crate) const USE: Permission = Permission::from_static("certificates.use");
const EXPIRING_JOB: &str = "certificates.expiring";
const EXPIRING_CRON: &str = "0 0 7 * * *";
const DESCRIPTION: &str = "A vault of A1 digital certificates (PKCS#12) per record: only the password given opens a file and its holder, read with the profiles that plugins contribute, must be the record's document, the private key stays encrypted, the holder, responsible person, authority and validity are read from it, expiry is announced to automations, and authorized modules and plugins sign with a record's certificate, each use audited";

const REQUEST_RESOURCE: PublicResource = PublicResource::payload("certificates.certificate");
const PUBLIC_EVENTS: &[PublicEventDefinition] = &[
    event(
        "certificate.added",
        REQUEST_RESOURCE,
        "An A1 certificate was stored for a record",
    ),
    event(
        "certificate.replaced",
        REQUEST_RESOURCE,
        "A new A1 certificate replaced the one of a record",
    ),
    event(
        "certificate.removed",
        REQUEST_RESOURCE,
        "The A1 certificate of a record was removed",
    ),
    event(
        "certificate.expiring",
        REQUEST_RESOURCE,
        "The A1 certificate of a record expires in 30, 15, 7 or 1 day",
    ),
    event(
        "certificate.expired",
        REQUEST_RESOURCE,
        "The A1 certificate of a record expired",
    ),
];

const OP_SIGN: OperationKey<Value, Value> = operation!("certificates.sign");
const OP_INFO: OperationKey<Value, Value> = operation!("certificates.info");

#[derive(Deserialize)]
struct SignInput {
    record_type: String,
    record_id: String,
    #[serde(default = "default_algorithm")]
    algorithm: String,
    data_base64: String,
    #[serde(default)]
    purpose: Option<String>,
}

fn default_algorithm() -> String {
    "rsa_pkcs1_sha256".to_owned()
}

#[derive(Deserialize)]
struct RecordInput {
    record_type: String,
    record_id: String,
}

fn parse_record(record_id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(record_id.trim()).map_err(|_| service::not_found())
}

const MAX_SIGN_BYTES: usize = 1024 * 1024;

fn sign<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: SignInput = operation_input(input)?;
        let data = STANDARD
            .decode(input.data_base64.trim())
            .ok()
            .filter(|bytes| bytes.len() <= MAX_SIGN_BYTES)
            .ok_or_else(|| {
                AppError::Validation("data_base64 must be base64 of at most 1 MB".to_owned())
            })?;
        let signed = service::sign(
            ctx,
            input.record_type.trim(),
            parse_record(&input.record_id)?,
            input.algorithm.trim(),
            &data,
            input.purpose.as_deref(),
        )
        .await?;
        operation_output(json!({
            "signature_base64": STANDARD.encode(&signed.signature),
            "chain": signed.chain,
            "holder_name": signed.row.holder_name,
            "holder_document": signed.row.holder_document,
            "not_after": signed.row.not_after.to_rfc3339(),
        }))
    })
}

fn info<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: RecordInput = operation_input(input)?;
        if ctx.scope.scope_for(&USE).is_none() && ctx.scope.scope_for(&VIEW).is_none() {
            ctx.scope.require(&MANAGE)?;
        }
        let row = store::of_record(
            ctx.pool(),
            input.record_type.trim(),
            parse_record(&input.record_id)?,
        )
        .await?
        .ok_or_else(service::not_found)?;
        operation_output(json!({
            "kind": row.kind,
            "holder_name": row.holder_name,
            "holder_document": row.holder_document,
            "issuer": row.issuer,
            "not_after": row.not_after.to_rfc3339(),
            "status": service::status(&row),
            "chain": row.chain,
        }))
    })
}

struct Identities;

#[async_trait]
impl aphel_sdk::certificates::RecordIdentityProvider for Identities {
    async fn client_identity(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record_id: Uuid,
        purpose: &str,
    ) -> Result<aphel_sdk::certificates::Secret, AppError> {
        service::client_identity(ctx, record_type, record_id, purpose).await
    }

    async fn export_pkcs12(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record_id: Uuid,
        purpose: &str,
    ) -> Result<(Vec<u8>, aphel_sdk::certificates::Secret), AppError> {
        service::export_pkcs12(ctx, record_type, record_id, purpose).await
    }
}

struct ExpiringHandler;

#[async_trait]
impl JobHandler for ExpiringHandler {
    fn kind(&self) -> &str {
        EXPIRING_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let runtime = aphel_sdk::runtime()?;
        let scope = AccessScope::system();
        let ctx = runtime.ctx(&scope).await?;
        service::notify_expiring(&ctx).await
    }
}

async fn forget(ctx: &mut HookCtx<'_>, args: &RemovedRecord) -> Result<(), AppError> {
    let runtime = aphel_sdk::runtime()?;
    let scope = AccessScope::system();
    let service_ctx = runtime.ctx(&scope).await?;
    service::forget_record(
        &service_ctx,
        ctx.tx,
        args.record_type.as_str(),
        &args.record.record_id.to_string(),
    )
    .await
}

pub struct CertificatesModule;

#[async_trait]
impl Module for CertificatesModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Digital certificates", APHEL_VERSION)
            .description(DESCRIPTION)
            .owned_tables(&["certificates"])
            .migration(Migration::new(
                1,
                "create certificates",
                include_str!("../migrations/0001_create_certificates.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.permission(PermissionDefinition::administrative(VIEW))
            .grant_to(["admin", "manager"]);
        app.permission(PermissionDefinition::administrative(MANAGE))
            .grant_to(["admin"]);
        app.permission(PermissionDefinition::administrative(USE))
            .grant_to(["admin", "manager"]);
        app.openapi_tag(TAG, "A1 digital certificates of records")
            .routes(|_| http::router())
            .triggers(triggers::certificate_triggers())
            .worker(|_| {
                WorkerParts::default()
                    .handler(Arc::new(ExpiringHandler))
                    .schedule(
                        ScheduledJobDefinition::new(EXPIRING_JOB, EXPIRING_CRON)
                            .expect("the certificates expiring cron expression is valid")
                            .with_max_attempts(1),
                    )
            });
        app.operation(
            OP_SIGN,
            OperationSpec::write(
                "Sign data with the A1 certificate of a record (needs certificates.use; each use is audited as certificate.used): { record_type, record_id, algorithm?: rsa_pkcs1_sha256|rsa_pkcs1_sha512, data_base64 (up to 1 MB), purpose? } -> { signature_base64, chain: [base64 DER, leaf first], holder_name, holder_document, not_after }",
            ),
            sign,
        );
        app.operation(
            OP_INFO,
            OperationSpec::read(
                "The A1 certificate of a record without the key: { record_type, record_id } -> { kind, holder_name, holder_document, issuer, not_after, status: ok|expiring|expired, chain }",
            ),
            info,
        );
        app.contribute::<dyn aphel_sdk::certificates::RecordIdentityProvider>(Arc::new(Identities));
        app.on(RecordPurged, DEFAULT_PRIORITY, |ctx, args| {
            Box::pin(forget(ctx, args))
        });
        for definition in PUBLIC_EVENTS {
            app.public_event(*definition);
        }
        Ok(())
    }

    async fn export_data(&self, ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        Ok(json!({
            "certificates_total": store::all_ids(ctx.pool).await?.len(),
            "private_keys": "never exported",
        }))
    }

    async fn purge_data(&self, _ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        store::purge(tx).await
    }
}

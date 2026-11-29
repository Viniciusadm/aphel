use aphel_contract_automation::AutomationBuilder;
pub(crate) mod delivery;
pub(crate) mod exposed_operations;
pub(crate) mod http;
pub(crate) mod provider;
pub(crate) mod runtime;
pub(crate) mod service;
pub(crate) mod store;
pub(crate) mod triggers;

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::domain::UserId;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{
    AppBuilder, Manifest, Migration, Module, ModuleCtx, SettingField, SettingKind, module_settings,
};
use aphel_sdk::platform::application::access::{AccessRepository, build_access_scope};
use aphel_sdk::platform::application::files::{FileReferenceColumn, FileReferenceSource};
use aphel_sdk::platform::application::public_events::{
    PublicEventDefinition, PublicResource, event,
};
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::{AccessScope, Permission, PermissionDefinition};
use aphel_sdk::platform::infrastructure::repositories::mysql_access::MySqlAccessRepository;
use aphel_sdk::platform::modules::builder::APHEL_VERSION;

pub(crate) const KEY: &str = "esign";
pub(crate) const TAG: &str = "esign";
pub(crate) const SEND: Permission = Permission::from_static("esign.send");
pub(crate) const VIEW: Permission = Permission::from_static("esign.view");
pub(crate) const QUEUED: &str = "esign.queued";
pub(crate) const CANCEL_QUEUED: &str = "esign.cancel_queued";
pub(crate) const FAILED: &str = "esign.failed";
pub(crate) const SENT: &str = "esign.sent";
pub(crate) const SIGNED: &str = "esign.signed";
pub(crate) const REFUSED: &str = "esign.refused";
pub(crate) const CANCELLED: &str = "esign.cancelled";
pub(crate) const COMPLETED: &str = "esign.completed";
pub(crate) const EXPIRED: &str = "esign.expired";
pub(crate) const SIGNED_FILE_ATTACHED: &str = "esign.signed_file_attached";
pub(crate) const SIGNED_FILE_EMAILED: &str = "esign.signed_file_emailed";

const REQUEST_RESOURCE: PublicResource = PublicResource::payload("esign.request");

const PUBLIC_EVENTS: &[PublicEventDefinition] = &[
    event(
        QUEUED,
        REQUEST_RESOURCE,
        "A signature request was queued for delivery",
    ),
    event(
        CANCEL_QUEUED,
        REQUEST_RESOURCE,
        "A signature cancellation was queued",
    ),
    event(
        FAILED,
        REQUEST_RESOURCE,
        "A signature delivery could not be confirmed",
    ),
    event(
        SENT,
        REQUEST_RESOURCE,
        "A document of a record was sent for electronic signature",
    ),
    event(
        SIGNED,
        REQUEST_RESOURCE,
        "A signer signed a document of a record",
    ),
    event(
        REFUSED,
        REQUEST_RESOURCE,
        "A signer refused a document of a record",
    ),
    event(
        CANCELLED,
        REQUEST_RESOURCE,
        "A signature request of a record was cancelled",
    ),
    event(
        COMPLETED,
        REQUEST_RESOURCE,
        "Every signer signed a document of a record",
    ),
    event(
        EXPIRED,
        REQUEST_RESOURCE,
        "A signature request of a record expired",
    ),
    event(
        SIGNED_FILE_ATTACHED,
        REQUEST_RESOURCE,
        "The signed file was attached to the record",
    ),
    event(
        SIGNED_FILE_EMAILED,
        REQUEST_RESOURCE,
        "The signed file was sent by e-mail from the signature request",
    ),
];
pub(crate) const ATTACH_SIGNED_SETTING: &str = "attach_signed_document";

pub(crate) fn job_kind(kind: &str) -> String {
    format!("{KEY}.{kind}")
}

pub(crate) fn job_unique_key(key: &str) -> String {
    format!("{KEY}.{key}")
}

pub(crate) async fn settings(ctx: &Ctx<'_>) -> Result<Value, AppError> {
    module_settings(ctx.pool(), KEY).await
}

pub(crate) fn user_uuid(scope: &AccessScope) -> Result<Uuid, AppError> {
    Uuid::parse_str(scope.user_id().as_str()).map_err(|error| AppError::Internal(error.to_string()))
}

pub(crate) fn can(scope: &AccessScope, permission: &Permission) -> bool {
    scope.scope_for(permission).is_some()
}

pub(crate) async fn scope_for_user(
    ctx: &Ctx<'_>,
    user_id: Uuid,
) -> Result<Option<AccessScope>, AppError> {
    let user = UserId::new(user_id.to_string())?;
    let Some(access) = MySqlAccessRepository::new(ctx.pool().clone())
        .load_access(&user)
        .await?
    else {
        return Ok(None);
    };
    let scope = build_access_scope(user, access);
    Ok(scope.module_enabled(KEY).then_some(scope))
}

#[derive(Debug, Clone, Copy, Default)]
pub(crate) struct EsignFileReferences;

impl FileReferenceSource for EsignFileReferences {
    fn file_columns(&self) -> Vec<FileReferenceColumn> {
        vec![
            FileReferenceColumn::new("esign_requests", "file_id"),
            FileReferenceColumn::new("esign_requests", "signed_file_id"),
        ]
    }
}

pub struct EsignModule;

#[async_trait]
impl Module for EsignModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Electronic signature", APHEL_VERSION)
            .description(
                "Sends PDFs attached to any record for electronic signature, one or several signers, in order when the provider supports it, through the providers that plugins contribute to `documents.signature_provider`, and tracks their status. It has no legal validity of its own: validity comes from the provider",
            )
            .optional("tasks")
            .setting(
                SettingField::new(
                    ATTACH_SIGNED_SETTING,
                    "Anexar o PDF assinado ao registro",
                    SettingKind::Boolean,
                )
                .default_value(json!(true)),
            )
            .migration(Migration::new(
                1,
                "create esign requests, signers and webhook receipts",
                include_str!("../migrations/0001_esign.sql"),
            ))
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contract(aphel_sdk::documents::DESCRIPTOR);
        app.openapi_tag(
            TAG,
            "Electronic signature of PDFs attached to records, through provider plugins",
        )
        .routes(|_| http::router())
        .triggers(triggers::esign_triggers())
        .worker(runtime::esign_worker)
        .contribute::<dyn FileReferenceSource>(std::sync::Arc::new(EsignFileReferences));
        app.permission(PermissionDefinition::administrative(SEND));
        for definition in PUBLIC_EVENTS {
            app.public_event(*definition);
        }
        app.permission(PermissionDefinition::administrative(VIEW));
        exposed_operations::register(app);
        Ok(())
    }

    async fn export_data(&self, ctx: &mut ModuleCtx<'_>) -> Result<Value, AppError> {
        let total = store::count_requests(ctx.pool).await?;
        Ok(json!({
            "providers": store::providers_used(ctx.pool).await?,
            "requests_total": total,
            "secrets": "not exported",
        }))
    }

    async fn purge_data(&self, _ctx: &mut ModuleCtx<'_>, tx: &mut Tx) -> Result<(), AppError> {
        store::purge(tx).await
    }
}

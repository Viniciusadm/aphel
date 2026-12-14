use aphel_kernel::modules::OperationSpec;
use aphel_sdk::{OperationKey, operation};

use serde::Deserialize;
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use uuid::Uuid;

use crate::SEND;
use crate::http::{CreateEsignRequest, present, present_many};
use crate::provider::{self, NoticeKind, WebhookNotice};
use crate::runtime::acting_scope;
use crate::service::{self, NoticeOutcome};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{OperationFuture, operation_input, operation_output};
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::ExecutionContext;

const NOTICE_NOT_ALLOWED: &str = "esign_notice_not_allowed";
const OWNER_UNAVAILABLE: &str = "esign_owner_unavailable";
const MAX_REFERENCES: usize = 20;

#[derive(Deserialize)]
struct RequestId {
    id: String,
}

fn send<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&SEND)?;
        let self_signing = input.get("signed_by").and_then(Value::as_str) == Some("provider");
        let mut input = input;
        if let Some(fields) = input.as_object_mut() {
            fields.remove("signed_by");
        }
        let request: CreateEsignRequest = operation_input(input)?;
        let mut request = request.into_input()?;
        request.self_signing = self_signing;
        let (row, signers) = service::send(ctx, ctx.scope, request).await?;
        operation_output(present(row, signers))
    })
}

fn providers<'a>(ctx: &'a Ctx<'_>, _input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        crate::http::require_viewer(ctx.scope)?;
        let items: Vec<Value> = provider::providers(ctx)
            .into_iter()
            .map(|provider| json!({ "key": provider.key, "label": provider.label, "self_signing": provider.self_signing }))
            .collect();
        operation_output(json!({ "items": items }))
    })
}

fn get<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        crate::http::require_viewer(ctx.scope)?;
        let input: RequestId = operation_input(input)?;
        let id = Uuid::parse_str(input.id.trim()).map_err(|_| service::request_not_found())?;
        let row = store::find_request(ctx.pool(), id)
            .await?
            .ok_or_else(service::request_not_found)?;
        service::load_target(ctx, ctx.scope, &service::record_of(&row)?).await?;
        let mut items = present_many(ctx, vec![row]).await?;
        operation_output(items.remove(0))
    })
}

fn cancel<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        ctx.scope.require(&SEND)?;
        let input: RequestId = operation_input(input)?;
        let id = Uuid::parse_str(input.id.trim()).map_err(|_| service::request_not_found())?;
        let row = service::cancel(ctx, ctx.scope, id).await?;
        let mut items = present_many(ctx, vec![row]).await?;
        operation_output(items.remove(0))
    })
}

#[derive(Deserialize)]
struct NoticeInput {
    event_id: String,
    event_name: String,
    #[serde(default)]
    kind: Option<NoticeKind>,
    #[serde(default)]
    references: Vec<String>,
    #[serde(default)]
    signer_email: Option<String>,
}

fn hex(bytes: &[u8]) -> String {
    bytes.iter().map(|byte| format!("{byte:02x}")).collect()
}

fn notice<'a>(ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
    Box::pin(async move {
        let input: NoticeInput = operation_input(input)?;
        let not_allowed = || {
            AppError::forbidden_code(
                NOTICE_NOT_ALLOWED,
                "only the plugin of a signature provider can deliver its notices",
            )
        };
        let caller = ExecutionContext::current()
            .filter(|execution| execution.executor_kind == ExecutionContext::PLUGIN_EXECUTOR)
            .map(|execution| execution.executor)
            .ok_or_else(not_allowed)?;
        let keys: Vec<String> = provider::providers(ctx)
            .into_iter()
            .filter(|provider| provider.source() == Some(caller.as_str()))
            .map(|provider| provider.key)
            .collect();
        if keys.is_empty() {
            return Err(not_allowed());
        }
        let event_id = input.event_id.trim();
        if event_id.is_empty() || event_id.len() > 200 {
            return Err(AppError::validation_code(
                service::INVALID_REQUEST,
                "event_id must have between 1 and 200 characters",
            ));
        }
        let references: Vec<String> = input
            .references
            .iter()
            .map(|reference| reference.trim().to_owned())
            .filter(|reference| !reference.is_empty() && reference.len() <= 128)
            .take(MAX_REFERENCES)
            .collect();
        let event_name: String = input.event_name.trim().chars().take(64).collect();
        let mut found = None;
        for key in &keys {
            if let Some(request) = store::find_by_reference(ctx.pool(), key, &references).await? {
                found = Some(request);
                break;
            }
        }
        let receipt_key = hex(&Sha256::digest(
            format!(
                "{}:{event_id}",
                found.as_ref().map_or(&keys[0], |request| &request.provider)
            )
            .as_bytes(),
        ));
        let Some(request) = found else {
            return operation_output(json!({ "result": "ignored" }));
        };
        if input.kind.is_none() {
            service::record_ignored(ctx, &receipt_key, &event_name).await?;
            return operation_output(json!({ "result": "ignored" }));
        }
        let scope = acting_scope(ctx, request.created_by)
            .await?
            .ok_or_else(|| {
                AppError::unavailable_code(
                    OWNER_UNAVAILABLE,
                    "no active member can act on this signature request",
                )
            })?;
        let notice = WebhookNotice {
            event_name,
            kind: input.kind,
            references,
            signer_email: input
                .signer_email
                .map(|email| email.trim().to_lowercase())
                .filter(|email| !email.is_empty()),
        };
        let result =
            match service::apply_notice(ctx, &scope, request.id, &notice, &receipt_key).await? {
                NoticeOutcome::Applied => "applied",
                NoticeOutcome::Ignored => "ignored",
                NoticeOutcome::Duplicate => "duplicate",
            };
        operation_output(json!({ "result": result }))
    })
}

const OP_ESIGN_SEND: OperationKey<Value, Value> = operation!("esign.send");
const OP_ESIGN_CANCEL: OperationKey<Value, Value> = operation!("esign.cancel");
const OP_ESIGN_GET: OperationKey<Value, Value> = operation!("esign.get");
const OP_ESIGN_PROVIDERS: OperationKey<Value, Value> = operation!("esign.providers");
const OP_ESIGN_NOTICE: OperationKey<Value, Value> = operation!("esign.notice");

pub(crate) fn register(app: &mut aphel_kernel::modules::AppBuilder) {
    app.operation(OP_ESIGN_SEND, OperationSpec::write("Queue a PDF attached to a record for electronic signature (needs esign.send and read access to the record): { record_type, record_id, file_id, signers: [{ name, email, contact_id? }], message?, provider?, signed_by?: \"provider\" (pick a provider that signs with its own certificates instead of naming one), ordered?, related_type?, related_id? }").durable(), send);
    app.operation(
        OP_ESIGN_PROVIDERS,
        OperationSpec::read(
            "Installed signature providers (needs esign.view or esign.send): -> { items: [{ key, label, self_signing }] }; self_signing providers sign with their own certificates and pick the signers",
        ),
        providers,
    );
    app.operation(
        OP_ESIGN_GET,
        OperationSpec::read(
            "A signature request with its status and signers (needs esign.view or esign.send and read access to the record): { id } -> { id, record_type, record_id, file_id, file_name, provider, status, signed_file_id, completed_at, signers }",
        ),
        get,
    );
    app.operation(
        OP_ESIGN_CANCEL,
        OperationSpec::write(
            "Queue cancellation of an open signature request (needs esign.send): { id }",
        )
        .durable(),
        cancel,
    );
    app.operation(
        OP_ESIGN_NOTICE,
        OperationSpec::write(
            "Deliver a notice of a signature provider (only the plugin that contributes the provider to documents.signature_provider may call it): { event_id, event_name, kind?: signer_signed|signer_refused|completed|cancelled|expired, references: [envelope or document id], signer_email? } -> { result: applied|ignored|duplicate }",
        ),
        notice,
    );
}

use async_trait::async_trait;
use chrono::Utc;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::Runtime;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{FieldChange, JobContext, JobHandler};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::deferred_authority::DeferredAuthority;

use crate::provider::{self, EnvelopeRequest, EnvelopeSigner};
use crate::{service, store};

pub(crate) struct Deliver {
    pub(crate) state: Runtime,
}

#[async_trait]
impl JobHandler for Deliver {
    fn kind(&self) -> &str {
        "esign.deliver"
    }

    async fn handle(&self, context: &JobContext, payload: Value) -> Result<(), AppError> {
        let authority = payload
            .get("authority")
            .map(|value| {
                serde_json::from_value::<
                    aphel_sdk::platform::infrastructure::deferred_authority::DeferredAuthority,
                >(value.clone())
            })
            .transpose()
            .map_err(|error| AppError::Validation(error.to_string()))?;
        let delivery = self.deliver(context, payload);
        match authority {
            Some(authority) => authority.run(delivery).await,
            None => delivery.await,
        }
    }
}

impl Deliver {
    async fn deliver(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let id = payload
            .get("request_id")
            .and_then(Value::as_str)
            .and_then(|value| Uuid::parse_str(value).ok())
            .ok_or_else(|| {
                AppError::Validation("esign.deliver requires a request id".to_owned())
            })?;
        let system = AccessScope::system();
        let ctx = self.state.ctx(&system).await?;
        let cancel = payload
            .get("cancel")
            .and_then(Value::as_bool)
            .unwrap_or(false);
        let Some(request) = store::find_request(ctx.pool(), id).await? else {
            return Ok(());
        };
        let expected = if cancel { "cancel_pending" } else { "queued" };
        if request.status != expected {
            if matches!(
                request.status.as_str(),
                "sending" | "cancelling" | "delivery_unknown"
            ) {
                return Err(AppError::conflict_code(
                    "esign_delivery_unknown",
                    "the previous provider call has an unknown outcome; reconcile it with the provider before retrying",
                ));
            }
            return Ok(());
        }
        let authority: DeferredAuthority = serde_json::from_value(payload["authority"].clone())
            .map_err(|error| AppError::Validation(error.to_string()))?;
        let result = async {
            let scope = authority.resolve(ctx.pool()).await?;
            if !scope.module_enabled(crate::KEY) {
                return Err(aphel_sdk::platform::modules::module_disabled());
            }
            scope.require(&crate::SEND)?;
            let ctx = ctx.with_scope(&scope);
            if cancel {
                reserve(&ctx, id, expected, "delivery_unknown").await?;
                service::deliver_cancel(&ctx, &scope, id).await.map(drop)
            } else {
                send(&ctx, id, &request, &payload).await
            }
        }
        .await;
        if let Err(error) = &result {
            let mut tx = ctx.begin().await?;
            if let Some(current) = store::lock_request(&mut tx, id).await?
                && matches!(
                    current.status.as_str(),
                    "queued" | "sending" | "cancel_pending" | "cancelling" | "delivery_unknown"
                )
            {
                let status = if matches!(
                    current.status.as_str(),
                    "sending" | "cancelling" | "delivery_unknown"
                ) {
                    "delivery_unknown"
                } else {
                    "failed"
                };
                store::set_request_status(&mut tx, id, status, Utc::now()).await?;
                let signers = store::signers_in_tx(&mut tx, id).await?;
                service::record_event(
                    &ctx,
                    &mut tx,
                    &system,
                    crate::FAILED,
                    service::record_of(&current)?,
                    service::event_payload(
                        &current,
                        &signers,
                        json!({ "status": status, "requested_by": current.created_by }),
                    ),
                    vec![FieldChange::new(
                        "status",
                        json!(current.status),
                        json!(status),
                    )],
                )
                .await?;
            }
            tx.commit().await?;
            tracing::warn!(%error, request_id = %id, "signature delivery failed");
        }
        result
    }
}

async fn reserve(ctx: &Ctx<'_>, id: Uuid, expected: &str, next: &str) -> Result<(), AppError> {
    let mut tx = ctx.begin().await?;
    let current = store::lock_request(&mut tx, id)
        .await?
        .ok_or_else(service::request_not_found)?;
    if current.status != expected {
        return Err(AppError::conflict_code(
            "esign_delivery_claimed",
            "the signature request is no longer pending",
        ));
    }
    store::set_request_status(&mut tx, id, next, Utc::now()).await?;
    tx.commit().await?;
    Ok(())
}

fn record_name(ctx: &Ctx<'_>, record_type: &str, record: &Value) -> Option<String> {
    let definition = ctx.registry().require(record_type).ok()?;
    definition
        .title_field
        .iter()
        .filter_map(|field| record.get(field).and_then(Value::as_str))
        .map(str::trim)
        .find(|text| !text.is_empty())
        .map(str::to_owned)
}

async fn send(
    ctx: &Ctx<'_>,
    id: Uuid,
    request: &store::RequestRow,
    _payload: &Value,
) -> Result<(), AppError> {
    let record = service::record_of(request)?;
    let target = service::load_target(ctx, ctx.scope, &record).await?;
    service::ensure_attached(ctx, ctx.scope, &record, request.file_id).await?;
    if let Some(related) = service::related_of(request) {
        service::ensure_related(ctx, ctx.scope, &related).await?;
    }
    let file = service::read_file(ctx, ctx.scope, request.file_id).await?;
    let provider = provider::find(ctx, &request.provider)?;
    let mut signers = store::signers_of(ctx.pool(), &[id]).await?;
    let name = match record_name(ctx, &request.record_type, &target) {
        Some(title) => format!("{title} - {}", file.file_name),
        None => file.file_name.clone(),
    };
    reserve(ctx, id, "queued", "delivery_unknown").await?;
    let sent = provider
        .send(
            ctx,
            &EnvelopeRequest {
                reference: id.to_string(),
                record_type: request.record_type.clone(),
                record_id: request.record_id.to_string(),
                name: name.chars().take(200).collect(),
                file_name: file.file_name,
                content: file.content,
                signers: signers
                    .iter()
                    .map(|signer| EnvelopeSigner {
                        name: signer.name.clone(),
                        email: signer.email.clone(),
                    })
                    .collect(),
                ordered: request.ordered,
                message: request.message.clone(),
            },
        )
        .await?;
    let mut tx = ctx.begin().await?;
    let mut current = store::lock_request(&mut tx, id)
        .await?
        .ok_or_else(service::request_not_found)?;
    store::set_provider_ids(&mut tx, id, &sent.envelope_id, &sent.document_id).await?;
    for (index, signer) in signers.iter_mut().enumerate() {
        signer.provider_signer_id = sent.signer_ids.get(index).cloned();
        store::set_provider_signer_id(&mut tx, signer.id, &signer.provider_signer_id).await?;
    }
    store::set_request_status(&mut tx, id, store::STATUS_SENT, Utc::now()).await?;
    current.status = store::STATUS_SENT.to_owned();
    current.provider_envelope_id = sent.envelope_id.clone();
    current.provider_document_id = Some(sent.document_id.clone());
    service::record_event(
        ctx,
        &mut tx,
        ctx.scope,
        crate::SENT,
        record,
        service::event_payload(
            &current,
            &signers,
            json!({ "requested_by": current.created_by }),
        ),
        vec![FieldChange::new(
            "status",
            json!("queued"),
            json!(store::STATUS_SENT),
        )],
    )
    .await?;
    if sent.completed {
        let now = Utc::now();
        for signer in &mut signers {
            store::set_signer_status(&mut tx, signer.id, store::SIGNER_SIGNED, now).await?;
            signer.status = store::SIGNER_SIGNED.to_owned();
        }
        store::set_request_status(&mut tx, id, store::STATUS_COMPLETED, now).await?;
        current.status = store::STATUS_COMPLETED.to_owned();
        service::record_event(
            ctx,
            &mut tx,
            ctx.scope,
            crate::COMPLETED,
            service::record_of(&current)?,
            service::event_payload(&current, &signers, json!({ "source": "provider" })),
            vec![FieldChange::new(
                "status",
                json!(store::STATUS_SENT),
                json!(store::STATUS_COMPLETED),
            )],
        )
        .await?;
    }
    tx.commit().await?;
    if let Some(content) = sent.signed_content_base64.as_deref() {
        use base64::Engine;
        let bytes = base64::engine::general_purpose::STANDARD
            .decode(content.trim())
            .map_err(|_| {
                crate::provider::unavailable("o provedor devolveu um PDF assinado inválido")
            })?;
        service::store_signed(ctx, &current, bytes).await?;
    }
    Ok(())
}

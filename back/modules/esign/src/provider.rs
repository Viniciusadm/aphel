use std::sync::Arc;

use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use serde_json::{Value, json};

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::RuntimeContribution;
pub(crate) use aphel_sdk::documents::{EnvelopeSigner, NoticeKind, SentEnvelope, WebhookNotice};

pub(crate) const PROVIDER_POINT: &str = "documents.signature_provider";
pub(crate) const PROVIDER_UNAVAILABLE: &str = "esign_provider_unavailable";
pub(crate) const PROVIDER_UNAUTHORIZED: &str = "esign_provider_unauthorized";
pub(crate) const PROVIDER_REJECTED: &str = "esign_provider_rejected";
pub(crate) const PROVIDER_REQUIRED: &str = "esign_provider_required";
pub(crate) const NOT_CONFIGURED: &str = "esign_not_configured";
const DEFAULT_MAX_FILE_BYTES: u64 = 20 * 1024 * 1024;

pub(crate) fn unavailable(message: impl Into<String>) -> AppError {
    AppError::unavailable_code(PROVIDER_UNAVAILABLE, message)
}

pub(crate) fn unauthorized() -> AppError {
    AppError::unavailable_code(
        PROVIDER_UNAUTHORIZED,
        "o provedor de assinatura recusou as credenciais configuradas",
    )
}

pub(crate) fn rejected(detail: impl Into<String>) -> AppError {
    AppError::validation_code(
        PROVIDER_REJECTED,
        format!(
            "o provedor de assinatura recusou a solicitação: {}",
            detail.into()
        ),
    )
}

pub(crate) struct EnvelopeRequest {
    pub(crate) reference: String,
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) name: String,
    pub(crate) file_name: String,
    pub(crate) content: Vec<u8>,
    pub(crate) signers: Vec<EnvelopeSigner>,
    pub(crate) ordered: bool,
    pub(crate) message: Option<String>,
}

#[derive(Clone)]
pub(crate) struct Provider {
    contribution: Arc<RuntimeContribution>,
    pub(crate) key: String,
    pub(crate) label: String,
    pub(crate) ordered: bool,
    pub(crate) self_signing: bool,
    pub(crate) max_file_bytes: u64,
}

impl Provider {
    fn of(contribution: Arc<RuntimeContribution>) -> Self {
        let data = &contribution.data;
        let label = data
            .get("label")
            .and_then(|label| label.get("pt-BR").or_else(|| label.get("en")))
            .and_then(Value::as_str)
            .map(str::to_owned)
            .or_else(|| contribution.title.clone())
            .unwrap_or_else(|| contribution.name.to_owned());
        Self {
            key: contribution.name.to_owned(),
            label,
            ordered: data
                .get("ordered")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            self_signing: data.get("signers").and_then(Value::as_str) == Some("provider"),
            max_file_bytes: data
                .get("max_file_bytes")
                .and_then(Value::as_u64)
                .filter(|bytes| *bytes > 0)
                .map_or(DEFAULT_MAX_FILE_BYTES, |bytes| {
                    bytes.min(DEFAULT_MAX_FILE_BYTES)
                }),
            contribution,
        }
    }

    pub(crate) fn source(&self) -> Option<&str> {
        self.contribution.source.as_deref()
    }

    async fn call(&self, ctx: &Ctx<'_>, input: Value) -> Result<Value, AppError> {
        let output = self
            .contribution
            .call(ctx, input)
            .await
            .map_err(|error| unavailable(format!("o plugin de assinatura falhou: {error}")))?;
        let Some(error) = output.get("error") else {
            return Ok(output);
        };
        let message: String = error
            .get("message")
            .and_then(Value::as_str)
            .unwrap_or("o provedor de assinatura informou um erro")
            .chars()
            .take(300)
            .collect();
        Err(match error.get("code").and_then(Value::as_str) {
            Some("unauthorized") => unauthorized(),
            Some("not_configured") => AppError::unavailable_code(NOT_CONFIGURED, message),
            Some("rejected") => rejected(message),
            _ => unavailable(message),
        })
    }

    pub(crate) async fn send(
        &self,
        ctx: &Ctx<'_>,
        request: &EnvelopeRequest,
    ) -> Result<SentEnvelope, AppError> {
        let output = self
            .call(
                ctx,
                json!({
                    "op": "send",
                    "reference": request.reference,
                    "record_type": request.record_type,
                    "record_id": request.record_id,
                    "name": request.name,
                    "file_name": request.file_name,
                    "content_base64": STANDARD.encode(&request.content),
                    "signers": request.signers,
                    "ordered": request.ordered,
                    "message": request.message,
                }),
            )
            .await?;
        let sent: SentEnvelope = serde_json::from_value(output)
            .map_err(|_| unavailable("resposta inesperada do plugin de assinatura"))?;
        if sent.envelope_id.is_empty()
            || sent.envelope_id.len() > 128
            || sent.document_id.len() > 128
        {
            return Err(unavailable("resposta inesperada do plugin de assinatura"));
        }
        Ok(sent)
    }

    pub(crate) async fn plan(
        &self,
        ctx: &Ctx<'_>,
        record_type: &str,
        record_id: &str,
    ) -> Result<Vec<EnvelopeSigner>, AppError> {
        let output = self
            .call(
                ctx,
                json!({ "op": "plan", "record_type": record_type, "record_id": record_id }),
            )
            .await?;
        let signers: Vec<EnvelopeSigner> = output
            .get("signers")
            .cloned()
            .and_then(|signers| serde_json::from_value(signers).ok())
            .ok_or_else(|| unavailable("resposta inesperada do plugin de assinatura"))?;
        if signers.is_empty() {
            return Err(rejected("o provedor não encontrou quem assina"));
        }
        Ok(signers)
    }

    pub(crate) async fn cancel(&self, ctx: &Ctx<'_>, envelope_id: &str) -> Result<(), AppError> {
        self.call(ctx, json!({ "op": "cancel", "envelope_id": envelope_id }))
            .await
            .map(drop)
    }

    pub(crate) async fn signed_document(
        &self,
        ctx: &Ctx<'_>,
        envelope_id: &str,
        document_id: &str,
    ) -> Result<Option<Vec<u8>>, AppError> {
        let output = self
            .call(
                ctx,
                json!({ "op": "signed_document", "envelope_id": envelope_id, "document_id": document_id }),
            )
            .await?;
        output
            .get("content_base64")
            .and_then(Value::as_str)
            .map(|text| {
                STANDARD
                    .decode(text)
                    .map_err(|_| unavailable("o plugin de assinatura devolveu um PDF inválido"))
            })
            .transpose()
    }
}

pub(crate) fn providers(ctx: &Ctx<'_>) -> Vec<Provider> {
    let mut providers: Vec<Provider> = ctx
        .app()
        .runtime_contributions(PROVIDER_POINT)
        .into_iter()
        .map(Provider::of)
        .collect();
    providers.sort_by(|left, right| left.label.cmp(&right.label));
    providers
}

pub(crate) fn find(ctx: &Ctx<'_>, key: &str) -> Result<Provider, AppError> {
    providers(ctx)
        .into_iter()
        .find(|provider| provider.key == key)
        .ok_or_else(|| {
            AppError::unavailable_code(
                NOT_CONFIGURED,
                format!("o provedor de assinatura {key} não está instalado ou está desligado"),
            )
        })
}

pub(crate) fn choose(
    ctx: &Ctx<'_>,
    requested: Option<&str>,
    self_signing: bool,
) -> Result<Provider, AppError> {
    if let Some(key) = requested.map(str::trim).filter(|key| !key.is_empty()) {
        return find(ctx, key);
    }
    let mut available = providers(ctx);
    if self_signing {
        available.retain(|provider| provider.self_signing);
        if available.is_empty() {
            return Err(AppError::unavailable_code(
                NOT_CONFIGURED,
                "nenhum provedor que assina com o certificado instalado",
            ));
        }
        return Ok(available.remove(0));
    }
    match available.len() {
        0 => Err(AppError::unavailable_code(
            NOT_CONFIGURED,
            "nenhum provedor de assinatura instalado; instale um plugin de assinatura",
        )),
        1 => Ok(available.remove(0)),
        _ => Err(AppError::validation_code(
            PROVIDER_REQUIRED,
            "escolha o provedor de assinatura",
        )),
    }
}

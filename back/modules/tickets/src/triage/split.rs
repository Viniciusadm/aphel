use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{
    AI_FILE_TYPES, AiCallOptions, AiContent, AiMessage, AiRequest, AiRole, AiTask, AiTier,
};
use aphel_sdk::messaging::conversation_handling;
use aphel_sdk::service_catalog::CatalogService;

use super::mentioned::Company;

const MAX_PARTS: usize = 8;
const TRANSCRIPT_LINES: u32 = 10;
const MAX_BODY_CHARS: usize = 12_000;
pub(crate) const SPLIT_FILES: usize = 5;
pub(crate) const SPLIT_BYTES: u64 = 18 * 1024 * 1024;
pub(crate) const MAX_FILE_BYTES: u64 = 10 * 1024 * 1024;

#[derive(Default)]
pub(crate) struct Attachments {
    pub names: Vec<String>,
    pub contents: Vec<AiContent>,
    pub sizes: Vec<u64>,
}

pub(crate) struct Part {
    pub service_id: Uuid,
    pub company_id: Option<String>,
    pub subject: String,
    pub summary: String,
}

pub(crate) const TASK: &str = "tickets.split_requests";
pub(crate) const AI_TASK: AiTask = AiTask::new(
    TASK,
    AiTier::Fast,
    "Separar os pedidos de uma mensagem",
    "Splitting a message into requests",
);

const SYSTEM: &str = "Você separa um e-mail de cliente em pedidos para a equipe de atendimento de uma empresa. \
Cada pedido é algo que o cliente quer que a empresa faça e que corresponde a um serviço da lista. \
Antes de responder, liste para você cada item que o cliente pediu (cada documento, cada guia, cada providência). \
Todo item precisa entrar em algum pedido: se nenhum serviço for exato, coloque o item no serviço mais próximo. \
Junte no mesmo pedido os itens que vão para o mesmo serviço e a mesma empresa. \
Quando houver empresas na lista, diga em empresa_id de qual delas é cada pedido, e separe em pedidos diferentes o que for de empresas diferentes. \
Use null quando a mensagem não deixar claro de qual empresa é, e nunca escolha uma empresa só porque ela aparece na assinatura. \
Perguntas que acompanham um pedido fazem parte dele. \
Não invente pedidos e use só ids de serviço da lista. \
Para cada pedido, escreva um assunto curto em português (até 80 caracteres) e um resumo que cite um por um os itens dele, \
com as competências, nomes e dados que o cliente deu. \
Os anexos do e-mail (PDFs e imagens) vêm depois da mensagem: leia-os, use o que eles trazem para identificar os pedidos \
e cite no resumo os dados que vierem deles. Anexos que você não recebeu aparecem só pelo nome na lista de anexos.";

pub(crate) async fn full_text(
    ctx: &Ctx<'_>,
    conversation_id: Option<Uuid>,
    fallback: &str,
) -> String {
    let (Some(conversation_id), Some(handling)) =
        (conversation_id, conversation_handling(ctx.services()))
    else {
        return fallback.to_owned();
    };
    match handling
        .transcript(ctx, conversation_id, TRANSCRIPT_LINES)
        .await
    {
        Ok(lines) => lines
            .into_iter()
            .rev()
            .find(|line| line.inbound && !line.body.trim().is_empty())
            .map(|line| line.body)
            .unwrap_or_else(|| fallback.to_owned()),
        Err(_) => fallback.to_owned(),
    }
}

fn readable_type(mime_type: &str, name: &str) -> Option<&'static str> {
    let mime = mime_type
        .split(';')
        .next()
        .unwrap_or_default()
        .trim()
        .to_ascii_lowercase();
    if let Some(known) = AI_FILE_TYPES.iter().find(|known| **known == mime) {
        return Some(known);
    }
    let extension = name.rsplit_once('.')?.1.to_ascii_lowercase();
    match extension.as_str() {
        "pdf" => Some("application/pdf"),
        "png" => Some("image/png"),
        "jpg" | "jpeg" => Some("image/jpeg"),
        "webp" => Some("image/webp"),
        "gif" => Some("image/gif"),
        _ => None,
    }
}

pub(crate) async fn attachments(
    ctx: &Ctx<'_>,
    conversation_id: Option<Uuid>,
    max_files: usize,
    max_bytes: u64,
) -> Attachments {
    read(ctx, conversation_id, max_files, max_bytes, false).await
}

pub(crate) async fn latest_attachments(
    ctx: &Ctx<'_>,
    conversation_id: Uuid,
    max_files: usize,
    max_bytes: u64,
) -> Attachments {
    read(ctx, Some(conversation_id), max_files, max_bytes, true).await
}

async fn read(
    ctx: &Ctx<'_>,
    conversation_id: Option<Uuid>,
    max_files: usize,
    max_bytes: u64,
    latest: bool,
) -> Attachments {
    let (Some(conversation_id), Some(handling)) =
        (conversation_id, conversation_handling(ctx.services()))
    else {
        return Attachments::default();
    };
    let found = if latest {
        handling.latest_files(ctx, conversation_id).await
    } else {
        handling.inbound_files(ctx, conversation_id).await
    };
    let files = match found {
        Ok(files) => files,
        Err(error) => {
            tracing::warn!(%error, "could not list the message attachments");
            return Attachments::default();
        }
    };
    let mut attached = Attachments::default();
    let mut total = 0;
    for file in files {
        let name = if file.name.trim().is_empty() {
            "anexo".to_owned()
        } else {
            file.name.clone()
        };
        attached.names.push(name.clone());
        let Some(media_type) = readable_type(&file.mime_type, &name) else {
            continue;
        };
        let size = file.size.unwrap_or_default();
        if attached.contents.len() == max_files || size > MAX_FILE_BYTES || total + size > max_bytes
        {
            continue;
        }
        match read_file(ctx, file.file_id).await {
            Ok(bytes) if bytes.len() as u64 <= MAX_FILE_BYTES => {
                let size = bytes.len() as u64;
                total += size;
                attached
                    .contents
                    .push(AiContent::file(media_type, Some(name), &bytes));
                attached.sizes.push(size);
            }
            Ok(_) => {}
            Err(error) => {
                tracing::warn!(%error, file_id = %file.file_id, "could not read an attachment")
            }
        }
    }
    attached
}

async fn read_file(ctx: &Ctx<'_>, file_id: Uuid) -> Result<Vec<u8>, AppError> {
    let runtime = aphel_sdk::runtime()?;
    let full = runtime.ctx(ctx.scope).await?;
    let file = aphel_sdk::files::find(ctx.pool(), file_id)
        .await?
        .ok_or_else(|| AppError::Validation("the attached file does not exist".to_owned()))?;
    aphel_sdk::files::read_all(&full.storage()?, &file.storage_key).await
}

pub(crate) async fn requests(
    ctx: &Ctx<'_>,
    inbound: Option<&str>,
    subject: &str,
    body: &str,
    attached: &Attachments,
    companies: &[Company],
) -> Vec<Part> {
    match split(ctx, inbound, subject, body, attached, companies).await {
        Ok(parts) => parts,
        Err(error) => {
            tracing::warn!(%error, "could not split the message into requests");
            Vec::new()
        }
    }
}

async fn split(
    ctx: &Ctx<'_>,
    inbound: Option<&str>,
    subject: &str,
    body: &str,
    attached: &Attachments,
    companies: &[Company],
) -> Result<Vec<Part>, AppError> {
    let Some(catalog) = aphel_sdk::service_catalog::catalog(ctx) else {
        return Ok(Vec::new());
    };
    let services: Vec<CatalogService> = catalog
        .active(ctx.pool())
        .await?
        .into_iter()
        .filter(|service| !service.archived && service.serves(false))
        .collect();
    if services.is_empty() || (services.len() < 2 && companies.len() < 2) {
        return Ok(Vec::new());
    }
    let runtime = aphel_sdk::runtime()?;
    let full = runtime.ctx(ctx.scope).await?;
    let gateway = aphel_sdk::ai::gateway(&full)?;
    if !gateway.is_routed(&full, TASK).await.unwrap_or(false) {
        return Ok(Vec::new());
    }
    let catalog_text: Vec<Value> = services
        .iter()
        .map(|service| {
            json!({
                "id": service.id.to_string(),
                "nome": service.name,
                "descricao": service.description,
                "quando_usar": service.ai_instructions,
            })
        })
        .collect();
    let body: String = body.chars().take(MAX_BODY_CHARS).collect();
    let listed: Vec<Value> = companies
        .iter()
        .map(|company| json!({ "id": company.id, "nome": company.name }))
        .collect();
    let message = json!({
        "servicos": catalog_text,
        "empresas": listed,
        "assunto": subject,
        "mensagem": body,
        "anexos": attached.names,
    });
    let schema = json!({
        "type": "object",
        "properties": {
            "pedidos": {
                "type": "array",
                "items": {
                    "type": "object",
                    "properties": {
                        "service_id": { "type": "string" },
                        "empresa_id": { "type": ["string", "null"] },
                        "assunto": { "type": "string" },
                        "resumo": { "type": "string" }
                    },
                    "required": ["service_id", "empresa_id", "assunto", "resumo"],
                    "additionalProperties": false
                }
            }
        },
        "required": ["pedidos"],
        "additionalProperties": false
    });
    let options = || match inbound {
        Some(id) => AiCallOptions::task(TASK).about(super::INBOUND, id),
        None => AiCallOptions::task(TASK),
    };
    let request = |files: &[AiContent]| {
        let mut content = vec![AiContent::Text {
            text: message.to_string(),
        }];
        content.extend(files.iter().cloned());
        AiRequest::new(
            SYSTEM,
            vec![AiMessage {
                role: AiRole::User,
                content,
            }],
            1200,
        )
        .temperature(0.0)
        .structured("pedidos", schema.clone())
    };
    let outcome = match gateway
        .complete(&full, options(), request(&attached.contents))
        .await
    {
        Err(error) if !attached.contents.is_empty() => {
            tracing::warn!(%error, "could not read the attachments; splitting the text only");
            gateway.complete(&full, options(), request(&[])).await?
        }
        result => result?,
    };
    let output = outcome
        .response
        .output
        .or_else(|| parse_json(&outcome.response.text))
        .unwrap_or(Value::Null);
    let known: Vec<Uuid> = services.iter().map(|service| service.id).collect();
    let mut parts: Vec<Part> = Vec::new();
    for item in output
        .get("pedidos")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let Some(service_id) = item
            .get("service_id")
            .and_then(Value::as_str)
            .and_then(|id| Uuid::parse_str(id).ok())
            .filter(|id| known.contains(id))
        else {
            continue;
        };
        let text = |key: &str| {
            item.get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or_default()
                .to_owned()
        };
        let subject: String = text("assunto").chars().take(200).collect();
        if subject.is_empty() {
            continue;
        }
        parts.push(Part {
            service_id,
            company_id: item
                .get("empresa_id")
                .and_then(Value::as_str)
                .filter(|id| companies.iter().any(|company| company.id == *id))
                .map(str::to_owned),
            subject,
            summary: text("resumo"),
        });
        if parts.len() == MAX_PARTS {
            break;
        }
    }
    Ok(parts)
}

fn parse_json(text: &str) -> Option<Value> {
    let start = text.find('{')?;
    let end = text.rfind('}')?;
    serde_json::from_str(text.get(start..=end)?).ok()
}

use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiCallOptions, AiMessage, AiRequest};
use aphel_sdk::ai_fields::FILL_TASK;
use aphel_sdk::messaging::conversation_handling;
use aphel_sdk::service_catalog::CatalogService;

const MAX_PARTS: usize = 5;
const TRANSCRIPT_LINES: u32 = 10;
const MAX_BODY_CHARS: usize = 12_000;

pub(crate) struct Part {
    pub service_id: Uuid,
    pub subject: String,
    pub summary: String,
}

const SYSTEM: &str = "Você separa um e-mail de cliente em pedidos para a central de atendimento de um escritório. \
Cada pedido é algo que o cliente quer que o escritório faça e que corresponde a um serviço da lista. \
Antes de responder, liste para você cada item que o cliente pediu (cada documento, cada guia, cada providência). \
Todo item precisa entrar em algum pedido: se nenhum serviço for exato, coloque o item no serviço mais próximo, \
por exemplo documentos que o escritório já tem (folha, contracheques, guias, relatórios) junto do serviço de segunda via de documentos. \
Junte no mesmo pedido os itens que vão para o mesmo serviço. \
Perguntas que acompanham um pedido fazem parte dele. \
Não invente pedidos e use só ids de serviço da lista. \
Para cada pedido, escreva um assunto curto em português (até 80 caracteres) e um resumo que cite um por um os itens dele, \
com as competências, nomes e dados que o cliente deu.";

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

pub(crate) async fn requests(ctx: &Ctx<'_>, subject: &str, body: &str) -> Vec<Part> {
    match split(ctx, subject, body).await {
        Ok(parts) => parts,
        Err(error) => {
            tracing::warn!(%error, "could not split the message into requests");
            Vec::new()
        }
    }
}

async fn split(ctx: &Ctx<'_>, subject: &str, body: &str) -> Result<Vec<Part>, AppError> {
    let Some(catalog) = aphel_sdk::service_catalog::catalog(ctx) else {
        return Ok(Vec::new());
    };
    let services: Vec<CatalogService> = catalog
        .active(ctx.pool())
        .await?
        .into_iter()
        .filter(|service| !service.archived)
        .collect();
    if services.len() < 2 {
        return Ok(Vec::new());
    }
    let runtime = aphel_sdk::runtime()?;
    let full = runtime.ctx(ctx.scope).await?;
    let gateway = aphel_sdk::ai::gateway(&full)?;
    if !gateway.is_routed(&full, FILL_TASK).await.unwrap_or(false) {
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
    let message = json!({
        "servicos": catalog_text,
        "assunto": subject,
        "mensagem": body,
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
                        "assunto": { "type": "string" },
                        "resumo": { "type": "string" }
                    },
                    "required": ["service_id", "assunto", "resumo"],
                    "additionalProperties": false
                }
            }
        },
        "required": ["pedidos"],
        "additionalProperties": false
    });
    let outcome = gateway
        .complete(
            &full,
            AiCallOptions::task(FILL_TASK),
            AiRequest::new(SYSTEM, vec![AiMessage::user(message.to_string())], 1200)
                .temperature(0.0)
                .structured("pedidos", schema),
        )
        .await?;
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

use std::sync::Arc;

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{
    AiCallOptions, AiContent, AiMessage, AiRequest, AiResponse, AiRole, AiStop, AiTask, AiTier,
};
use aphel_sdk::platform::application::custom_objects::RecordTypeCatalog;
use aphel_sdk::platform::application::shared::{Job, JobContext, JobHandler};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::tickets::TICKET;
use aphel_sdk::{OperationKey, operation};

use super::{split, system_ctx};

pub(crate) const JOB: &str = "tickets.attachments_digest";
pub(crate) const TASK: &str = "tickets.attachments_digest";
pub(crate) const AI_TASK: AiTask = AiTask::new(
    TASK,
    AiTier::Strong,
    "Leitura dos anexos dos chamados",
    "Reading the attachments of tickets",
);
const KNOWLEDGE_SEARCH: OperationKey<Value, Value> = operation!("knowledge.search");
const ATTEMPTS: u32 = 3;
const MAX_FILES: usize = 60;
const MAX_BYTES: u64 = 200 * 1024 * 1024;
const BATCH_FILES: usize = 10;
const BATCH_BYTES: u64 = 15 * 1024 * 1024;
const BATCH_TOKENS: u32 = 16_000;
const MERGE_TOKENS: u32 = 16_000;
const MAX_MESSAGE_CHARS: usize = 12_000;
const MAX_QUERY_CHARS: usize = 300;
const KNOWLEDGE_ITEMS: u32 = 5;
const MAX_NOTE_CHARS: usize = 48_000;
const CUT: &str =
    "_(A leitura ficou grande demais e foi cortada aqui: confira os últimos anexos.)_";
const NOTE_TITLE: &str = "**Leitura dos anexos (IA)**";

const SYSTEM: &str = "Você prepara um chamado para a pessoa da equipe que vai executá-lo. \
Você recebe o e-mail do cliente, os anexos dele (PDFs e imagens), o serviço em que o chamado foi classificado \
e trechos da base de conhecimento da empresa. \
Escreva em português uma nota objetiva que poupe essa pessoa de abrir anexo por anexo: \
1) em uma ou duas frases, o que o cliente pede; \
2) os dados de cada anexo que importam para executar o serviço, um item de lista por documento; \
quando o serviço ou a base de conhecimento disserem quais dados levantar, siga o que eles dizem; \
senão, traga o que identifica cada documento (tipo, número, datas, quem emitiu, para quem, valores, períodos ou competências); \
3) divergências e pendências: dados que não batem entre o e-mail e os anexos ou entre os anexos, \
anexos ilegíveis, duplicados ou fora do esperado, e informações que o serviço exige e não vieram; \
4) totais ou contagens, quando ajudarem a conferir o trabalho. \
Não invente dados: o que não estiver legível, diga que não está. \
Use Markdown simples (títulos, negrito e listas), sem tabelas.";

const SYSTEM_MERGE: &str = "Você recebe a leitura dos anexos de um mesmo e-mail feita em partes. \
Junte as partes em uma única nota, na mesma estrutura, sem repetir documentos, \
somando totais e contagens e mantendo todas as divergências apontadas. \
Use Markdown simples (títulos, negrito e listas), sem tabelas.";

pub(crate) async fn enqueue(
    ctx: &Ctx<'_>,
    conversation_id: Uuid,
    subject: &str,
    tickets: &[Uuid],
) -> Result<(), AppError> {
    let mut tx = ctx.begin().await?;
    ctx.jobs()
        .enqueue(
            &mut tx,
            Job::new(
                JOB,
                json!({
                    "conversation_id": conversation_id,
                    "subject": subject,
                    "tickets": tickets,
                }),
            )
            .with_max_attempts(ATTEMPTS),
        )
        .await?;
    tx.commit().await?;
    Ok(())
}

fn uuid(value: &Value) -> Option<Uuid> {
    value.as_str().and_then(|id| Uuid::parse_str(id).ok())
}

async fn services(ctx: &Ctx<'_>, tickets: &[Uuid]) -> Result<Vec<Value>, AppError> {
    let Some(catalog) = aphel_sdk::service_catalog::catalog(ctx) else {
        return Ok(Vec::new());
    };
    let mut seen = Vec::new();
    let mut out = Vec::new();
    for ticket in tickets {
        let Some(record) = ctx.load_record(TICKET, *ticket).await? else {
            continue;
        };
        let Some(id) = record.get("service_id").and_then(uuid) else {
            continue;
        };
        if seen.contains(&id) {
            continue;
        }
        seen.push(id);
        if let Some(service) = catalog.find(ctx.pool(), id).await? {
            out.push(json!({
                "nome": service.name,
                "descricao": service.description,
                "informacoes_necessarias": service.required_info,
                "instrucoes": service.ai_instructions,
            }));
        }
    }
    Ok(out)
}

async fn knowledge(ctx: &Ctx<'_>, query: &str) -> Vec<Value> {
    let query: String = query.chars().take(MAX_QUERY_CHARS).collect();
    if query.trim().chars().count() < 2 {
        return Vec::new();
    }
    match ctx
        .call(
            KNOWLEDGE_SEARCH,
            json!({ "query": query.trim(), "limit": KNOWLEDGE_ITEMS }),
        )
        .await
    {
        Ok(output) => output
            .get("items")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .map(|item| {
                json!({
                    "titulo": item.get("title"),
                    "trecho": item.get("excerpt"),
                })
            })
            .collect(),
        Err(error) => {
            tracing::debug!(%error, "no knowledge base for the attachment reading");
            Vec::new()
        }
    }
}

fn batches(attached: &split::Attachments) -> Vec<Vec<AiContent>> {
    let mut batches: Vec<Vec<AiContent>> = Vec::new();
    let mut current = Vec::new();
    let mut bytes = 0;
    for (content, size) in attached.contents.iter().zip(&attached.sizes) {
        if !current.is_empty() && (current.len() == BATCH_FILES || bytes + size > BATCH_BYTES) {
            batches.push(std::mem::take(&mut current));
            bytes = 0;
        }
        bytes += size;
        current.push(content.clone());
    }
    if !current.is_empty() {
        batches.push(current);
    }
    batches
}

fn text_of(response: &AiResponse) -> String {
    let text = response.text.trim();
    if response.stop == AiStop::MaxTokens && !text.is_empty() {
        format!("{text}\n\n{CUT}")
    } else {
        text.to_owned()
    }
}

fn request(system: &str, text: String, files: Vec<AiContent>, max_tokens: u32) -> AiRequest {
    let mut content = vec![AiContent::Text { text }];
    content.extend(files);
    AiRequest::new(
        system,
        vec![AiMessage {
            role: AiRole::User,
            content,
        }],
        max_tokens,
    )
    .temperature(0.0)
}

async fn digest(ctx: &Ctx<'_>, payload: &Value) -> Result<(), AppError> {
    let Some(conversation_id) = payload.get("conversation_id").and_then(uuid) else {
        return Ok(());
    };
    let tickets: Vec<Uuid> = payload
        .get("tickets")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(uuid)
        .collect();
    if tickets.is_empty() {
        return Ok(());
    }
    let subject = payload
        .get("subject")
        .and_then(Value::as_str)
        .unwrap_or_default();
    let runtime = aphel_sdk::runtime()?;
    let full = runtime.ctx(ctx.scope).await?;
    let Ok(gateway) = aphel_sdk::ai::gateway(&full) else {
        return Ok(());
    };
    if !gateway.is_routed(&full, TASK).await.unwrap_or(false) {
        return Ok(());
    }
    let attached = split::latest_attachments(ctx, conversation_id, MAX_FILES, MAX_BYTES).await;
    if attached.contents.is_empty() {
        return Ok(());
    }
    let message: String = split::full_text(ctx, Some(conversation_id), "")
        .await
        .chars()
        .take(MAX_MESSAGE_CHARS)
        .collect();
    let services = services(ctx, &tickets).await?;
    let query = std::iter::once(subject.to_owned())
        .chain(
            services
                .iter()
                .filter_map(|service| service.get("nome").and_then(Value::as_str))
                .map(str::to_owned),
        )
        .collect::<Vec<_>>()
        .join(" ");
    let knowledge = aphel_sdk::ai_agents::working_on(
        RecordRef::new(RecordType::from_static(TICKET), tickets[0]),
        knowledge(ctx, &query),
    )
    .await;
    let unread: Vec<&String> = attached
        .names
        .iter()
        .filter(|name| {
            !attached.contents.iter().any(|content| {
                matches!(content, AiContent::File { name: Some(read), .. } if read == *name)
            })
        })
        .collect();
    let batches = batches(&attached);
    let total = batches.len();
    let mut readings = Vec::with_capacity(total);
    for (index, files) in batches.into_iter().enumerate() {
        let context = json!({
            "assunto": subject,
            "mensagem": message,
            "servicos": services,
            "base_de_conhecimento": knowledge,
            "anexos_do_email": attached.names,
            "anexos_nao_lidos": unread,
            "parte": if total > 1 { json!(format!("{} de {}", index + 1, total)) } else { Value::Null },
        });
        let outcome = gateway
            .complete(
                &full,
                AiCallOptions::task(TASK).about(TICKET, tickets[0].to_string()),
                request(SYSTEM, context.to_string(), files, BATCH_TOKENS),
            )
            .await?;
        readings.push(text_of(&outcome.response));
    }
    let reading = if readings.len() > 1 {
        let parts = readings
            .iter()
            .enumerate()
            .map(|(index, text)| format!("### Parte {}\n\n{text}", index + 1))
            .collect::<Vec<_>>()
            .join("\n\n");
        let outcome = gateway
            .complete(
                &full,
                AiCallOptions::task(TASK).about(TICKET, tickets[0].to_string()),
                request(SYSTEM_MERGE, parts, Vec::new(), MERGE_TOKENS),
            )
            .await?;
        text_of(&outcome.response)
    } else {
        readings.pop().unwrap_or_default()
    };
    if reading.is_empty() {
        return Ok(());
    }
    let body: String = format!("{NOTE_TITLE}\n\n{reading}")
        .chars()
        .take(MAX_NOTE_CHARS)
        .collect();
    let writer = match aphel_sdk::notes::writer() {
        Ok(writer) => writer,
        Err(error) => {
            tracing::debug!(%error, "notes are not enabled; the attachment reading is dropped");
            return Ok(());
        }
    };
    for ticket in tickets {
        writer
            .create(
                ctx,
                aphel_sdk::notes::CreateNoteCommand {
                    record_type: TICKET.to_owned(),
                    record_id: ticket.to_string(),
                    body: body.clone(),
                    visibility: None,
                    pinned: Some(true),
                    parent_id: None,
                    ip: None,
                },
            )
            .await?;
    }
    Ok(())
}

pub(crate) struct Digest {
    pool: Db,
    catalog: Arc<RecordTypeCatalog>,
}

impl Digest {
    pub(crate) fn shared(pool: Db, catalog: Arc<RecordTypeCatalog>) -> Arc<dyn JobHandler> {
        Arc::new(Self { pool, catalog })
    }
}

#[async_trait]
impl JobHandler for Digest {
    fn kind(&self) -> &str {
        JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let scope = AccessScope::system();
        let ctx = system_ctx(&scope, &self.pool, self.catalog.registry().await?);
        digest(&ctx, &payload).await
    }
}

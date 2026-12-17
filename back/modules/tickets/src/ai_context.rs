use serde_json::{Map, Value, json};
use uuid::Uuid;

use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AiContextRequest, AiContextSection, AiContextSource, AiSourceRef, source_of};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    Filter, FilterOperator, RecordQuery, RecordQueryEngine,
};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::tickets::TICKET;
use aphel_sdk::workflow::WorkflowReader;

const SUBTICKET_LIMIT: u64 = 20;

pub(crate) struct AiTicket;

fn uuid_of(values: &Value, key: &str) -> Option<Uuid> {
    values
        .get(key)
        .and_then(Value::as_str)
        .and_then(|text| Uuid::parse_str(text).ok())
}

fn project(item: &Value, keys: &[&str]) -> Value {
    Value::Object(
        keys.iter()
            .filter_map(|key| {
                item.get(*key)
                    .map(|value| ((*key).to_owned(), value.clone()))
            })
            .collect::<Map<String, Value>>(),
    )
}

async fn related(
    ctx: &Ctx<'_>,
    request: &AiContextRequest<'_>,
    record_type: &str,
    id: Option<Uuid>,
    keys: &[&str],
    sources: &mut Vec<AiSourceRef>,
) -> Value {
    let Some(id) = id else {
        return Value::Null;
    };
    let Ok(Some(item)) = ctx.load_record(record_type, id).await else {
        return Value::Null;
    };
    let mut cleaned = request
        .policy
        .clean(ctx, record_type, &project(&item, keys))
        .await;
    if let Some(fields) = cleaned.as_object_mut().filter(|fields| !fields.is_empty()) {
        fields.insert("id".to_owned(), Value::String(id.to_string()));
        sources.extend(source_of(record_type, &item));
    }
    cleaned
}

async fn service(
    ctx: &Ctx<'_>,
    id: Option<Uuid>,
    sources: &mut Vec<AiSourceRef>,
) -> Result<Value, AppError> {
    let (Some(id), Some(catalog)) = (id, aphel_sdk::service_catalog::catalog(ctx)) else {
        return Ok(Value::Null);
    };
    let Some(service) = catalog.find(ctx.pool(), id).await? else {
        return Ok(Value::Null);
    };
    sources.push(AiSourceRef {
        record_type: aphel_sdk::service_catalog::SERVICE.to_owned(),
        record_id: id.to_string(),
        label: Some(service.name.clone()),
    });
    Ok(json!({
        "name": service.name,
        "description": service.description,
        "required_information": service.required_info,
        "instructions": service.ai_instructions,
        "execution_mode": service.execution_mode,
    }))
}

async fn subtickets(
    ctx: &Ctx<'_>,
    request: &AiContextRequest<'_>,
    sources: &mut Vec<AiSourceRef>,
) -> Result<Value, AppError> {
    let listing = RecordQueryEngine::new(&ctx.query())
        .query(
            ctx.scope,
            TICKET,
            RecordQuery {
                filter: Some(Filter::condition(
                    "parent_id",
                    FilterOperator::Eq,
                    json!(request.record_id.to_string()),
                )),
                window: ListWindow {
                    offset: 0,
                    limit: SUBTICKET_LIMIT,
                },
                ..RecordQuery::default()
            },
        )
        .await?;
    let workflow = WorkflowReader::of(ctx)?;
    let mut items = Vec::new();
    for id in listing.items {
        let Some(item) = ctx.load_record(TICKET, id).await? else {
            continue;
        };
        let stage = match uuid_of(&item, "stage_id") {
            Some(id) => workflow.find_stage(id).await?.map(|stage| stage.name),
            None => None,
        };
        sources.extend(source_of(TICKET, &item));
        let mut entry = request
            .policy
            .clean(
                ctx,
                TICKET,
                &project(&item, &["number", "subject", "priority"]),
            )
            .await;
        if let Some(object) = entry.as_object_mut() {
            object.insert("stage".to_owned(), json!(stage));
        }
        items.push(entry);
    }
    Ok(Value::Array(items))
}

#[async_trait::async_trait]
impl AiContextSource for AiTicket {
    fn key(&self) -> &'static str {
        "tickets.ticket"
    }

    fn applies_to(&self, record_type: &str) -> bool {
        record_type == TICKET
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &AiContextRequest<'_>,
    ) -> Result<Vec<AiContextSection>, AppError> {
        let values = request.values;
        let mut sources = Vec::new();
        let service = service(ctx, uuid_of(values, "service_id"), &mut sources).await?;
        let requester = related(
            ctx,
            request,
            RecordType::CONTACT.as_str(),
            uuid_of(values, "requester_id"),
            &["name", "job_title"],
            &mut sources,
        )
        .await;
        let organization = related(
            ctx,
            request,
            RecordType::COMPANY.as_str(),
            uuid_of(values, "organization_id"),
            &["name"],
            &mut sources,
        )
        .await;
        let parent = related(
            ctx,
            request,
            TICKET,
            uuid_of(values, "parent_id"),
            &["number", "subject"],
            &mut sources,
        )
        .await;
        let subtickets = subtickets(ctx, request, &mut sources).await?;
        Ok(vec![
            AiContextSection::new("service", service),
            AiContextSection::new("requester", requester),
            AiContextSection::new("requester_organization", organization),
            AiContextSection::new("parent_ticket", parent),
            AiContextSection::new("subtickets", subtickets).with_sources(sources),
        ])
    }
}

pub(crate) fn triage() -> [aphel_sdk::ai_fields::AiFieldDefault; 5] {
    use aphel_sdk::ai_fields::{AiFieldDefault, AiFieldKind};
    [
        AiFieldDefault::new(
            TICKET,
            "service_id",
            AiFieldKind::Classify,
            75,
            "The service the request is about. Use each service's description and instructions; when the request mixes several, pick the main one.",
        ),
        AiFieldDefault::new(
            TICKET,
            "priority",
            AiFieldKind::Classify,
            70,
            "How urgent the request is from what was written: urgent only when work is stopped or there is a deadline today; low when the requester says there is no hurry.",
        ),
        AiFieldDefault::new(
            TICKET,
            "team_id",
            AiFieldKind::Classify,
            75,
            "The team that should handle the request: the team responsible for the chosen service, or the team whose name best fits when no service fits.",
        ),
        AiFieldDefault::new(
            TICKET,
            "requester_id",
            AiFieldKind::Identify,
            90,
            "The person who wrote the request, found by a personal document number, email or phone written in the text.",
        ),
        AiFieldDefault::new(
            TICKET,
            "organization_id",
            AiFieldKind::Identify,
            90,
            "The company the request is for, found by its company document number written in the text.",
        ),
    ]
}

pub(crate) struct ServiceMode;

#[async_trait::async_trait]
impl aphel_sdk::ai_agents::AgentModeSource for ServiceMode {
    fn applies_to(&self, record_type: &str) -> bool {
        record_type == TICKET
    }

    async fn mode(
        &self,
        ctx: &Ctx<'_>,
        _record_type: &str,
        record: &Value,
    ) -> Result<Option<aphel_sdk::ai_agents::AgentMode>, AppError> {
        use aphel_sdk::ai_agents::AgentMode;
        let (Some(id), Some(catalog)) = (
            uuid_of(record, "service_id"),
            aphel_sdk::service_catalog::catalog(ctx),
        ) else {
            return Ok(None);
        };
        let mode = catalog
            .find(ctx.pool(), id)
            .await?
            .and_then(|service| AgentMode::parse(&service.execution_mode));
        if mode == Some(AgentMode::Autonomous)
            && (crate::triage::expects_no_reply(record)
                || !crate::companies::requester_belongs(ctx, record).await?)
        {
            return Ok(Some(AgentMode::Assisted));
        }
        Ok(mode)
    }

    async fn origin(
        &self,
        ctx: &Ctx<'_>,
        _record_type: &str,
        record: &Value,
    ) -> Result<Option<String>, AppError> {
        let (Some(id), Some(catalog)) = (
            uuid_of(record, "service_id"),
            aphel_sdk::service_catalog::catalog(ctx),
        ) else {
            return Ok(None);
        };
        Ok(catalog
            .find(ctx.pool(), id)
            .await?
            .map(|service| service.name))
    }
}

pub(crate) struct TicketFields;

#[async_trait::async_trait]
impl aphel_sdk::ai_fields::AiFieldScope for TicketFields {
    fn applies_to(&self, record_type: &str) -> bool {
        record_type == TICKET
    }

    async fn scope(
        &self,
        ctx: &Ctx<'_>,
        record: &Value,
        field: &str,
    ) -> Result<aphel_sdk::ai_fields::FieldScope, AppError> {
        use aphel_sdk::ai_fields::FieldScope;
        let internal = is_internal(record);
        Ok(match field {
            "organization_id" | "requester_id" if internal => FieldScope::Skip,
            "requester_id"
                if record
                    .get("sender")
                    .and_then(Value::as_str)
                    .is_some_and(|sender| !sender.is_empty()) =>
            {
                FieldScope::Skip
            }
            "organization_id" => match record
                .get("requester_id")
                .and_then(Value::as_str)
                .and_then(|id| uuid::Uuid::parse_str(id).ok())
            {
                Some(person)
                    if !aphel_sdk::party::companies_of(ctx, person)
                        .await?
                        .is_empty() =>
                {
                    FieldScope::Skip
                }
                _ => FieldScope::Open,
            },
            "service_id" => match aphel_sdk::service_catalog::catalog(ctx) {
                Some(catalog) => FieldScope::Only(
                    catalog
                        .active(ctx.pool())
                        .await?
                        .into_iter()
                        .filter(|service| service.serves(internal))
                        .map(|service| service.id.to_string())
                        .collect(),
                ),
                None => FieldScope::Open,
            },
            _ => FieldScope::Open,
        })
    }
}

pub(crate) fn is_internal(ticket: &Value) -> bool {
    ticket.get("kind").and_then(Value::as_str) == Some(aphel_sdk::tickets::KIND_INTERNAL)
}

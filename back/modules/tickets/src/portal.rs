use std::collections::BTreeMap;

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::customer_portal::{PortalCall, PortalReply, PortalSection, PortalSectionInfo};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    Filter, FilterOperator, RecordQuery, RecordQueryEngine, SortSpec,
};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::tickets::TICKET;
use aphel_sdk::workflow::WorkflowReader;

const LIST_LIMIT: u64 = 50;
const MAX_SUBJECT_CHARS: usize = 200;
const MAX_DESCRIPTION_CHARS: usize = 4_000;
const INVALID_REQUEST: &str = "ticket_portal_invalid_request";

pub(crate) const SECTION_KEY: &str = "requests";
pub(crate) const ISLANDS: &[&str] = &["requests"];

pub(crate) struct RequestsSection;

#[derive(Deserialize)]
struct OpenRequest {
    subject: String,
    #[serde(default)]
    description: Option<String>,
    #[serde(default)]
    service_id: Option<String>,
}

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID_REQUEST,
        "invalid request",
        vec![FieldViolation::new(field, message)],
    )
}

async fn services(ctx: &Ctx<'_>) -> Result<Vec<Value>, AppError> {
    let Some(catalog) = aphel_sdk::service_catalog::catalog(ctx) else {
        return Ok(Vec::new());
    };
    Ok(catalog
        .active(ctx.pool())
        .await?
        .into_iter()
        .filter(|service| {
            service.customer_requestable && service.serves(false) && !service.archived
        })
        .map(|service| {
            json!({
                "id": service.id,
                "name": service.name,
                "description": service.description,
                "required_info": service.required_info,
            })
        })
        .collect())
}

async fn replies(ctx: &Ctx<'_>, ticket: &Value) -> Result<Vec<Value>, AppError> {
    let uuid = |key: &str| {
        ticket
            .get(key)
            .and_then(Value::as_str)
            .and_then(|id| Uuid::parse_str(id).ok())
    };
    let since = ticket
        .get("created_at")
        .and_then(Value::as_str)
        .and_then(|at| DateTime::parse_from_rfc3339(at).ok())
        .map(|at| at.with_timezone(&Utc));
    let (Some(service), Some(id), Some(requester), Some(since)) = (
        aphel_sdk::messaging::record_replies(ctx.services()),
        uuid("id"),
        uuid("requester_id"),
        since,
    ) else {
        return Ok(Vec::new());
    };
    let record = RecordRef::new(RecordType::from_static(TICKET), id);
    Ok(service
        .delivered_to(ctx, &record, requester, since)
        .await?
        .into_iter()
        .map(|reply| json!({ "body": reply.body, "at": reply.at.to_rfc3339() }))
        .collect())
}

async fn list(ctx: &Ctx<'_>, company: Uuid) -> Result<Value, AppError> {
    let query = ctx.query();
    let listing = RecordQueryEngine::new(&query)
        .query(
            ctx.scope,
            TICKET,
            RecordQuery {
                filter: Some(Filter::condition(
                    "organization_id",
                    FilterOperator::Eq,
                    json!(company.to_string()),
                )),
                sort: vec![SortSpec::desc("created_at")],
                window: ListWindow {
                    offset: 0,
                    limit: LIST_LIMIT,
                },
                ..RecordQuery::default()
            },
        )
        .await?;
    let workflow = WorkflowReader::of(ctx)?;
    let mut items = Vec::new();
    for id in listing.items {
        if let Some(ticket) = ctx.load_record(TICKET, id).await? {
            let mut item = crate::party_tools::describe(ctx, &workflow, &ticket).await?;
            item["replies"] = json!(replies(ctx, &ticket).await?);
            items.push(item);
        }
    }
    Ok(json!({ "tickets": items, "services": services(ctx).await? }))
}

async fn open(ctx: &Ctx<'_>, call: &PortalCall) -> Result<Value, AppError> {
    let request: OpenRequest = serde_json::from_value(call.body.clone())
        .map_err(|_| invalid("subject", "write a short subject"))?;
    let subject = request.subject.trim();
    if subject.is_empty() || subject.chars().count() > MAX_SUBJECT_CHARS {
        return Err(invalid("subject", "write a short subject"));
    }
    let description: Option<String> = request
        .description
        .map(|text| {
            text.trim()
                .chars()
                .take(MAX_DESCRIPTION_CHARS)
                .collect::<String>()
        })
        .filter(|text| !text.is_empty());
    let service = match request
        .service_id
        .as_deref()
        .map(str::trim)
        .filter(|id| !id.is_empty())
    {
        Some(raw) => {
            let id = Uuid::parse_str(raw)
                .map_err(|_| invalid("service_id", "choose one of the services"))?;
            let allowed = services(ctx)
                .await?
                .iter()
                .any(|service| service["id"] == json!(id));
            if !allowed {
                return Err(invalid("service_id", "choose one of the services"));
            }
            Some(id)
        }
        None => None,
    };
    let mut values = json!({
        "subject": subject,
        "description": description,
        "channel": "web",
        "organization_id": call.company_id.to_string(),
        "requester_id": call.person_id.to_string(),
    });
    if let Some(service) = service {
        values["service_id"] = json!(service.to_string());
    }
    let created = ctx.create_record(TICKET, values).await?;
    Ok(json!({ "number": created.get("number"), "subject": subject }))
}

#[async_trait]
impl PortalSection for RequestsSection {
    fn info(&self) -> PortalSectionInfo {
        PortalSectionInfo {
            key: SECTION_KEY.to_owned(),
            label: BTreeMap::from([
                ("pt-BR".to_owned(), "Pedidos".to_owned()),
                ("en".to_owned(), "Requests".to_owned()),
            ]),
            roles: Vec::new(),
            island: format!("{}:requests", aphel_sdk::tickets::KEY),
            order: 20,
            icon: Some("message".to_owned()),
        }
    }

    async fn handle(&self, ctx: &Ctx<'_>, call: PortalCall) -> Result<PortalReply, AppError> {
        match (call.method.as_str(), call.path.as_str()) {
            ("GET", "") => list(ctx, call.company_id).await.map(PortalReply::Json),
            ("POST", "") => open(ctx, &call).await.map(PortalReply::Json),
            _ => Err(AppError::not_found_code(
                "customer_portal_section_not_found",
                "route not found",
            )),
        }
    }
}

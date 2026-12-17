use axum::Json;
use axum::extract::{Path, State};
use serde::Serialize;
use serde_json::Value;
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::AuthContext;
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::shared::{Actor, DomainEvent, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::{AccessScope, Permission};
use aphel_sdk::records::{RecordAccess, accessible_record};
use aphel_sdk::tickets::{READ, TICKET, UPDATE};

use crate::triage::mentioned;

const TAG: &str = "tickets";
const NOT_FOUND: &str = "ticket_not_found";
const NOTHING_TO_LINK: &str = "ticket_nothing_to_link";
const ACTOR: &str = "tickets_companies";
const REMOTE_CHANNELS: [&str; 3] = ["email", "whatsapp", "telegram"];

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct CompanyOption {
    #[schema(example = "01a2660c-801a-7259-92e3-69abd1aed0fc")]
    id: String,
    name: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct TicketCompanies {
    options: Vec<CompanyOption>,
    requester_belongs: bool,
}

fn id_in(record: &Value, key: &str) -> Option<Uuid> {
    record
        .get(key)
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok())
}

pub(crate) async fn requester_belongs(ctx: &Ctx<'_>, ticket: &Value) -> Result<bool, AppError> {
    let Some(company) = id_in(ticket, "organization_id") else {
        return Ok(match id_in(ticket, "requester_id") {
            Some(person) => aphel_sdk::party::companies_of(ctx, person).await?.len() < 2,
            None => true,
        });
    };
    match id_in(ticket, "requester_id") {
        Some(person) => Ok(aphel_sdk::party::companies_of(ctx, person)
            .await?
            .contains(&company)),
        None => Ok(ticket
            .get("channel")
            .and_then(Value::as_str)
            .is_none_or(|channel| !REMOTE_CHANNELS.contains(&channel))),
    }
}

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(companies))
        .routes(routes!(link_requester))
}

async fn load(ctx: &Ctx<'_>, id: &str, access: RecordAccess) -> Result<(Uuid, Value), AppError> {
    let missing = || AppError::not_found_code(NOT_FOUND, "ticket not found");
    let id = accessible_record(ctx, TICKET, id, access).await?.record_id;
    Ok((id, ctx.load_record(TICKET, id).await?.ok_or_else(missing)?))
}

#[utoipa::path(get, path = "/tickets/{id}/companies", tag = TAG, operation_id = "tickets_companies",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Ticket id")),
    description = "The companies a ticket may be about, to choose one (those named in its text while it has no company, then those of the requester), and whether the requester is linked to the ticket's company (permission `tickets.read`). While they are not linked, no AI agent handles the ticket alone.",
    responses(
        (status = 200, description = "Companies to choose from", body = Data<TicketCompanies>),
        (status = 403, description = "Missing `tickets.read` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown ticket (`record_not_found`)", body = ErrorEnvelope),
    ))]
async fn companies(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<TicketCompanies>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(READ))?;
    let (_, ticket) = load(&ctx, &id, RecordAccess::Read).await?;
    let requester = ticket.get("requester_id").and_then(Value::as_str);
    let mut options = Vec::new();
    if id_in(&ticket, "organization_id").is_none() {
        let written = ["subject", "description"]
            .iter()
            .filter_map(|key| ticket.get(*key).and_then(Value::as_str))
            .collect::<Vec<_>>()
            .join("\n");
        options.extend(mentioned::companies(&ctx, &written).await?);
    }
    for company in mentioned::own_companies(&ctx, requester).await? {
        if !options.contains(&company) {
            options.push(company);
        }
    }
    let options = options
        .into_iter()
        .map(|company| CompanyOption {
            id: company.id,
            name: company.name,
        })
        .collect();
    Ok(Json(Data::new(TicketCompanies {
        options,
        requester_belongs: requester_belongs(&ctx, &ticket).await?,
    })))
}

#[utoipa::path(post, path = "/tickets/{id}/link-requester", tag = TAG, operation_id = "tickets_link_requester",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Ticket id")),
    description = "Links the ticket's requester to the ticket's company, besides the companies they already have (permission `tickets.update`), and lets the AI agent of the service start. It is done on behalf of the person even without permission to change contacts.",
    responses(
        (status = 200, description = "Companies of the requester after the link", body = Data<TicketCompanies>),
        (status = 403, description = "Missing `tickets.update` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown ticket (`record_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The ticket has no requester or no company (`ticket_nothing_to_link`)", body = ErrorEnvelope),
    ))]
async fn link_requester(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<TicketCompanies>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(UPDATE))?;
    let (id, ticket) = load(&ctx, &id, RecordAccess::Update).await?;
    let (Some(person), Some(company), Some(people)) = (
        id_in(&ticket, "requester_id"),
        id_in(&ticket, "organization_id"),
        aphel_sdk::people::companies(),
    ) else {
        return Err(AppError::validation_code(
            NOTHING_TO_LINK,
            "the ticket needs a requester and a company",
        )
        .into());
    };
    let system = AccessScope::system()
        .with_enabled_modules(ctx.scope.enabled_modules().to_vec())
        .acting_as(ACTOR, ctx.scope.user_id().as_str().to_owned());
    let elevated = Ctx::from_state(&state, &system).await?;
    people.link(&elevated, person, company).await?;
    let mut tx = ctx.begin().await?;
    ctx.events()
        .publish(
            &mut tx,
            DomainEvent::new(
                Actor::from_scope(ctx.scope),
                aphel_sdk::ai_agents::RESUME_REQUESTED,
                ctx.now(),
            )
            .with_record(RecordRef::new(RecordType::from_static(TICKET), id)),
        )
        .await?;
    tx.commit().await.map_err(AppError::from)?;
    companies(State(state), tenant, Path(id.to_string())).await
}

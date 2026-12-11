use axum::Json;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use serde::{Deserialize, Serialize};
use utoipa::{IntoParams, ToSchema};
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use crate::roles::{self, PortalRole};
use crate::service::{self, Party};
use crate::store::{self, AccessRow};
use crate::{MANAGE, TAG};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::state::AppState;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, ClientInfo, JsonBody};
use aphel_sdk::platform::application::access::Authorizer;

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(list_roles))
        .routes(routes!(list_access, grant_access))
        .routes(routes!(change_access, revoke_access))
        .routes(routes!(invite_access))
        .routes(routes!(bulk_access))
        .routes(routes!(linked_companies))
}

fn parse(raw: &str, field: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(raw.trim()).map_err(|_| {
        AppError::invalid_fields_code(
            "customer_portal_invalid_request",
            "invalid identifier",
            vec![FieldViolation::new(field, "must be a valid id")],
        )
    })
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct PortalParty {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) email: Option<String>,
}

impl From<Party> for PortalParty {
    fn from(party: Party) -> Self {
        Self {
            id: party.id.to_string(),
            name: party.name,
            email: party.email,
        }
    }
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct PortalAccess {
    pub(crate) id: String,
    pub(crate) person: PortalParty,
    pub(crate) company: PortalParty,
    #[schema(example = "admin")]
    pub(crate) role: String,
    pub(crate) invited_at: Option<String>,
    pub(crate) created_at: String,
    pub(crate) updated_at: String,
}

async fn present(ctx: &Ctx<'_>, row: AccessRow) -> Result<PortalAccess, AppError> {
    let missing = |id: Uuid| Party {
        id,
        name: String::new(),
        email: None,
    };
    let person = service::load_party(ctx, aphel_sdk::people::RECORD_TYPE, row.person_id)
        .await
        .unwrap_or_else(|_| missing(row.person_id));
    let company = service::load_party(ctx, aphel_sdk::organizations::RECORD_TYPE, row.company_id)
        .await
        .unwrap_or_else(|_| missing(row.company_id));
    Ok(PortalAccess {
        id: row.id.to_string(),
        person: person.into(),
        company: company.into(),
        role: row.role,
        invited_at: row.invited_at.map(|value| value.to_rfc3339()),
        created_at: row.created_at.to_rfc3339(),
        updated_at: row.updated_at.to_rfc3339(),
    })
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct AccessQuery {
    pub(crate) company_id: Option<String>,
    pub(crate) person_id: Option<String>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct GrantAccessRequest {
    pub(crate) person_id: String,
    pub(crate) company_id: String,
    #[schema(example = "admin")]
    pub(crate) role: String,
    #[serde(default)]
    pub(crate) invite: bool,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct ChangeAccessRequest {
    #[schema(example = "payroll")]
    pub(crate) role: String,
}

#[utoipa::path(get, path = "/customer-portal/roles", tag = TAG, operation_id = "customer_portal_roles",
    security(("session_cookie" = [])),
    description = "Roles a person can have in the customer area: `admin` (sees every section) and the roles the installed sections declare. Needs `customer_portal.manage`.",
    responses(
        (status = 200, description = "Roles", body = Data<Vec<PortalRole>>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_roles(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<PortalRole>>>, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(roles::catalog(&ctx))))
}

#[utoipa::path(get, path = "/customer-portal/access", tag = TAG, operation_id = "customer_portal_access_list",
    security(("session_cookie" = [])),
    description = "Who has access to the customer area of a company (`company_id`) or which companies a person reaches there (`person_id`). Needs `customer_portal.manage`.",
    params(AccessQuery),
    responses(
        (status = 200, description = "Accesses", body = Data<Vec<PortalAccess>>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Neither `company_id` nor `person_id` (`customer_portal_invalid_request`)", body = ErrorEnvelope),
    ))]
async fn list_access(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<AccessQuery>,
) -> Result<Json<Data<Vec<PortalAccess>>>, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let rows = match (query.company_id.as_deref(), query.person_id.as_deref()) {
        (Some(company), _) => {
            let id = parse(company, "company_id")?;
            service::load_party(&ctx, aphel_sdk::organizations::RECORD_TYPE, id).await?;
            store::of_company(ctx.pool(), id).await?
        }
        (None, Some(person)) => {
            let id = parse(person, "person_id")?;
            service::load_party(&ctx, aphel_sdk::people::RECORD_TYPE, id).await?;
            store::of_person(ctx.pool(), id).await?
        }
        (None, None) => {
            return Err(AppError::validation_code(
                "customer_portal_invalid_request",
                "inform company_id or person_id",
            )
            .into());
        }
    };
    let mut items = Vec::with_capacity(rows.len());
    for row in rows {
        items.push(present(&ctx, row).await?);
    }
    Ok(Json(Data::new(items)))
}

#[utoipa::path(post, path = "/customer-portal/access", tag = TAG, operation_id = "customer_portal_access_grant",
    security(("session_cookie" = [])),
    description = "Gives a person access to the customer area of a company they are linked to, with a role, and with `invite` emails the invitation to create the password (through `site.customers.invite`). Publishes `customer_portal.access_granted` on the company. Needs `customer_portal.manage`.",
    request_body = GrantAccessRequest,
    responses(
        (status = 201, description = "Access granted", body = Data<PortalAccess>),
        (status = 404, description = "Person or company not found (`customer_portal_record_not_found`)", body = ErrorEnvelope),
        (status = 409, description = "Access already exists (`customer_portal_access_exists`)", body = ErrorEnvelope),
        (status = 422, description = "Person not linked to the company (`customer_portal_not_linked`), unknown role (`customer_portal_invalid_role`) or person without email for the invitation (`customer_portal_person_without_email`)", body = ErrorEnvelope),
        (status = 503, description = "Invitation email not sent (`customer_portal_invite_not_sent`)", body = ErrorEnvelope),
    ))]
async fn grant_access(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    JsonBody(request): JsonBody<GrantAccessRequest>,
) -> Result<(StatusCode, Json<Data<PortalAccess>>), ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let row = service::grant(
        &ctx,
        parse(&request.person_id, "person_id")?,
        parse(&request.company_id, "company_id")?,
        &request.role,
        request.invite,
        client.0.ip,
    )
    .await?;
    Ok((
        StatusCode::CREATED,
        Json(Data::new(present(&ctx, row).await?)),
    ))
}

#[utoipa::path(patch, path = "/customer-portal/access/{access_id}", tag = TAG, operation_id = "customer_portal_access_change",
    security(("session_cookie" = [])),
    description = "Changes the role of an access (`customer_portal.access_changed`). Needs `customer_portal.manage`.",
    params(("access_id" = String, Path, description = "Access id")),
    request_body = ChangeAccessRequest,
    responses(
        (status = 200, description = "Access changed", body = Data<PortalAccess>),
        (status = 404, description = "Access not found (`customer_portal_access_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Unknown role (`customer_portal_invalid_role`)", body = ErrorEnvelope),
    ))]
async fn change_access(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    Path(access_id): Path<String>,
    JsonBody(request): JsonBody<ChangeAccessRequest>,
) -> Result<Json<Data<PortalAccess>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = Uuid::parse_str(access_id.trim()).map_err(|_| service::not_found())?;
    let row = service::change_role(&ctx, id, &request.role, client.0.ip).await?;
    Ok(Json(Data::new(present(&ctx, row).await?)))
}

#[utoipa::path(delete, path = "/customer-portal/access/{access_id}", tag = TAG, operation_id = "customer_portal_access_revoke",
    security(("session_cookie" = [])),
    description = "Removes the access (`customer_portal.access_revoked`). The customer account stays; it just no longer reaches this company. Needs `customer_portal.manage`.",
    params(("access_id" = String, Path, description = "Access id")),
    responses(
        (status = 204, description = "Access removed"),
        (status = 404, description = "Access not found (`customer_portal_access_not_found`)", body = ErrorEnvelope),
    ))]
async fn revoke_access(
    State(state): State<AppState>,
    tenant: AuthContext,
    client: ClientInfo,
    Path(access_id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = Uuid::parse_str(access_id.trim()).map_err(|_| service::not_found())?;
    service::revoke(&ctx, id, client.0.ip).await?;
    Ok(StatusCode::NO_CONTENT)
}

#[utoipa::path(post, path = "/customer-portal/access/{access_id}/invite", tag = TAG, operation_id = "customer_portal_access_invite",
    security(("session_cookie" = [])),
    description = "Emails the invitation again (a new link valid for 7 days). Needs `customer_portal.manage`.",
    params(("access_id" = String, Path, description = "Access id")),
    responses(
        (status = 200, description = "Invitation sent", body = Data<PortalAccess>),
        (status = 404, description = "Access not found (`customer_portal_access_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Person without email (`customer_portal_person_without_email`)", body = ErrorEnvelope),
        (status = 503, description = "Email not sent (`customer_portal_invite_not_sent`)", body = ErrorEnvelope),
    ))]
async fn invite_access(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(access_id): Path<String>,
) -> Result<Json<Data<PortalAccess>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let id = Uuid::parse_str(access_id.trim()).map_err(|_| service::not_found())?;
    let row = service::invite(&ctx, id).await?;
    Ok(Json(Data::new(present(&ctx, row).await?)))
}

#[utoipa::path(post, path = "/customer-portal/access/bulk", tag = TAG, operation_id = "customer_portal_access_bulk",
    security(("session_cookie" = [])),
    description = "Gives every person linked to the chosen companies (`company_ids`, or `all_companies`) who has an email and no access yet access to the customer area with `role`, and with `invite` emails each one the invitation. Up to 10 companies run at once and return the counts; more companies or `all_companies` run in the background (`queued`) and finish with the `customer_portal.bulk_access_completed` event. Each access publishes `customer_portal.access_granted`. Needs `customer_portal.manage`.",
    request_body = crate::bulk::BulkAccessRequest,
    responses(
        (status = 200, description = "Counts, or `queued` when it runs in the background", body = Data<crate::bulk::BulkAccessSummary>),
        (status = 403, description = "Missing permission (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "No company chosen or invalid id (`customer_portal_invalid_request`), unknown role (`customer_portal_invalid_role`)", body = ErrorEnvelope),
    ))]
async fn bulk_access(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(request): JsonBody<crate::bulk::BulkAccessRequest>,
) -> Result<Json<Data<crate::bulk::BulkAccessSummary>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    Ok(Json(Data::new(crate::bulk::start(&ctx, request).await?)))
}

#[derive(Debug, Deserialize, IntoParams)]
pub(crate) struct CompaniesQuery {
    pub(crate) person_id: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct LinkedCompany {
    pub(crate) id: String,
    pub(crate) name: String,
    pub(crate) has_access: bool,
}

#[utoipa::path(get, path = "/customer-portal/companies", tag = TAG, operation_id = "customer_portal_linked_companies",
    security(("session_cookie" = [])),
    description = "Companies the person is linked to (main company and other links), marking those the person already reaches in the customer area. Needs `customer_portal.manage`.",
    params(CompaniesQuery),
    responses(
        (status = 200, description = "Linked companies", body = Data<Vec<LinkedCompany>>),
        (status = 404, description = "Person not found (`customer_portal_record_not_found`)", body = ErrorEnvelope),
    ))]
async fn linked_companies(
    State(state): State<AppState>,
    tenant: AuthContext,
    Query(query): Query<CompaniesQuery>,
) -> Result<Json<Data<Vec<LinkedCompany>>>, ApiError> {
    tenant.scope.require(&MANAGE)?;
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    let person = parse(&query.person_id, "person_id")?;
    service::load_party(&ctx, aphel_sdk::people::RECORD_TYPE, person).await?;
    let granted: Vec<Uuid> = store::of_person(ctx.pool(), person)
        .await?
        .into_iter()
        .map(|row| row.company_id)
        .collect();
    let mut items = Vec::new();
    for company in service::linked_companies(&ctx, person)
        .await?
        .into_iter()
        .take(100)
    {
        let Ok(party) =
            service::load_party(&ctx, aphel_sdk::organizations::RECORD_TYPE, company).await
        else {
            continue;
        };
        items.push(LinkedCompany {
            id: company.to_string(),
            name: party.name,
            has_access: granted.contains(&company),
        });
    }
    items.sort_by(|left, right| left.name.cmp(&right.name));
    Ok(Json(Data::new(items)))
}

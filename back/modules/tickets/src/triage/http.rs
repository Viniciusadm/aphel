use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::access::require_organization_record_scope;
use aphel_sdk::messaging::conversation_handling;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::tickets::{INBOUND, TRIAGE};

use super::store::{self, SenderRule};
use super::{
    About, CATEGORIES, CATEGORY_INTERNAL, CATEGORY_NOTICE, CATEGORY_REQUEST, REASON_MANUAL,
    STATUS_AWAITING_CONTACT, STATUS_CONVERTED, STATUS_DISMISSED, STATUS_NOT_TICKET, VERDICT_ALLOW,
    VERDICT_BLOCK,
};

pub(crate) const TAG: &str = "tickets";
const NOT_FOUND: &str = "ticket_inbound_not_found";
const INVALID: &str = "ticket_inbound_invalid";

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(message))
        .routes(routes!(convert))
        .routes(routes!(reject))
        .routes(routes!(dismiss))
        .routes(routes!(list_senders, save_sender))
        .routes(routes!(delete_sender))
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct ConvertInput {
    contact_id: Option<String>,
    #[schema(example = "internal")]
    notice: Option<String>,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct RejectInput {
    category: String,
}

#[derive(Debug, Deserialize, ToSchema)]
pub(crate) struct SenderInput {
    pattern: String,
    verdict: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct TriageMessageItem {
    body: String,
    #[schema(value_type = Option<u32>, example = 4)]
    quote_line: Option<usize>,
    #[schema(value_type = String, format = DateTime)]
    at: DateTime<Utc>,
    files: Vec<String>,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct TriageMessage {
    messages: Vec<TriageMessageItem>,
    complete: bool,
}

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID,
        "invalid received message action",
        vec![FieldViolation::new(field, message)],
    )
}

fn item_id(id: &str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id)
        .map_err(|_| AppError::not_found_code(NOT_FOUND, "received message not found"))
}

async fn load(ctx: &Ctx<'_>, id: Uuid) -> Result<Value, AppError> {
    ctx.load_record(INBOUND, id)
        .await?
        .ok_or_else(|| AppError::not_found_code(NOT_FOUND, "received message not found"))
}

fn text<'a>(record: &'a Value, key: &str) -> Option<&'a str> {
    record
        .get(key)
        .and_then(Value::as_str)
        .filter(|value| !value.trim().is_empty())
}

#[utoipa::path(get, path = "/tickets/triage/{id}/message", tag = TAG, operation_id = "tickets_triage_message",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Received message id")),
    description = "The whole text of a received message (permission `tickets.triage`): the message that created the item and the ones the sender wrote after it in the same conversation, oldest first, with the names of the attached files. `quote_line` is the line where the quoted history starts. When the conversation is gone, `messages` has only the stored excerpt and `complete` is false.",
    responses(
        (status = 200, description = "The messages", body = Data<TriageMessage>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown received message (`ticket_inbound_not_found`)", body = ErrorEnvelope),
    ))]
async fn message(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<TriageMessage>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(TRIAGE))?;
    let record = load(&ctx, item_id(&id)?).await?;
    let created_at = text(&record, "created_at")
        .and_then(|at| DateTime::parse_from_rfc3339(at).ok())
        .map_or_else(Utc::now, |at| at.with_timezone(&Utc));
    let conversation = text(&record, "conversation_id").and_then(|id| Uuid::parse_str(id).ok());
    let received = match (conversation, conversation_handling(ctx.services())) {
        (Some(conversation), Some(handling)) => {
            handling
                .received_since(&ctx, conversation, created_at)
                .await?
        }
        _ => Vec::new(),
    };
    let complete = !received.is_empty();
    let messages = if complete {
        received
            .into_iter()
            .map(|message| TriageMessageItem {
                body: message.body,
                quote_line: message.quote_line,
                at: message.at,
                files: message.files,
            })
            .collect()
    } else {
        vec![TriageMessageItem {
            body: text(&record, "excerpt").unwrap_or_default().to_owned(),
            quote_line: None,
            at: created_at,
            files: Vec::new(),
        }]
    };
    Ok(Json(Data::new(TriageMessage { messages, complete })))
}

#[utoipa::path(post, path = "/tickets/triage/{id}/convert", tag = TAG, operation_id = "tickets_triage_convert",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Received message id")),
    request_body = ConvertInput,
    description = "Marks a received message as a request (permission `tickets.triage`). The correction teaches the AI that classifies received messages. With a contact (the given one or the one already identified) a ticket is opened for the conversation; without one the message waits for a contact. With `notice` a ticket marked as `no_reply` is opened right away: `internal` opens an internal ticket, with no company nor requester; `notice` opens one about a customer, looking for the company by the document number or name written in the message. Automations and AI agents never write to its sender.",
    responses(
        (status = 200, description = "The received message after the action", body = Data<Value>),
        (status = 403, description = "Missing `tickets.triage` or `tickets.create` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown received message (`ticket_inbound_not_found`)", body = ErrorEnvelope),
    ))]
async fn convert(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<ConvertInput>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(TRIAGE))?;
    let id = item_id(&id)?;
    let record = load(&ctx, id).await?;
    if text(&record, "status") == Some(STATUS_CONVERTED) {
        return Ok(Json(Data::new(record)));
    }
    if let Some(notice) = input.notice.as_deref() {
        let about = match notice {
            CATEGORY_INTERNAL => About::Company,
            CATEGORY_NOTICE => About::Customer,
            _ => return Err(invalid("notice", "must be internal or notice").into()),
        };
        super::open_notice(&ctx, id, &record, REASON_MANUAL, about).await?;
        return Ok(Json(Data::new(load(&ctx, id).await?)));
    }
    let contact = input
        .contact_id
        .as_deref()
        .filter(|contact| !contact.trim().is_empty())
        .or_else(|| text(&record, "contact_id"))
        .map(str::to_owned);
    if let Some(contact) = &contact
        && Uuid::parse_str(contact).is_err()
    {
        return Err(invalid("contact_id", "must be a contact id").into());
    }
    let mut changes = json!({
        "category": CATEGORY_REQUEST,
        "status": STATUS_AWAITING_CONTACT,
        "reason": REASON_MANUAL,
    });
    if let Some(contact) = &contact {
        changes["contact_id"] = json!(contact);
    }
    ctx.update_record(INBOUND, id, changes).await?;
    if let Some(contact) = &contact {
        super::link_contact(&ctx, id, contact, Vec::new()).await?;
    }
    Ok(Json(Data::new(load(&ctx, id).await?)))
}

#[utoipa::path(post, path = "/tickets/triage/{id}/reject", tag = TAG, operation_id = "tickets_triage_reject",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Received message id")),
    request_body = RejectInput,
    description = "Marks a received message as not being a request: `spam`, `promotion` or `unrelated` (permission `tickets.triage`). The correction teaches the AI that classifies received messages.",
    responses(
        (status = 200, description = "The received message after the action", body = Data<Value>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown received message (`ticket_inbound_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "Unknown category (`ticket_inbound_invalid`)", body = ErrorEnvelope),
    ))]
async fn reject(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<RejectInput>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(TRIAGE))?;
    if [CATEGORY_REQUEST, CATEGORY_INTERNAL, CATEGORY_NOTICE].contains(&input.category.as_str())
        || !CATEGORIES.contains(&input.category.as_str())
    {
        return Err(invalid("category", "must be spam, promotion or unrelated").into());
    }
    let id = item_id(&id)?;
    let record = load(&ctx, id).await?;
    if text(&record, "status") == Some(STATUS_CONVERTED) {
        return Err(invalid("status", "the message already became a ticket").into());
    }
    ctx.update_record(
        INBOUND,
        id,
        json!({ "category": input.category, "status": STATUS_NOT_TICKET, "reason": REASON_MANUAL }),
    )
    .await?;
    Ok(Json(Data::new(load(&ctx, id).await?)))
}

#[utoipa::path(post, path = "/tickets/triage/{id}/dismiss", tag = TAG, operation_id = "tickets_triage_dismiss",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Received message id")),
    description = "Takes a received message out of the triage without opening a ticket (permission `tickets.triage`).",
    responses(
        (status = 200, description = "The received message after the action", body = Data<Value>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown received message (`ticket_inbound_not_found`)", body = ErrorEnvelope),
    ))]
async fn dismiss(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<Json<Data<Value>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(TRIAGE))?;
    let id = item_id(&id)?;
    let record = load(&ctx, id).await?;
    if text(&record, "status") == Some(STATUS_CONVERTED) {
        return Ok(Json(Data::new(record)));
    }
    ctx.update_record(INBOUND, id, json!({ "status": STATUS_DISMISSED }))
        .await?;
    Ok(Json(Data::new(load(&ctx, id).await?)))
}

#[utoipa::path(get, path = "/tickets/triage/senders", tag = TAG, operation_id = "tickets_triage_senders",
    security(("session_cookie" = [])),
    description = "Addresses and domains (`@example.com`) whose messages always become requests (`allow`) or are always set aside (`block`), permission `tickets.triage`.",
    responses(
        (status = 200, description = "Sender rules", body = Data<Vec<SenderRule>>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn list_senders(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<SenderRule>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(TRIAGE))?;
    Ok(Json(Data::new(store::senders(ctx.pool()).await?)))
}

fn valid_pattern(pattern: &str) -> bool {
    let pattern = pattern.trim();
    if pattern.len() < 3 || pattern.len() > 255 || pattern.contains(char::is_whitespace) {
        return false;
    }
    match pattern.split_once('@') {
        Some(("", domain)) => domain.contains('.'),
        Some((local, domain)) => !local.is_empty() && domain.contains('.'),
        None => pattern.chars().filter(char::is_ascii_digit).count() >= 8,
    }
}

#[utoipa::path(post, path = "/tickets/triage/senders", tag = TAG, operation_id = "tickets_triage_sender_save",
    security(("session_cookie" = [])),
    request_body = SenderInput,
    description = "Saves a sender rule (permission `tickets.triage`): an address, a phone number or a domain written as `@example.com`, with `allow` or `block`. Blocking also dismisses the pending triage items from that sender or domain. The rules apply to every mailbox, so the organization scope is needed.",
    responses(
        (status = 200, description = "Every sender rule", body = Data<Vec<SenderRule>>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 422, description = "Invalid address or verdict (`ticket_inbound_invalid`)", body = ErrorEnvelope),
    ))]
async fn save_sender(
    State(state): State<AppState>,
    tenant: AuthContext,
    JsonBody(input): JsonBody<SenderInput>,
) -> Result<Json<Data<Vec<SenderRule>>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    require_organization_record_scope(ctx.scope, &Permission::from_static(TRIAGE))?;
    if !valid_pattern(&input.pattern) {
        return Err(invalid("pattern", "must be an address, a phone number or @domain").into());
    }
    if ![VERDICT_ALLOW, VERDICT_BLOCK].contains(&input.verdict.as_str()) {
        return Err(invalid("verdict", "must be allow or block").into());
    }
    let user = (!ctx.scope.is_system()).then(|| ctx.scope.user_id().as_str().to_owned());
    let pattern = input.pattern.trim().to_lowercase();
    store::save_sender(ctx.pool(), &pattern, &input.verdict, user.as_deref()).await?;
    if input.verdict == VERDICT_BLOCK {
        let pending = store::pending_matching(
            ctx.pool(),
            &[STATUS_AWAITING_CONTACT, STATUS_NOT_TICKET],
            &pattern,
        )
        .await?;
        for id in pending {
            ctx.update_record(INBOUND, id, json!({ "status": STATUS_DISMISSED }))
                .await?;
        }
    }
    Ok(Json(Data::new(store::senders(ctx.pool()).await?)))
}

#[utoipa::path(delete, path = "/tickets/triage/senders/{id}", tag = TAG, operation_id = "tickets_triage_sender_delete",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Sender rule id")),
    description = "Removes a sender rule (permission `tickets.triage`).",
    responses(
        (status = 204, description = "Removed"),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown sender rule (`ticket_inbound_not_found`)", body = ErrorEnvelope),
    ))]
async fn delete_sender(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
) -> Result<StatusCode, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    require_organization_record_scope(ctx.scope, &Permission::from_static(TRIAGE))?;
    if !store::delete_sender(ctx.pool(), &id).await? {
        return Err(AppError::not_found_code(NOT_FOUND, "sender rule not found").into());
    }
    Ok(StatusCode::NO_CONTENT)
}

use axum::{
    Json,
    extract::{Path, State},
    http::StatusCode,
};
use serde::Serialize;
use serde_json::{Value, json};
use utoipa::ToSchema;
use utoipa_axum::{router::OpenApiRouter, routes};
use uuid::Uuid;

use crate::api::dto::common::{Data, ErrorEnvelope, Page};
use crate::api::dto::query::RecordListQuery;
use crate::api::error::ApiError;
use crate::api::extractors::{AuthContext, IfMatch, JsonBody, Pagination};
use crate::application::access::Authorizer;
use crate::application::query::RecordQueryEngine;
use crate::domain::access::AccessScope;
use crate::records::RecordCtx;
use crate::state::AppState;

pub fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(entities))
        .routes(routes!(list, create))
        .routes(routes!(get, update, delete))
        .routes(routes!(access))
        .routes(routes!(field_options))
}

#[derive(Debug, serde::Deserialize, utoipa::IntoParams)]
struct FieldOptionsQuery {
    search: Option<String>,
    ids: Option<String>,
    limit: Option<u64>,
}

#[utoipa::path(get, path = "/entities/{entity}/fields/{field}/options", tag = "fields", operation_id = "entity_field_options", security(("session_cookie" = [])),
    params(("entity" = String, Path, description = "Record type of the record the field belongs to"), ("field" = String, Path, description = "Reference field key"), FieldOptionsQuery),
    description = "Names of the records a reference field points to: the identity, title and code (title_code) of each, nothing else. With `ids` (comma separated, up to 200) it names those records and needs read access to the record type of the field; without `ids` it lists the records the field can take (matching `search`, up to `limit`, default 20, at most 50, archived records left out) and needs permission to create or update that record type and to edit the field. It does not need read access to the records pointed to: whoever may fill or read the field sees their names, while the records themselves stay behind their own permission.",
    responses(
        (status = 200, body = Data<Vec<crate::records::ReferenceOption>>),
        (status = 403, description = "No read access to the record type (`permission_denied`), or no permission to fill the field", body = ErrorEnvelope),
        (status = 404, description = "Unknown record type, or a field that is not a visible reference field (`reference_field_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "More than 200 identities or an invalid identity (`reference_options_invalid`)", body = ErrorEnvelope),
    ))]
async fn field_options(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((entity, field)): Path<(String, String)>,
    axum::extract::Query(params): axum::extract::Query<FieldOptionsQuery>,
) -> Result<Json<Data<Vec<crate::records::ReferenceOption>>>, ApiError> {
    let ids = params
        .ids
        .as_deref()
        .unwrap_or_default()
        .split(',')
        .map(str::trim)
        .filter(|id| !id.is_empty())
        .map(|id| {
            Uuid::parse_str(id).map_err(|_| {
                crate::errors::AppError::invalid_fields_code(
                    crate::records::REFERENCE_OPTIONS_INVALID,
                    "invalid reference options request",
                    vec![crate::errors::FieldViolation::new(
                        "ids",
                        "must be record identities",
                    )],
                )
            })
        })
        .collect::<Result<Vec<_>, _>>()?;
    let ports = crate::records::query_ports(&state).await?;
    let options = crate::records::reference_options(
        &state.db()?,
        &state.registry().await?,
        crate::application::query::RecordQueryPorts::definitions(&ports),
        &tenant.scope,
        crate::records::ReferenceOptionsQuery {
            record_type: &entity,
            field: &field,
            search: params.search.as_deref(),
            ids: &ids,
            limit: params.limit.unwrap_or(20),
        },
    )
    .await?;
    Ok(Json(Data::new(options)))
}

#[utoipa::path(get, path = "/entities", tag = "fields", operation_id = "entities_list", security(("session_cookie" = [])), responses((status = 200, body = Object), (status = 403, body = ErrorEnvelope)))]
async fn entities(
    State(state): State<AppState>,
    tenant: AuthContext,
) -> Result<Json<Data<Vec<Value>>>, ApiError> {
    let registry = state.registry().await?;
    let app = crate::modules::app();
    let items = registry.definitions().filter(|entity| {
        let enabled = app.record_contributions().iter().find(|entry|entry.registers.as_ref() == Some(&entity.record_type)).is_none_or(|entry|app.is_enabled(entry.module));
        enabled && (tenant.scope.require(&crate::domain::access::Permission::SETTINGS_MANAGE).is_ok() || tenant.scope.require(&entity.read_permission).is_ok() || entity.action_permission("create").is_some_and(|permission|tenant.scope.require(&permission).is_ok()))
    }).map(|entity| {
        let create = entity.action_permission("create");
        let update = entity.action_permission("update");
        json!({
            "key":entity.key,"record_type":entity.record_type.as_str(),"storage":entity.storage,"title_field":entity.title_field,
            "labels":entity.capabilities.plural_labels_value().or_else(||entity.custom.as_ref().map(|labels|labels.plural.clone().into())).unwrap_or_else(||entity.record_type.as_str().to_owned().into()),
            "singular_labels":entity.singular_labels(),
            "traits":entity.capabilities.traits,"indexes":entity.indexes,"references":entity.references,
            "bulk_fields":entity.capabilities.bulk_fields,
            "permissions":{"read":entity.read_permission.as_str(),"create":create.as_ref().map(|permission|permission.as_str()),"update":update.as_ref().map(|permission|permission.as_str()),"archive":entity.action_permission("archive").as_ref().map(|permission|permission.as_str().to_owned()),"delete":entity.action_permission("delete").as_ref().map(|permission|permission.as_str().to_owned()),"export":entity.action_permission("export").as_ref().map(|permission|permission.as_str().to_owned())},
            "access":{"read":tenant.scope.require(&entity.read_permission).is_ok(),"create":create.is_some_and(|permission|tenant.scope.require(&permission).is_ok()),"update":update.is_some_and(|permission|tenant.scope.require(&permission).is_ok())},
        })
    }).collect();
    Ok(Json(Data::new(items)))
}

#[utoipa::path(get, path = "/entities/{entity}/records", tag = "fields", operation_id = "entity_records_list", security(("session_cookie" = [])), params(("entity" = String, Path)), responses((status = 200, body = Page<Value>), (status = 403, body = ErrorEnvelope)))]
async fn list(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(entity): Path<String>,
    RecordListQuery(query): RecordListQuery,
    pagination: Pagination,
) -> Result<Json<Page<Value>>, ApiError> {
    let registry = state.registry().await?;
    let definition = registry.require(&entity)?;
    let ports = crate::records::query_ports(&state).await?;
    let listing = RecordQueryEngine::new(&ports)
        .query(&tenant.scope, definition.record_type.as_str(), query)
        .await?;
    let items = registry
        .handler(&entity)?
        .load_listed(&RecordCtx::new(&tenant.scope, &state), &listing.items)
        .await?;
    Ok(Json(Page::new(items, listing.total, pagination)))
}

#[utoipa::path(post, path = "/entities/{entity}/records", tag = "fields", operation_id = "entity_records_create", security(("session_cookie" = [])), params(("entity" = String, Path)), request_body = Value, responses((status = 201, body = Data<Value>), (status = 422, body = ErrorEnvelope)))]
async fn create(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(entity): Path<String>,
    JsonBody(body): JsonBody<Value>,
) -> Result<(StatusCode, Json<Data<Value>>), ApiError> {
    let value = state
        .registry()
        .await?
        .handler(&entity)?
        .create(&RecordCtx::new(&tenant.scope, &state), body)
        .await?;
    Ok((StatusCode::CREATED, Json(Data::new(value))))
}

#[utoipa::path(get, path = "/entities/{entity}/records/{id}", tag = "fields", operation_id = "entity_records_get", security(("session_cookie" = [])), params(("entity" = String, Path), ("id" = String, Path)), responses((status = 200, body = Data<Value>), (status = 404, body = ErrorEnvelope)))]
async fn get(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((entity, id)): Path<(String, Uuid)>,
) -> Result<Json<Data<Value>>, ApiError> {
    let value = state
        .registry()
        .await?
        .handler(&entity)?
        .load(&RecordCtx::new(&tenant.scope, &state), id)
        .await?
        .ok_or_else(|| {
            crate::errors::AppError::not_found_code("record_not_found", "record was not found")
        })?;
    Ok(Json(Data::new(value)))
}

#[derive(Debug, Serialize, ToSchema)]
pub struct RecordAccessResponse {
    pub exists: bool,
    pub readable: bool,
}

#[utoipa::path(get, path = "/entities/{entity}/records/{id}/access", tag = "fields", operation_id = "entity_records_access", security(("session_cookie" = [])), params(("entity" = String, Path), ("id" = String, Path)),
    responses(
        (status = 200, description = "Whether the record exists and whether the caller can read it, so a screen can say \"you have no access\" instead of \"not found\". Needs the read permission of the record type at any scope", body = Data<RecordAccessResponse>),
        (status = 403, description = "Missing the read permission of the record type (`permission_denied`)", body = ErrorEnvelope),
    ))]
async fn access(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((entity, id)): Path<(String, Uuid)>,
) -> Result<Json<Data<RecordAccessResponse>>, ApiError> {
    let registry = state.registry().await?;
    tenant
        .scope
        .require(&registry.require(&entity)?.read_permission)?;
    let handler = registry.handler(&entity)?;
    let readable = handler
        .load(&RecordCtx::new(&tenant.scope, &state), id)
        .await?
        .is_some();
    let exists = readable
        || handler
            .load(&RecordCtx::new(&AccessScope::system(), &state), id)
            .await?
            .is_some();
    Ok(Json(Data::new(RecordAccessResponse { exists, readable })))
}

#[utoipa::path(patch, path = "/entities/{entity}/records/{id}", tag = "fields", operation_id = "entity_records_update", security(("session_cookie" = [])), params(("entity" = String, Path), ("id" = String, Path)), request_body = Value, responses((status = 200, body = Data<Value>), (status = 409, body = ErrorEnvelope)))]
async fn update(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((entity, id)): Path<(String, Uuid)>,
    IfMatch(expected): IfMatch,
    JsonBody(body): JsonBody<Value>,
) -> Result<Json<Data<Value>>, ApiError> {
    let registry = state.registry().await?;
    let definition = registry.require(&entity)?;
    let handler = registry.handler(&entity)?;
    let record_ctx = RecordCtx::new(&tenant.scope, &state);
    let value = if expected.is_some() {
        if !handler.durable_mutations() {
            return Err(
                crate::records::operation_not_supported(&entity, "versioned updates").into(),
            );
        }
        tenant.scope.require(
            definition
                .update_permission
                .as_ref()
                .ok_or_else(|| crate::records::operation_not_supported(&entity, "updates"))?,
        )?;
        if handler.load(&record_ctx, id).await?.is_none() {
            return Err(crate::errors::AppError::not_found_code(
                "record_not_found",
                "record was not found",
            )
            .into());
        }
        let mut tx = state
            .db()?
            .begin()
            .await
            .map_err(crate::errors::AppError::from)?
            .into();
        crate::records::lock_version(&mut tx, &definition.table, id, expected).await?;
        let pending = handler.update_in_tx(&record_ctx, &mut tx, id, body).await?;
        tx.commit().await.map_err(crate::errors::AppError::from)?;
        if let Some(pending) = pending {
            pending
                .committed(&crate::Ctx::from_state(&state, &tenant.scope).await?)
                .await;
        }
        handler.load(&record_ctx, id).await?.unwrap_or_else(|| json!({"id": id, "record_type": definition.record_type.as_str(), "entity": definition.key}))
    } else {
        handler.update(&record_ctx, id, body).await?
    };
    Ok(Json(Data::new(value)))
}

#[utoipa::path(delete, path = "/entities/{entity}/records/{id}", tag = "fields", operation_id = "entity_records_delete", security(("session_cookie" = [])), params(("entity" = String, Path), ("id" = String, Path)), responses((status = 204), (status = 409, body = ErrorEnvelope)))]
async fn delete(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path((entity, id)): Path<(String, Uuid)>,
) -> Result<StatusCode, ApiError> {
    state
        .registry()
        .await?
        .handler(&entity)?
        .delete(&RecordCtx::new(&tenant.scope, &state), id)
        .await?;
    Ok(StatusCode::NO_CONTENT)
}

use std::collections::BTreeMap;

use async_trait::async_trait;
use axum::http::{HeaderValue, Method, StatusCode, header};
use axum::response::{IntoResponse, Response};
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_contract_site::{
    PageSource, SiteApiHandler, SiteApiRequest, SiteBundle, SiteContentSource, SiteCustomer,
    SiteMenuItem, SitePage, SitePageSeo, SiteTemplate,
};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::customer_portal::{
    ADMIN_ROLE, KEY, PortalCall, PortalReply, SECTION_POINT, SLOT_POINT,
};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::domain::access::AccessScope;

use crate::{sections, service, store};

const AREA_TEMPLATE: &str = "site/area.html";
const AREA_ISLAND: &str = "area";
const NOT_SIGNED_IN: &str = "customer_portal_sign_in_required";
const NO_ACCESS: &str = "customer_portal_no_access";
const SECTION_NOT_FOUND: &str = "customer_portal_section_not_found";

pub(crate) struct PortalSite;

#[async_trait]
impl SiteContentSource for PortalSite {
    async fn bundles(&self) -> Result<Vec<SiteBundle>, AppError> {
        Ok(vec![SiteBundle {
            owner: KEY.to_owned(),
            name: Some("Área do cliente".to_owned()),
            revision: env!("CARGO_PKG_VERSION").to_owned(),
            pages: vec![SitePage {
                key: "area".to_owned(),
                path: "/area".to_owned(),
                template: AREA_TEMPLATE.to_owned(),
                source: PageSource::Static,
                title: None,
                seo: SitePageSeo {
                    noindex: true,
                    ..Default::default()
                },
                data: None,
                requires_customer: true,
                customer_field: None,
                prefix: None,
                term: None,
                feed: false,
            }],
            exposures: Vec::new(),
            templates: vec![SiteTemplate {
                name: AREA_TEMPLATE.to_owned(),
                source: include_str!("../site/area.html").to_owned(),
            }],
            theme: None,
            islands: vec![AREA_ISLAND.to_owned()],
            csp: Default::default(),
            account: vec![SiteMenuItem {
                key: "area".to_owned(),
                label: "Área do cliente".to_owned(),
                page: "area".to_owned(),
                labels: BTreeMap::from([("en".to_owned(), "Customer area".to_owned())]),
            }],
        }])
    }

    async fn asset(
        &self,
        _owner: &str,
        _path: &str,
    ) -> Result<Option<(String, Vec<u8>)>, AppError> {
        Ok(None)
    }

    async fn island(&self, owner: &str, name: &str) -> Result<Option<Vec<u8>>, AppError> {
        if owner != KEY || name != AREA_ISLAND {
            return Ok(None);
        }
        Ok(aphel_sdk::platform::api::core_island(owner, name))
    }
}

fn json_response(status: StatusCode, value: Value) -> Response {
    let mut response = (status, axum::Json(value)).into_response();
    response.headers_mut().insert(
        header::CACHE_CONTROL,
        HeaderValue::from_static("private, no-store"),
    );
    response
}

fn person_of(customer: Option<&SiteCustomer>) -> Result<(String, Uuid), AppError> {
    let customer = customer.ok_or_else(|| {
        AppError::unauthorized_code(
            NOT_SIGNED_IN,
            "entre na sua conta para ver a área do cliente",
        )
    })?;
    let person = customer
        .person_id
        .as_deref()
        .and_then(|id| Uuid::parse_str(id).ok())
        .ok_or_else(|| {
            AppError::forbidden_code(
                NO_ACCESS,
                "sua conta ainda não tem acesso à área do cliente",
            )
        })?;
    Ok((customer.id.clone(), person))
}

fn service_scope(customer_id: &str) -> AccessScope {
    AccessScope::system().acting_as(KEY, customer_id)
}

#[derive(Clone)]
pub(crate) struct SectionEntry {
    pub(crate) key: String,
    pub(crate) label: BTreeMap<String, String>,
    pub(crate) island: String,
    pub(crate) roles: Vec<String>,
    pub(crate) order: i64,
    pub(crate) icon: Option<String>,
    pub(crate) native: bool,
    pub(crate) slots: Vec<String>,
}

pub(crate) fn section_entries(ctx: &Ctx<'_>) -> Vec<SectionEntry> {
    let mut entries: Vec<SectionEntry> = sections::native(ctx)
        .iter()
        .map(|section| {
            let info = section.info();
            SectionEntry {
                key: info.key,
                label: info.label,
                island: info.island,
                roles: info.roles.into_iter().map(|role| role.key).collect(),
                order: i64::from(info.order),
                icon: info.icon,
                native: true,
                slots: Vec::new(),
            }
        })
        .collect();
    for contribution in ctx.app().runtime_contributions(SECTION_POINT) {
        let data = &contribution.data;
        let Some(island) = data
            .get("island")
            .and_then(Value::as_str)
            .filter(|island| island.contains(':'))
        else {
            continue;
        };
        entries.push(SectionEntry {
            key: contribution.name.to_owned(),
            label: data
                .get("label")
                .and_then(|label| serde_json::from_value(label.clone()).ok())
                .unwrap_or_else(|| {
                    BTreeMap::from([("pt-BR".to_owned(), contribution.name.to_owned())])
                }),
            island: island.to_owned(),
            roles: data
                .get("roles")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(|role| role.get("key").and_then(Value::as_str).map(str::to_owned))
                .collect(),
            order: data.get("order").and_then(Value::as_i64).unwrap_or(100),
            icon: data.get("icon").and_then(Value::as_str).map(str::to_owned),
            native: false,
            slots: data
                .get("slots")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(Value::as_str)
                .map(str::to_owned)
                .collect(),
        });
    }
    entries.sort_by(|left, right| left.order.cmp(&right.order).then(left.key.cmp(&right.key)));
    entries
}

pub(crate) fn slot_providers(ctx: &Ctx<'_>) -> Value {
    let mut slots: BTreeMap<String, Vec<(i64, String)>> = BTreeMap::new();
    for contribution in ctx.app().runtime_contributions(SLOT_POINT) {
        let data = &contribution.data;
        let (Some(slot), Some(island)) = (
            data.get("slot").and_then(Value::as_str),
            data.get("island")
                .and_then(Value::as_str)
                .filter(|island| island.contains(':')),
        ) else {
            continue;
        };
        slots.entry(slot.to_owned()).or_default().push((
            data.get("order").and_then(Value::as_i64).unwrap_or(100),
            island.to_owned(),
        ));
    }
    Value::Object(
        slots
            .into_iter()
            .map(|(slot, mut islands)| {
                islands.sort();
                (
                    slot,
                    json!(
                        islands
                            .into_iter()
                            .map(|(_, island)| island)
                            .collect::<Vec<_>>()
                    ),
                )
            })
            .collect(),
    )
}

pub(crate) fn allowed(entry: &SectionEntry, role: &str) -> bool {
    role == ADMIN_ROLE || entry.roles.is_empty() || entry.roles.iter().any(|known| known == role)
}

async fn me(ctx: &Ctx<'_>, customer: &SiteCustomer, person: Uuid) -> Result<Value, AppError> {
    let entries = section_entries(ctx);
    let mut companies = Vec::new();
    for access in store::of_person(ctx.pool(), person).await? {
        let Ok(company) = service::load_party(
            ctx,
            aphel_sdk::organizations::RECORD_TYPE,
            access.company_id,
        )
        .await
        else {
            continue;
        };
        let visible: Vec<Value> = entries
            .iter()
            .filter(|entry| allowed(entry, &access.role))
            .map(|entry| json!({ "key": entry.key, "label": entry.label, "island": entry.island, "icon": entry.icon }))
            .collect();
        companies.push(json!({
            "id": access.company_id,
            "name": company.name,
            "role": access.role,
            "sections": visible,
        }));
    }
    companies.sort_by(|left, right| {
        left["name"]
            .as_str()
            .unwrap_or_default()
            .cmp(right["name"].as_str().unwrap_or_default())
    });
    Ok(json!({
        "customer": { "name": customer.name, "email": customer.email },
        "companies": companies,
        "slots": slot_providers(ctx),
    }))
}

async fn section_call(
    ctx: &Ctx<'_>,
    request: &SiteApiRequest,
    customer_id: String,
    person: Uuid,
    rest: &str,
) -> Result<Response, AppError> {
    let mut parts = rest.splitn(3, '/');
    let (Some(key), Some(company)) = (parts.next(), parts.next()) else {
        return Err(AppError::not_found_code(
            SECTION_NOT_FOUND,
            "seção não encontrada",
        ));
    };
    let path = parts.next().unwrap_or_default().to_owned();
    let company_id = Uuid::parse_str(company)
        .map_err(|_| AppError::forbidden_code(NO_ACCESS, "sem acesso a esta empresa"))?;
    let access = store::find_pair(ctx.pool(), person, company_id)
        .await?
        .ok_or_else(|| AppError::forbidden_code(NO_ACCESS, "sem acesso a esta empresa"))?;
    let section = sections::native(ctx)
        .into_iter()
        .find(|section| section.info().key == key)
        .ok_or_else(|| AppError::not_found_code(SECTION_NOT_FOUND, "seção não encontrada"))?;
    let entry = section_entries(ctx)
        .into_iter()
        .find(|entry| entry.native && entry.key == key)
        .ok_or_else(|| AppError::not_found_code(SECTION_NOT_FOUND, "seção não encontrada"))?;
    if !allowed(&entry, &access.role) {
        return Err(AppError::forbidden_code(
            NO_ACCESS,
            "seu papel nesta empresa não vê esta seção",
        ));
    }
    let query: BTreeMap<String, String> = request
        .query
        .as_deref()
        .map(|query| {
            query
                .split('&')
                .filter_map(|pair| pair.split_once('='))
                .map(|(name, value)| (name.to_owned(), value.replace('+', " ")))
                .collect()
        })
        .unwrap_or_default();
    let body = if request.body.is_empty() {
        Value::Null
    } else {
        serde_json::from_slice(&request.body)
            .map_err(|_| AppError::Validation("the body must be JSON".to_owned()))?
    };
    let reply = section
        .handle(
            ctx,
            PortalCall {
                customer_id,
                person_id: person,
                company_id,
                role: access.role,
                method: request.method.to_string(),
                path,
                query,
                body,
                ip: request.client.clone(),
            },
        )
        .await?;
    Ok(match reply {
        PortalReply::Json(value) => json_response(StatusCode::OK, value),
        PortalReply::File {
            content_type,
            file_name,
            bytes,
        } => {
            let mut response = (StatusCode::OK, bytes).into_response();
            let headers = response.headers_mut();
            if let Ok(value) = HeaderValue::from_str(&content_type) {
                headers.insert(header::CONTENT_TYPE, value);
            }
            let safe: String = file_name
                .chars()
                .filter(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_' | ' '))
                .collect();
            if let Ok(value) = HeaderValue::from_str(&format!("attachment; filename=\"{safe}\"")) {
                headers.insert(header::CONTENT_DISPOSITION, value);
            }
            headers.insert(
                header::CACHE_CONTROL,
                HeaderValue::from_static("private, no-store"),
            );
            response
        }
    })
}

pub(crate) struct PortalApi;

#[async_trait]
impl SiteApiHandler for PortalApi {
    async fn handle(
        &self,
        state: &AppState,
        request: SiteApiRequest,
    ) -> Result<Option<Response>, AppError> {
        if request.owner != KEY || !state.app.is_enabled(KEY) {
            return Ok(None);
        }
        let (customer_id, person) = person_of(request.customer.as_ref())?;
        let scope = service_scope(&customer_id);
        let ctx = Ctx::from_state(state, &scope).await?;
        let path = request.path.trim_matches('/').to_owned();
        if path == "me" && request.method == Method::GET {
            let customer = request.customer.clone().unwrap_or_else(|| SiteCustomer {
                id: customer_id.clone(),
                email: String::new(),
                name: String::new(),
                email_verified: false,
                person_id: None,
            });
            return Ok(Some(json_response(
                StatusCode::OK,
                me(&ctx, &customer, person).await?,
            )));
        }
        if let Some(rest) = path.strip_prefix("sections/") {
            return section_call(&ctx, &request, customer_id, person, rest)
                .await
                .map(Some);
        }
        Err(AppError::not_found_code(
            SECTION_NOT_FOUND,
            "rota não encontrada",
        ))
    }
}

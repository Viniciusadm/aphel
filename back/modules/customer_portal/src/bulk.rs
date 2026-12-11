use std::sync::Arc;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use utoipa::ToSchema;
use uuid::Uuid;

use crate::{KEY, MANAGE, service, store};
use aphel_kernel::Ctx;
use aphel_kernel::domain::UserId;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::WorkerEnv;
use aphel_sdk::platform::application::access::{AccessRepository, Authorizer, build_access_scope};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{Filter, FilterOperator, RecordQuery};
use aphel_sdk::platform::application::shared::{
    Actor, DomainEvent, EventPublisher, Job, JobContext, JobHandler, JobQueue,
};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::repositories::mysql_access::MySqlAccessRepository;

pub(crate) const BULK_JOB: &str = "customer_portal.bulk_access";
const COMPLETED: &str = "customer_portal.bulk_access_completed";
const INLINE_COMPANIES: usize = 10;
const MAX_COMPANIES: usize = 5_000;
const PAGE: u64 = 100;
const MAX_PEOPLE_PER_COMPANY: u64 = 100;
const INVALID: &str = "customer_portal_invalid_request";

#[derive(Debug, Clone, Deserialize, Serialize, ToSchema)]
pub(crate) struct BulkAccessRequest {
    #[serde(default)]
    pub(crate) company_ids: Vec<String>,
    #[serde(default)]
    pub(crate) all_companies: bool,
    #[schema(example = "admin")]
    pub(crate) role: String,
    #[serde(default)]
    pub(crate) invite: bool,
}

#[derive(Debug, Clone, Default, Serialize, ToSchema)]
pub(crate) struct BulkAccessSummary {
    pub(crate) queued: bool,
    pub(crate) companies: u64,
    pub(crate) granted: u64,
    pub(crate) invited: u64,
    pub(crate) already: u64,
    pub(crate) without_email: u64,
    pub(crate) failed: u64,
}

fn invalid(message: &str) -> AppError {
    AppError::validation_code(INVALID, message.to_owned())
}

fn parse_companies(request: &BulkAccessRequest) -> Result<Vec<Uuid>, AppError> {
    if request.all_companies {
        return Ok(Vec::new());
    }
    if request.company_ids.is_empty() {
        return Err(invalid("choose at least one company or all companies"));
    }
    if request.company_ids.len() > MAX_COMPANIES {
        return Err(invalid("too many companies in one request"));
    }
    let mut ids = request
        .company_ids
        .iter()
        .map(|raw| Uuid::parse_str(raw.trim()).map_err(|_| invalid("invalid company id")))
        .collect::<Result<Vec<_>, _>>()?;
    ids.sort();
    ids.dedup();
    Ok(ids)
}

pub(crate) async fn start(
    ctx: &Ctx<'_>,
    request: BulkAccessRequest,
) -> Result<BulkAccessSummary, AppError> {
    ctx.scope.require(&MANAGE)?;
    service::validate_role(ctx, &request.role)?;
    let companies = parse_companies(&request)?;
    if !request.all_companies && companies.len() <= INLINE_COMPANIES {
        return run(ctx, &companies, &request).await;
    }
    let user = ctx.scope.user_id().as_str().to_owned();
    let mut tx = ctx.begin().await?;
    ctx.jobs()
        .enqueue(
            &mut tx,
            Job::new(
                BULK_JOB,
                json!({ "requested_by": user, "request": request }),
            ),
        )
        .await?;
    tx.commit().await?;
    Ok(BulkAccessSummary {
        queued: true,
        ..Default::default()
    })
}

async fn all_companies(ctx: &Ctx<'_>) -> Result<Vec<Uuid>, AppError> {
    let mut ids = Vec::new();
    let mut offset = 0;
    loop {
        let page = aphel_sdk::record_context::list(
            ctx,
            aphel_sdk::organizations::RECORD_TYPE,
            RecordQuery {
                window: ListWindow {
                    offset,
                    limit: PAGE,
                },
                ..RecordQuery::default()
            },
        )
        .await?;
        let count = page.items.len() as u64;
        ids.extend(
            page.items
                .iter()
                .filter_map(|record| record.get("id").and_then(Value::as_str))
                .filter_map(|id| Uuid::parse_str(id).ok()),
        );
        offset += count;
        if count < PAGE || ids.len() >= MAX_COMPANIES {
            return Ok(ids);
        }
    }
}

async fn people_of(ctx: &Ctx<'_>, company: Uuid) -> Result<Vec<(Uuid, bool)>, AppError> {
    let page = aphel_sdk::record_context::list(
        ctx,
        aphel_sdk::people::RECORD_TYPE,
        RecordQuery {
            filter: Some(Filter::condition(
                "company_id",
                FilterOperator::Eq,
                json!(company.to_string()),
            )),
            window: ListWindow {
                offset: 0,
                limit: MAX_PEOPLE_PER_COMPANY,
            },
            ..RecordQuery::default()
        },
    )
    .await?;
    Ok(page
        .items
        .iter()
        .filter_map(|record| {
            let id = record
                .get("id")
                .and_then(Value::as_str)
                .and_then(|id| Uuid::parse_str(id).ok())?;
            let email = record
                .get("email")
                .and_then(Value::as_str)
                .is_some_and(|email| !email.trim().is_empty());
            Some((id, email))
        })
        .collect())
}

async fn run(
    ctx: &Ctx<'_>,
    companies: &[Uuid],
    request: &BulkAccessRequest,
) -> Result<BulkAccessSummary, AppError> {
    let companies = match request.all_companies {
        true => all_companies(ctx).await?,
        false => companies.to_vec(),
    };
    let mut summary = BulkAccessSummary {
        companies: companies.len() as u64,
        ..Default::default()
    };
    for company in companies {
        let people = match people_of(ctx, company).await {
            Ok(people) => people,
            Err(error) => {
                tracing::warn!(%error, %company, "could not list the people of a company");
                summary.failed += 1;
                continue;
            }
        };
        for (person, has_email) in people {
            if store::find_pair(ctx.pool(), person, company)
                .await?
                .is_some()
            {
                summary.already += 1;
                continue;
            }
            if !has_email {
                summary.without_email += 1;
                continue;
            }
            let row = match service::grant(ctx, person, company, &request.role, false, None).await
            {
                Ok(row) => row,
                Err(error) => {
                    tracing::warn!(%error, %person, %company, "could not grant customer area access");
                    summary.failed += 1;
                    continue;
                }
            };
            summary.granted += 1;
            if request.invite {
                match service::invite(ctx, row.id).await {
                    Ok(_) => summary.invited += 1,
                    Err(error) => {
                        tracing::warn!(%error, %person, "could not send the customer area invitation");
                        summary.failed += 1;
                    }
                }
            }
        }
    }
    Ok(summary)
}

pub(crate) struct BulkAccessHandler;

pub(crate) fn handler(_env: &WorkerEnv) -> Arc<dyn JobHandler> {
    Arc::new(BulkAccessHandler)
}

async fn scope_of(ctx: &Ctx<'_>, user: &str) -> Result<Option<AccessScope>, AppError> {
    let user = UserId::new(user.to_owned())?;
    let access = MySqlAccessRepository::new(ctx.pool().clone())
        .load_access(&user)
        .await?;
    Ok(access
        .map(|access| build_access_scope(user, access))
        .filter(|scope| scope.module_enabled(KEY)))
}

#[async_trait]
impl JobHandler for BulkAccessHandler {
    fn kind(&self) -> &str {
        BULK_JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let user = payload
            .get("requested_by")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_owned();
        let request: BulkAccessRequest = serde_json::from_value(
            payload.get("request").cloned().unwrap_or(Value::Null),
        )
        .map_err(|error| AppError::Internal(format!("bulk access payload: {error}")))?;
        let runtime = aphel_sdk::runtime()?;
        let system = AccessScope::system();
        let lookup = runtime.ctx(&system).await?;
        let Some(scope) = scope_of(&lookup, &user).await? else {
            tracing::warn!(user, "the user who asked for bulk access can no longer act");
            return Ok(());
        };
        let ctx = runtime.ctx(&scope).await?;
        ctx.scope.require(&MANAGE)?;
        let companies = parse_companies(&request)?;
        let summary = run(&ctx, &companies, &request).await?;
        let mut tx = ctx.begin().await?;
        ctx.events()
            .publish(
                &mut tx,
                DomainEvent::new(Actor::from_scope(ctx.scope), COMPLETED, ctx.now()).with_payload(
                    json!({ "requested_by": user, "role": request.role, "summary": summary }),
                ),
            )
            .await?;
        tx.commit().await?;
        Ok(())
    }
}

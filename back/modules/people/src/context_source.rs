use crate::http::ContactResponse;
use aphel_kernel::{Ctx, errors::AppError};
use aphel_sdk::platform::application::organization_admin::Listing;
use aphel_sdk::platform::application::query::RecordQuery;
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::record_context::RecordListSource;
use serde_json::Value;
pub(crate) struct ContextSource;
#[async_trait::async_trait]
impl RecordListSource for ContextSource {
    fn record_type(&self) -> &'static str {
        "people.person"
    }
    async fn list(&self, ctx: &Ctx<'_>, query: RecordQuery) -> Result<Listing<Value>, AppError> {
        let listing = crate::service::list(ctx, query).await?;
        let items: Vec<ContactResponse> = listing.items.into_iter().map(Into::into).collect();
        Ok(Listing {
            items: ctx
                .redacted_items(ctx.scope, &RecordType::from_static("people.person"), items)
                .await?,
            total: listing.total,
        })
    }
}

const LIMIT: u64 = 10;

pub(crate) struct AiCompanyPeople;

#[async_trait::async_trait]
impl aphel_sdk::ai::AiContextSource for AiCompanyPeople {
    fn key(&self) -> &'static str {
        "people.of_company"
    }

    fn applies_to(&self, record_type: &str) -> bool {
        record_type == aphel_contract_crm::keys::COMPANY
    }

    async fn sections(
        &self,
        ctx: &Ctx<'_>,
        request: &aphel_sdk::ai::AiContextRequest<'_>,
    ) -> Result<Vec<aphel_sdk::ai::AiContextSection>, AppError> {
        let query = RecordQuery {
            filter: Some(aphel_sdk::platform::application::query::Filter::condition(
                "company_id",
                aphel_sdk::platform::application::query::FilterOperator::Eq,
                serde_json::json!(request.record_id.to_string()),
            )),
            window: aphel_sdk::platform::application::organization_admin::ListWindow {
                offset: 0,
                limit: LIMIT,
            },
            ..RecordQuery::default()
        };
        let items = RecordListSource::list(&ContextSource, ctx, query)
            .await?
            .items;
        let mut people = Vec::new();
        let mut sources = Vec::new();
        for item in items {
            let projected: serde_json::Map<String, Value> = ["name", "job_title"]
                .iter()
                .filter_map(|key| {
                    item.get(*key)
                        .map(|value| ((*key).to_owned(), value.clone()))
                })
                .collect();
            sources.extend(aphel_sdk::ai::source_of(
                aphel_contract_crm::keys::CONTACT,
                &item,
            ));
            people.push(
                request
                    .policy
                    .clean(
                        ctx,
                        aphel_contract_crm::keys::CONTACT,
                        &Value::Object(projected),
                    )
                    .await,
            );
        }
        Ok(vec![
            aphel_sdk::ai::AiContextSection::new("people", Value::Array(people))
                .with_sources(sources),
        ])
    }
}

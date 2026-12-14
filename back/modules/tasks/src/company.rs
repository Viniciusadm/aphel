use std::collections::{BTreeSet, HashMap};

use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    ArchivedFilter, Filter, FilterOperator, RecordQuery, RecordQueryPorts,
};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use serde_json::Value;
use uuid::Uuid;

use crate::domain::{ActivityCompany, ActivityView};

const BATCH: usize = 1000;

fn company_column(record_type: &RecordType) -> Option<&'static str> {
    aphel_sdk::platform::modules::app()
        .record_types()
        .capabilities(record_type.as_str())?
        .related_records
        .iter()
        .find(|related| related.record_type == RecordType::COMPANY)
        .map(|related| related.column.as_str())
}

fn references(task: &ActivityView) -> Vec<&RecordRef> {
    task.record
        .iter()
        .chain(task.links.iter())
        .map(|linked| &linked.record)
        .collect()
}

async fn related_companies(
    ctx: &Ctx<'_>,
    record_type: &RecordType,
    column: &str,
    ids: &[Uuid],
) -> Result<HashMap<Uuid, Uuid>, AppError> {
    let mut companies = HashMap::new();
    for batch in ids.chunks(BATCH) {
        let listing = aphel_sdk::record_context::list(
            ctx,
            record_type.as_str(),
            RecordQuery {
                filter: Some(Filter::condition(
                    "id",
                    FilterOperator::In,
                    serde_json::json!(batch),
                )),
                archived: ArchivedFilter::Include,
                window: ListWindow {
                    offset: 0,
                    limit: batch.len() as u64,
                },
                ..Default::default()
            },
        )
        .await?;
        for item in listing.items {
            let id = item
                .get("id")
                .and_then(Value::as_str)
                .and_then(|id| Uuid::parse_str(id).ok());
            let company = item
                .get(column)
                .and_then(Value::as_str)
                .and_then(|id| Uuid::parse_str(id).ok());
            if let (Some(id), Some(company)) = (id, company) {
                companies.insert(id, company);
            }
        }
    }
    Ok(companies)
}

pub(crate) async fn hydrate_companies(
    ctx: &Ctx<'_>,
    tasks: &mut [ActivityView],
) -> Result<(), AppError> {
    let mut pending: HashMap<RecordType, BTreeSet<Uuid>> = HashMap::new();
    for task in tasks.iter() {
        let refs = references(task);
        if refs
            .iter()
            .any(|record| record.record_type == RecordType::COMPANY)
        {
            continue;
        }
        for record in refs {
            if company_column(&record.record_type).is_some() {
                pending
                    .entry(record.record_type.clone())
                    .or_default()
                    .insert(record.record_id);
            }
        }
    }
    let mut related: HashMap<(RecordType, Uuid), Uuid> = HashMap::new();
    for (record_type, ids) in pending {
        let Some(column) = company_column(&record_type) else {
            continue;
        };
        let ids: Vec<Uuid> = ids.into_iter().collect();
        for (id, company) in related_companies(ctx, &record_type, column, &ids).await? {
            related.insert((record_type.clone(), id), company);
        }
    }
    let chosen: Vec<Option<Uuid>> = tasks
        .iter()
        .map(|task| {
            let refs = references(task);
            refs.iter()
                .find(|record| record.record_type == RecordType::COMPANY)
                .map(|record| record.record_id)
                .or_else(|| {
                    refs.iter().find_map(|record| {
                        related
                            .get(&(record.record_type.clone(), record.record_id))
                            .copied()
                    })
                })
        })
        .collect();
    let ids: Vec<Uuid> = chosen
        .iter()
        .flatten()
        .copied()
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect();
    if ids.is_empty() {
        return Ok(());
    }
    let query = ctx.query();
    let mut labels = HashMap::new();
    for batch in ids.chunks(BATCH) {
        labels.extend(
            aphel_sdk::records::visible_record_labels(
                ctx.pool(),
                ctx.registry(),
                query.definitions(),
                ctx.scope,
                &RecordType::COMPANY,
                batch,
            )
            .await?,
        );
    }
    for (task, company) in tasks.iter_mut().zip(chosen) {
        task.company = company.and_then(|id| {
            labels.get(&id).map(|label| ActivityCompany {
                id,
                title: label.title.clone(),
                code: label.code.clone(),
            })
        });
    }
    Ok(())
}

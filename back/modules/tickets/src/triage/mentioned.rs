use std::sync::LazyLock;

use regex::Regex;
use serde_json::Value;

use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::party::directory::{PartyLookup, PartyQuery, find_parties};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{ArchivedFilter, RecordQuery};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::text::fold;

const CNPJ: &str = "cnpj";
const PAGE: u64 = 200;
const MAX_COMPANIES: u64 = 4_000;
const MIN_NAME_CHARS: usize = 10;

static CNPJS: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"\b\d{2}\.?\d{3}\.?\d{3}/?\d{4}-?\d{2}\b").expect("valid regex"));

fn words(text: &str) -> String {
    let plain: String = fold(text)
        .chars()
        .map(|character| {
            if character.is_alphanumeric() {
                character
            } else {
                ' '
            }
        })
        .collect();
    format!(
        " {} ",
        plain.split_whitespace().collect::<Vec<_>>().join(" ")
    )
}

async fn by_document(ctx: &Ctx<'_>, text: &str) -> Result<Option<String>, AppError> {
    let mut values: Vec<String> = CNPJS
        .find_iter(text)
        .map(|found| found.as_str().to_owned())
        .collect();
    values.sort();
    values.dedup();
    if values.is_empty() {
        return Ok(None);
    }
    let mut found: Vec<String> = find_parties(
        ctx,
        &PartyQuery::new(PartyLookup::Identifier {
            scheme: CNPJ.to_owned(),
            values,
        })
        .of_type(RecordType::COMPANY),
    )
    .await?
    .into_iter()
    .map(|found| found.record.record_id.to_string())
    .collect();
    found.sort();
    found.dedup();
    Ok(if found.len() == 1 { found.pop() } else { None })
}

async fn by_name(ctx: &Ctx<'_>, text: &str) -> Result<Option<String>, AppError> {
    let text = words(text);
    let mut found: Vec<(String, String)> = Vec::new();
    let mut offset = 0;
    while offset < MAX_COMPANIES {
        let page = ctx
            .list_records(
                RecordType::COMPANY.as_str(),
                RecordQuery {
                    archived: ArchivedFilter::Exclude,
                    window: ListWindow {
                        offset,
                        limit: PAGE,
                    },
                    ..RecordQuery::default()
                },
            )
            .await?;
        let count = page.items.len() as u64;
        for company in &page.items {
            let value = |key: &str| company.get(key).and_then(Value::as_str).unwrap_or_default();
            let name = words(value("name"));
            if name.trim().chars().count() >= MIN_NAME_CHARS && text.contains(&name) {
                found.push((name, value("id").to_owned()));
            }
        }
        if count < PAGE {
            break;
        }
        offset += PAGE;
    }
    let names: Vec<String> = found.iter().map(|(name, _)| name.clone()).collect();
    found.retain(|(name, _)| {
        !names
            .iter()
            .any(|other| other != name && other.contains(name.as_str()))
    });
    Ok(match found.as_slice() {
        [(_, id)] if !id.is_empty() => Some(id.clone()),
        _ => None,
    })
}

pub(crate) async fn company(ctx: &Ctx<'_>, text: &str) -> Result<Option<String>, AppError> {
    match by_document(ctx, text).await? {
        Some(company) => Ok(Some(company)),
        None => by_name(ctx, text).await,
    }
}

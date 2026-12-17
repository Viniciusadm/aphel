use std::sync::LazyLock;

use aphel_sdk::module::module_settings;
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

const LEGAL_WORDS: [&str; 10] = [
    "ltda", "me", "epp", "eireli", "mei", "sa", "s", "a", "ss", "limitada",
];
const MIN_SHORT_CHARS: usize = 4;
const CPF_DIGITS: usize = 11;

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Company {
    pub id: String,
    pub name: String,
    pub person: bool,
}

#[derive(Debug, Default)]
pub(crate) struct Choice {
    pub company: Option<String>,
    pub options: Vec<Company>,
}

fn core(name: &str) -> String {
    let name = words(name);
    let mut parts: Vec<&str> = name.split_whitespace().collect();
    while parts.len() > 1 && parts.last().is_some_and(|last| LEGAL_WORDS.contains(last)) {
        parts.pop();
    }
    format!(" {} ", parts.join(" "))
}

fn company(record: &Value) -> Option<Company> {
    let value = |key: &str| record.get(key).and_then(Value::as_str).unwrap_or_default();
    let (id, name) = (value("id"), value("name"));
    (!id.is_empty() && !name.trim().is_empty()).then(|| Company {
        id: id.to_owned(),
        name: name.to_owned(),
        person: value("tax_id").chars().filter(char::is_ascii_digit).count() == CPF_DIGITS,
    })
}

async fn load(ctx: &Ctx<'_>, id: uuid::Uuid) -> Result<Option<Company>, AppError> {
    Ok(ctx
        .load_record(RecordType::COMPANY.as_str(), id)
        .await?
        .as_ref()
        .and_then(company))
}

pub(crate) async fn load_all(ctx: &Ctx<'_>, ids: &[String]) -> Result<Vec<Company>, AppError> {
    let mut found = Vec::new();
    for id in ids.iter().filter_map(|id| uuid::Uuid::parse_str(id).ok()) {
        found.extend(load(ctx, id).await?);
    }
    Ok(found)
}

async fn by_document(ctx: &Ctx<'_>, text: &str) -> Result<Vec<Company>, AppError> {
    let mut values: Vec<String> = CNPJS
        .find_iter(text)
        .map(|found| found.as_str().to_owned())
        .collect();
    values.sort();
    values.dedup();
    let mut found = Vec::new();
    for value in values {
        let matches = find_parties(
            ctx,
            &PartyQuery::new(PartyLookup::Identifier {
                scheme: CNPJ.to_owned(),
                values: vec![value],
            })
            .of_type(RecordType::COMPANY),
        )
        .await?;
        if let [only] = matches.as_slice()
            && let Some(company) = load(ctx, only.record.record_id).await?
        {
            found.push(company);
        }
    }
    Ok(found)
}

async fn by_name(ctx: &Ctx<'_>, text: &str) -> Result<Vec<Company>, AppError> {
    let text = words(text);
    let mut found: Vec<(String, Company)> = Vec::new();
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
        for company in page.items.iter().filter_map(company) {
            let name = core(&company.name);
            if name.trim().chars().count() >= MIN_NAME_CHARS && text.contains(&name) {
                found.push((name, company));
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
            && names.iter().filter(|other| *other == name).count() == 1
    });
    Ok(found.into_iter().map(|(_, company)| company).collect())
}

fn by_short_name(own: &[Company], text: &str) -> Vec<Company> {
    let text = words(text);
    let short = |company: &Company| {
        core(&company.name)
            .split_whitespace()
            .next()
            .unwrap_or_default()
            .to_owned()
    };
    own.iter()
        .filter(|company| {
            let name = short(company);
            name.chars().count() >= MIN_SHORT_CHARS
                && own.iter().filter(|other| short(other) == name).count() == 1
                && text.contains(&format!(" {name} "))
        })
        .cloned()
        .collect()
}

pub(crate) async fn companies(ctx: &Ctx<'_>, text: &str) -> Result<Vec<Company>, AppError> {
    let mut found = by_document(ctx, text).await?;
    for company in by_name(ctx, text).await? {
        if !found.contains(&company) {
            found.push(company);
        }
    }
    let settings = module_settings(ctx.pool(), crate::KEY).await?;
    let office = settings
        .get(super::SETTING_OWN_COMPANY)
        .and_then(Value::as_str)
        .unwrap_or_default();
    found.retain(|company| company.id != office);
    Ok(found)
}

fn only_signs(company: &Company, text: &str, sender: &str) -> bool {
    let name = core(&company.name);
    if sender == name {
        return true;
    }
    company.person
        && text
            .lines()
            .map(words)
            .filter(|line| line.contains(&name))
            .all(|line| line == name)
}

pub(crate) async fn own_companies(
    ctx: &Ctx<'_>,
    contact: Option<&str>,
) -> Result<Vec<Company>, AppError> {
    let Some(contact) = contact.and_then(|id| uuid::Uuid::parse_str(id).ok()) else {
        return Ok(Vec::new());
    };
    let mut own = Vec::new();
    for id in aphel_sdk::party::companies_of(ctx, contact).await? {
        own.extend(load(ctx, id).await?);
    }
    Ok(own)
}

pub(crate) struct Source<'a> {
    pub contact: Option<&'a str>,
    pub subject: &'a str,
    pub message: &'a str,
    pub sender_name: &'a str,
    pub conversation_id: Option<uuid::Uuid>,
}

pub(crate) async fn choose(ctx: &Ctx<'_>, source: Source<'_>) -> Result<Choice, AppError> {
    let own = own_companies(ctx, source.contact).await?;
    let sender = words(source.sender_name);
    let reply = aphel_sdk::messaging::text::reply_part(source.message);
    let mut named: Vec<Company> = Vec::new();
    for text in [source.subject, reply.as_str()] {
        let mut hits = companies(ctx, text).await?;
        for company in by_short_name(&own, text) {
            if !hits.contains(&company) {
                hits.push(company);
            }
        }
        if text != source.subject && (hits.len() > 1 || !own.is_empty()) {
            hits.retain(|company| !only_signs(company, text, &sender));
        }
        if let [only] = hits.as_slice() {
            return Ok(Choice {
                company: Some(only.id.clone()),
                options: own,
            });
        }
        for company in hits {
            if !named.contains(&company) {
                named.push(company);
            }
        }
    }
    if !named.is_empty() {
        return Ok(Choice {
            company: None,
            options: named,
        });
    }
    if let Some(conversation) = source.conversation_id
        && let Some(company) = super::store::last_company(ctx.pool(), conversation).await?
    {
        return Ok(Choice {
            company: Some(company),
            options: own,
        });
    }
    Ok(Choice {
        company: match own.as_slice() {
            [only] => Some(only.id.clone()),
            _ => None,
        },
        options: own,
    })
}

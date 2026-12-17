use std::collections::BTreeSet;

use axum::Json;
use axum::extract::{Path, State};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use utoipa::ToSchema;
use utoipa_axum::router::OpenApiRouter;
use utoipa_axum::routes;
use uuid::Uuid;

use aphel_contract_crm::{CrmPermissions, CrmRecordTypes};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::ai::{AiTask, AiTier, truncate};
use aphel_sdk::party::directory::{
    CNPJ, PartyLookup, PartyQuery, find_parties, normalize_identifier,
};
use aphel_sdk::party::is_personal_email_domain;
use aphel_sdk::platform::api::dto::common::{Data, ErrorEnvelope};
use aphel_sdk::platform::api::error::ApiError;
use aphel_sdk::platform::api::extractors::{AuthContext, JsonBody};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{
    Filter, FilterOperator, RecordQuery, RecordQueryEngine,
};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::domain::access::{AccessScope, Permission, RecordScope};
use aphel_sdk::records::creation_reserved_by;
use aphel_sdk::tickets::{INBOUND, TICKET, TRIAGE, UPDATE};

use crate::conversation::{
    self, ConversationInput, KIND_PROPOSAL, KIND_QUESTION, Turn, optional, string_list, text,
};
use crate::triage::{self, STATUS_AWAITING_CONTACT};

pub(crate) const TAG: &str = "tickets";
pub(crate) const TASK: &str = "tickets.identify";

pub(crate) const AI_TASK: AiTask = AiTask::new(
    TASK,
    AiTier::Strong,
    "Identificar contato e empresa de um pedido",
    "Identify the contact and company of a request",
);
const ACTOR: &str = "ai_identify";
const TICKET_NOT_FOUND: &str = "ticket_not_found";
const INBOUND_NOT_FOUND: &str = "ticket_inbound_not_found";
const INVALID: &str = "ticket_identify_invalid";
const MODE_EXISTING: &str = "existing";
const MODE_NEW: &str = "new";
const MODE_NONE: &str = "none";
const MODES: [&str; 3] = [MODE_EXISTING, MODE_NEW, MODE_NONE];
const MAX_TEXT_CHARS: usize = 4_000;
const MAX_ANSWERS: usize = 4;
const MAX_TOKENS: u32 = 1_500;
const SEARCH_LIMIT: u64 = 3;
const ASKED_SEARCH_LIMIT: u64 = 5;
const MAX_CANDIDATES: usize = 15;
const MAX_SEARCH_TERMS: usize = 5;
const SEARCH_ROUNDS: usize = 2;
const SHORT_ANSWER_WORDS: usize = 4;
const CNPJ_DIGITS: usize = 14;
const MAX_OTHER_COMPANIES: usize = 8;

const SYSTEM: &str = "You help a person at a service team find out who sent a request and which company they speak for, so the request can be filed under the right customer. You receive the message, the sender's address or phone number, the name they used, the contact already linked when there is one, and candidates: contacts and companies already registered that may match, found by address, phone, email domain, company tax id (CNPJ) or name. Talk to the person in the organization's language, in short, plain sentences, never with technical words such as field, record, id, JSON or prompt.

Your goal is a proposal with one contact and the one company the request is about.

How to talk:
- Ask one question per turn, at most one or two sentences, and offer 2 to 4 short answers in options when the answer is a choice, such as the names of the likely companies, plus an option meaning the sender is a private person with no company. The person can always type something else.
- Never ask what the signature, the email domain, the message or the candidates already make clear. When one candidate clearly matches, propose it right away.
- Candidates are only a first search. Whenever the message, its signature or the person names a company, a trade name, a CNPJ, an email domain or a person that is not among the candidates, put the shortest distinctive form of each in search (the name itself, a word or two, never a sentence) and the system searches the registered contacts and companies and asks you again with what it found. already_searched lists what was searched in this turn; never repeat those. Only say a company is not registered after searching for it, and then offer to try another name.
- Ask at most three questions. Send a proposal as soon as you know who it is, or when the person asks you to finish. When the person asks for changes to a proposal, send a new complete proposal.

Proposal rules:
- contact.existing_id: the id of a candidate contact when the sender is that person; otherwise empty and fill first_name, last_name, email and phone with what the message and the person said. Use the sender's address or phone number as the contact's email or phone.
- company.mode: existing (a candidate company, its id in company.existing_id), new (fill name and, only when known, domain, cnpj and phone) or none (a private person or the company is unknown).
- One person may speak for several companies. Propose the company this request is about, even when the contact is registered in another one: the contact keeps the companies they already have and gains this one. When the message does not say which company it is about, propose the one the contact already has, or ask when there are several.
- other_company_ids: ids of other candidate companies this same message also makes requests for, or that the person says the contact also speaks for. Leave it empty otherwise.
- When new_companies_allowed is false, companies come from another system: never use company.mode new; pick a candidate company or none. When new_contacts_allowed is false, always pick a candidate contact.
- company.domain only for a company's own email or website domain, never for webmail such as gmail.com or hotmail.com.
- Never invent a name, CNPJ, phone number or address. Leave a value empty when you do not know it.
- message: for a question, the question; for a proposal, one or two sentences saying who the contact and the company will be and that the person can ask for changes.";

fn invalid(field: &str, message: &str) -> AppError {
    AppError::invalid_fields_code(
        INVALID,
        "invalid contact identification",
        vec![FieldViolation::new(field, message)],
    )
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct ContactDraft {
    #[serde(default)]
    existing_id: String,
    #[serde(default)]
    existing_name: String,
    #[serde(default)]
    first_name: String,
    #[serde(default)]
    last_name: String,
    #[serde(default)]
    email: String,
    #[serde(default)]
    phone: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct CompanyDraft {
    #[serde(default)]
    mode: String,
    #[serde(default)]
    existing_id: String,
    #[serde(default)]
    existing_name: String,
    #[serde(default)]
    name: String,
    #[serde(default)]
    domain: String,
    #[serde(default)]
    cnpj: String,
    #[serde(default)]
    phone: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct IdentifyProposal {
    #[serde(default)]
    contact: ContactDraft,
    #[serde(default)]
    company: CompanyDraft,
    #[serde(default)]
    other_companies: Vec<CompanyRef>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, ToSchema)]
pub(crate) struct CompanyRef {
    id: String,
    #[serde(default)]
    name: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct IdentifyReply {
    kind: String,
    message: String,
    options: Vec<String>,
    proposal: Option<IdentifyProposal>,
    companies: bool,
}

#[derive(Debug, Serialize, ToSchema)]
pub(crate) struct IdentifyResult {
    contact_id: String,
    contact_created: bool,
    company_id: Option<String>,
    company_created: bool,
    ticket_id: Option<String>,
}

pub(crate) fn router() -> OpenApiRouter<AppState> {
    OpenApiRouter::new()
        .routes(routes!(converse_inbound))
        .routes(routes!(apply_inbound))
        .routes(routes!(converse_ticket))
        .routes(routes!(apply_ticket))
}

fn schema() -> Value {
    json!({
        "type": "object",
        "properties": {
            "kind": { "type": "string", "enum": [KIND_QUESTION, KIND_PROPOSAL] },
            "message": { "type": "string" },
            "options": string_list(),
            "search": string_list(),
            "contact": {
                "type": "object",
                "properties": {
                    "existing_id": { "type": "string" },
                    "first_name": { "type": "string" },
                    "last_name": { "type": "string" },
                    "email": { "type": "string" },
                    "phone": { "type": "string" }
                },
                "required": ["existing_id", "first_name", "last_name", "email", "phone"],
                "additionalProperties": false
            },
            "company": {
                "type": "object",
                "properties": {
                    "mode": { "type": "string", "enum": MODES },
                    "existing_id": { "type": "string" },
                    "name": { "type": "string" },
                    "domain": { "type": "string" },
                    "cnpj": { "type": "string" },
                    "phone": { "type": "string" }
                },
                "required": ["mode", "existing_id", "name", "domain", "cnpj", "phone"],
                "additionalProperties": false
            },
            "other_company_ids": string_list()
        },
        "required": ["kind", "message", "options", "search", "contact", "company", "other_company_ids"],
        "additionalProperties": false
    })
}

struct Subject {
    about_type: &'static str,
    id: Uuid,
    subject: String,
    message: String,
    sender: String,
    sender_name: String,
    contact: Option<Value>,
}

fn record_id(id: &str, code: &'static str) -> Result<Uuid, AppError> {
    Uuid::parse_str(id).map_err(|_| AppError::not_found_code(code, "record not found"))
}

async fn load(
    ctx: &Ctx<'_>,
    record_type: &str,
    id: Uuid,
    code: &'static str,
) -> Result<Value, AppError> {
    ctx.load_record(record_type, id)
        .await?
        .ok_or_else(|| AppError::not_found_code(code, "record not found"))
}

async fn record_of(
    ctx: &Ctx<'_>,
    record_type: RecordType,
    id: &str,
) -> Result<Option<Value>, AppError> {
    let Ok(id) = Uuid::parse_str(id.trim()) else {
        return Ok(None);
    };
    if ctx.registry().require(record_type.as_str()).is_err() {
        return Ok(None);
    }
    ctx.load_record(record_type.as_str(), id).await
}

fn companies_enabled(ctx: &Ctx<'_>) -> bool {
    ctx.registry().require(RecordType::COMPANY.as_str()).is_ok()
}

struct Creation {
    companies: bool,
    companies_kept_by: Option<String>,
    contacts_kept_by: Option<String>,
}

impl Creation {
    async fn of(ctx: &Ctx<'_>) -> Result<Self, AppError> {
        let companies = companies_enabled(ctx);
        Ok(Self {
            companies,
            companies_kept_by: if companies {
                creation_reserved_by(ctx, RecordType::COMPANY.as_str()).await?
            } else {
                None
            },
            contacts_kept_by: creation_reserved_by(ctx, RecordType::CONTACT.as_str()).await?,
        })
    }

    fn new_companies(&self) -> bool {
        self.companies && self.companies_kept_by.is_none()
    }
}

fn contact_name(contact: &Value) -> String {
    format!(
        "{} {}",
        text(contact, "first_name"),
        text(contact, "last_name")
    )
    .trim()
    .to_owned()
}

fn contact_address(contact: &Value) -> String {
    ["email", "mobile", "phone"]
        .iter()
        .map(|key| text(contact, key))
        .find(|value| !value.is_empty())
        .unwrap_or_default()
}

async fn inbound_subject(ctx: &Ctx<'_>, id: Uuid) -> Result<(Subject, Value), AppError> {
    let record = load(ctx, INBOUND, id, INBOUND_NOT_FOUND).await?;
    let conversation_id = Uuid::parse_str(&text(&record, "conversation_id")).ok();
    let message = triage::split::full_text(ctx, conversation_id, &text(&record, "excerpt")).await;
    let contact = record_of(ctx, RecordType::CONTACT, &text(&record, "contact_id")).await?;
    Ok((
        Subject {
            about_type: INBOUND,
            id,
            subject: text(&record, "subject"),
            message,
            sender: text(&record, "sender"),
            sender_name: text(&record, "sender_name"),
            contact,
        },
        record,
    ))
}

async fn ticket_subject(ctx: &Ctx<'_>, id: Uuid) -> Result<(Subject, Value), AppError> {
    let record = load(ctx, TICKET, id, TICKET_NOT_FOUND).await?;
    let contact = record_of(ctx, RecordType::CONTACT, &text(&record, "requester_id")).await?;
    let (sender, sender_name) = contact
        .as_ref()
        .map(|contact| (contact_address(contact), contact_name(contact)))
        .unwrap_or_default();
    Ok((
        Subject {
            about_type: TICKET,
            id,
            subject: text(&record, "subject"),
            message: text(&record, "description"),
            sender,
            sender_name,
            contact,
        },
        record,
    ))
}

fn email_domain(sender: &str) -> Option<String> {
    let (_, domain) = sender.trim().rsplit_once('@')?;
    let domain = domain.trim().to_lowercase();
    (domain.contains('.') && !is_personal_email_domain(&domain)).then_some(domain)
}

fn cnpjs(message: &str) -> Vec<String> {
    let mut found = BTreeSet::new();
    let mut digits = String::new();
    for character in message.chars().chain(std::iter::once(' ')) {
        if character.is_ascii_digit() {
            digits.push(character);
        } else if matches!(character, '.' | '/' | '-') && !digits.is_empty() {
            continue;
        } else {
            if digits.len() == CNPJ_DIGITS
                && let Some(cnpj) = normalize_identifier(CNPJ, &digits)
            {
                found.insert(cnpj);
            }
            digits.clear();
        }
    }
    found.into_iter().collect()
}

#[derive(Default)]
struct Candidates {
    contacts: Vec<Uuid>,
    companies: Vec<Uuid>,
}

impl Candidates {
    fn add(list: &mut Vec<Uuid>, id: Uuid) {
        if !list.contains(&id) && list.len() < MAX_CANDIDATES {
            list.push(id);
        }
    }
}

async fn search(
    ctx: &Ctx<'_>,
    record_type: RecordType,
    filter: Option<Filter>,
    term: Option<&str>,
    limit: u64,
) -> Result<Vec<Uuid>, AppError> {
    if ctx.registry().require(record_type.as_str()).is_err() {
        return Ok(Vec::new());
    }
    let query = ctx.query();
    Ok(RecordQueryEngine::new(&query)
        .query(
            ctx.scope,
            record_type.as_str(),
            RecordQuery {
                filter,
                search: term.map(str::to_owned),
                window: ListWindow { offset: 0, limit },
                ..RecordQuery::default()
            },
        )
        .await?
        .items)
}

async fn party_matches(
    ctx: &Ctx<'_>,
    lookup: PartyLookup,
    record_type: RecordType,
) -> Result<Vec<Uuid>, AppError> {
    Ok(
        find_parties(ctx, &PartyQuery::new(lookup).of_type(record_type))
            .await?
            .into_iter()
            .map(|found| found.record.record_id)
            .collect(),
    )
}

async fn candidates(
    ctx: &Ctx<'_>,
    subject: &Subject,
    answers: &[String],
) -> Result<Candidates, AppError> {
    let mut found = Candidates::default();
    let companies = companies_enabled(ctx);
    if let Some(contact) = &subject.contact
        && let Ok(id) = Uuid::parse_str(&text(contact, "id"))
    {
        Candidates::add(&mut found.contacts, id);
    }
    let sender = subject.sender.trim();
    if !sender.is_empty() {
        let lookup = if sender.contains('@') {
            PartyLookup::Email(vec![sender.to_owned()])
        } else {
            PartyLookup::Phone(vec![sender.to_owned()])
        };
        for id in party_matches(ctx, lookup.clone(), RecordType::CONTACT).await? {
            Candidates::add(&mut found.contacts, id);
        }
        if companies {
            for id in party_matches(ctx, lookup, RecordType::COMPANY).await? {
                Candidates::add(&mut found.companies, id);
            }
        }
    }
    if companies {
        if let Some(domain) = email_domain(sender) {
            let filter = Filter::condition("domain", FilterOperator::Eq, json!(domain));
            for id in search(ctx, RecordType::COMPANY, Some(filter), None, SEARCH_LIMIT).await? {
                Candidates::add(&mut found.companies, id);
            }
        }
        let cnpjs = cnpjs(&format!("{}\n{}", subject.message, answers.join("\n")));
        if !cnpjs.is_empty() {
            let lookup = PartyLookup::Identifier {
                scheme: CNPJ.to_owned(),
                values: cnpjs,
            };
            for id in party_matches(ctx, lookup, RecordType::COMPANY).await? {
                Candidates::add(&mut found.companies, id);
            }
        }
    }
    if companies {
        let written = format!("{}\n{}", subject.subject, subject.message);
        for company in triage::mentioned::companies(ctx, &written).await? {
            if let Ok(id) = Uuid::parse_str(&company.id) {
                Candidates::add(&mut found.companies, id);
            }
        }
    }
    let mut terms: Vec<String> = Vec::new();
    if !subject.sender_name.is_empty() {
        terms.push(subject.sender_name.clone());
    }
    if let Some(label) = email_domain(sender).as_deref().and_then(domain_label) {
        terms.push(label);
    }
    terms.extend(
        answers
            .iter()
            .filter(|answer| answer.split_whitespace().count() <= SHORT_ANSWER_WORDS)
            .cloned(),
    );
    look_up(ctx, &mut found, &terms, SEARCH_LIMIT).await?;
    Ok(found)
}

fn domain_label(domain: &str) -> Option<String> {
    let label = domain.split('.').next()?.trim();
    (label.chars().count() >= 3).then(|| label.to_owned())
}

fn search_term(term: &str) -> Option<String> {
    let term: String = term
        .trim()
        .trim_matches(|character: char| !character.is_alphanumeric())
        .chars()
        .take(80)
        .collect();
    (term.chars().count() >= 3).then_some(term)
}

async fn look_up(
    ctx: &Ctx<'_>,
    found: &mut Candidates,
    terms: &[String],
    limit: u64,
) -> Result<(), AppError> {
    let companies = companies_enabled(ctx);
    for term in terms.iter().filter_map(|term| search_term(term)) {
        let cnpjs = cnpjs(&term);
        if companies && !cnpjs.is_empty() {
            let lookup = PartyLookup::Identifier {
                scheme: CNPJ.to_owned(),
                values: cnpjs,
            };
            for id in party_matches(ctx, lookup, RecordType::COMPANY).await? {
                Candidates::add(&mut found.companies, id);
            }
            continue;
        }
        for id in search(ctx, RecordType::CONTACT, None, Some(&term), limit).await? {
            Candidates::add(&mut found.contacts, id);
        }
        if companies {
            for id in search(ctx, RecordType::COMPANY, None, Some(&term), limit).await? {
                Candidates::add(&mut found.companies, id);
            }
            if term.contains('.')
                && let Some(domain) = aphel_sdk::platform::records::normalize_domain(&term)
            {
                let filter = Filter::condition("domain", FilterOperator::Eq, json!(domain));
                for id in search(ctx, RecordType::COMPANY, Some(filter), None, limit).await? {
                    Candidates::add(&mut found.companies, id);
                }
            }
        }
    }
    Ok(())
}

async fn company_summary(ctx: &Ctx<'_>, id: &str) -> Result<Option<Value>, AppError> {
    Ok(record_of(ctx, RecordType::COMPANY, id)
        .await?
        .map(|company| {
            json!({
                "id": text(&company, "id"),
                "name": text(&company, "name"),
                "domain": text(&company, "domain"),
                "cnpj": text(&company, "tax_id"),
                "email": text(&company, "email"),
                "phone": text(&company, "phone"),
            })
        }))
}

async fn contact_summary(ctx: &Ctx<'_>, contact: &Value) -> Result<Value, AppError> {
    let phones: Vec<String> = [text(contact, "mobile"), text(contact, "phone")]
        .into_iter()
        .filter(|phone| !phone.is_empty())
        .collect();
    Ok(json!({
        "id": text(contact, "id"),
        "name": contact_name(contact),
        "email": text(contact, "email"),
        "phone": phones,
        "company": company_summary(ctx, &text(contact, "company_id")).await?,
    }))
}

async fn context(
    ctx: &Ctx<'_>,
    subject: &Subject,
    found: &Candidates,
    creation: &Creation,
    searched: &[String],
) -> Result<Value, AppError> {
    let mut contacts = Vec::new();
    for id in &found.contacts {
        if let Some(contact) = ctx.load_record(RecordType::CONTACT.as_str(), *id).await? {
            contacts.push(contact_summary(ctx, &contact).await?);
        }
    }
    let mut companies = Vec::new();
    for id in &found.companies {
        if let Some(company) = company_summary(ctx, &id.to_string()).await? {
            companies.push(company);
        }
    }
    let current = match &subject.contact {
        Some(contact) => Some(contact_summary(ctx, contact).await?),
        None => None,
    };
    Ok(json!({
        "language": ctx.organization_locale().await?,
        "message": {
            "subject": subject.subject,
            "text": truncate(&subject.message, MAX_TEXT_CHARS),
            "sender": subject.sender,
            "sender_name": subject.sender_name,
        },
        "current_contact": current,
        "candidate_contacts": contacts,
        "candidate_companies": companies,
        "already_searched": searched,
        "companies_available": creation.companies,
        "new_companies_allowed": creation.new_companies(),
        "new_contacts_allowed": creation.contacts_kept_by.is_none(),
    }))
}

fn digits(value: &str) -> String {
    value.chars().filter(char::is_ascii_digit).collect()
}

async fn proposal_of(
    ctx: &Ctx<'_>,
    output: &Value,
    subject: &Subject,
    creation: &Creation,
) -> Result<IdentifyProposal, AppError> {
    let mut proposal = IdentifyProposal {
        contact: serde_json::from_value(output.get("contact").cloned().unwrap_or_default())
            .unwrap_or_default(),
        company: serde_json::from_value(output.get("company").cloned().unwrap_or_default())
            .unwrap_or_default(),
        other_companies: output
            .get("other_company_ids")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(Value::as_str)
            .map(|id| CompanyRef {
                id: id.to_owned(),
                name: String::new(),
            })
            .collect(),
    };
    normalize(ctx, &mut proposal, subject, creation).await?;
    settle_others(ctx, &mut proposal, creation).await?;
    Ok(proposal)
}

async fn settle_others(
    ctx: &Ctx<'_>,
    proposal: &mut IdentifyProposal,
    creation: &Creation,
) -> Result<(), AppError> {
    let asked = std::mem::take(&mut proposal.other_companies);
    if !creation.companies || proposal.company.mode == MODE_NONE {
        return Ok(());
    }
    for other in asked.into_iter().take(MAX_OTHER_COMPANIES) {
        let Some(found) = record_of(ctx, RecordType::COMPANY, &other.id).await? else {
            continue;
        };
        let id = text(&found, "id");
        if id != proposal.company.existing_id
            && !proposal.other_companies.iter().any(|known| known.id == id)
        {
            proposal.other_companies.push(CompanyRef {
                id,
                name: text(&found, "name"),
            });
        }
    }
    Ok(())
}

async fn normalize(
    ctx: &Ctx<'_>,
    proposal: &mut IdentifyProposal,
    subject: &Subject,
    creation: &Creation,
) -> Result<Option<Value>, AppError> {
    let contact = &mut proposal.contact;
    let existing = record_of(ctx, RecordType::CONTACT, &contact.existing_id).await?;
    match &existing {
        Some(found) => {
            contact.existing_id = text(found, "id");
            contact.existing_name = contact_name(found);
        }
        None => {
            contact.existing_id.clear();
            contact.existing_name.clear();
            let sender = subject.sender.trim();
            if sender.contains('@') && contact.email.trim().is_empty() {
                contact.email = sender.to_lowercase();
            } else if !sender.is_empty() && !sender.contains('@') && contact.phone.trim().is_empty()
            {
                contact.phone = sender.to_owned();
            }
            if contact.first_name.trim().is_empty() {
                let mut names = subject.sender_name.split_whitespace();
                contact.first_name = names.next().unwrap_or_default().to_owned();
                if contact.last_name.trim().is_empty() {
                    contact.last_name = names.collect::<Vec<_>>().join(" ");
                }
            }
        }
    }
    let company = &mut proposal.company;
    if !creation.companies {
        *company = CompanyDraft {
            mode: MODE_NONE.to_owned(),
            ..CompanyDraft::default()
        };
        return Ok(existing);
    }
    let current = existing
        .as_ref()
        .map(|found| text(found, "company_id"))
        .filter(|id| !id.is_empty());
    if company.mode != MODE_NEW
        && company.existing_id.trim().is_empty()
        && let Some(current) = &current
    {
        company.mode = MODE_EXISTING.to_owned();
        company.existing_id = current.clone();
    }
    if company.mode == MODE_EXISTING || !company.existing_id.trim().is_empty() {
        match record_of(ctx, RecordType::COMPANY, &company.existing_id).await? {
            Some(found) => {
                *company = CompanyDraft {
                    mode: MODE_EXISTING.to_owned(),
                    existing_id: text(&found, "id"),
                    existing_name: text(&found, "name"),
                    ..CompanyDraft::default()
                };
                return Ok(existing);
            }
            None => {
                company.existing_id.clear();
                company.existing_name.clear();
                company.mode = if company.name.trim().is_empty() {
                    MODE_NONE
                } else {
                    MODE_NEW
                }
                .to_owned();
            }
        }
    }
    if company.mode == MODE_NEW && !company.name.trim().is_empty() && creation.new_companies() {
        company.cnpj = normalize_identifier(CNPJ, &company.cnpj)
            .filter(|cnpj| digits(cnpj).len() == CNPJ_DIGITS)
            .unwrap_or_default();
        company.domain = aphel_sdk::platform::records::normalize_domain(&company.domain)
            .filter(|domain| !is_personal_email_domain(domain))
            .unwrap_or_default();
    } else {
        *company = CompanyDraft {
            mode: MODE_NONE.to_owned(),
            ..CompanyDraft::default()
        };
    }
    Ok(existing)
}

async fn converse(
    state: &AppState,
    tenant: &AuthContext,
    about: &'static str,
    id: &str,
    lines: &[conversation::ConversationLine],
) -> Result<IdentifyReply, AppError> {
    let ctx = Ctx::from_state(state, &tenant.scope).await?;
    ctx.scope
        .require(&Permission::from_static(if about == INBOUND {
            TRIAGE
        } else {
            UPDATE
        }))?;
    let behalf = on_behalf(&ctx);
    let elevated = Ctx::from_state(state, &behalf).await?;
    let subject = if about == INBOUND {
        let (subject, record) =
            inbound_subject(&elevated, record_id(id, INBOUND_NOT_FOUND)?).await?;
        awaiting(&record)?;
        subject
    } else {
        ticket_subject(&elevated, record_id(id, TICKET_NOT_FOUND)?)
            .await?
            .0
    };
    let answers = conversation::answers(lines);
    let creation = Creation::of(&elevated).await?;
    let mut found = candidates(&elevated, &subject, &answers).await?;
    let mut searched: Vec<String> = Vec::new();
    let mut round = 0;
    let output = loop {
        round += 1;
        let context = context(&elevated, &subject, &found, &creation, &searched).await?;
        let output = conversation::ask(
            &ctx,
            Turn {
                task: TASK,
                about_type: subject.about_type,
                about_id: subject.id.to_string(),
                system: SYSTEM,
                schema_name: "identify",
                schema: schema(),
                max_tokens: MAX_TOKENS,
                max_answers: MAX_ANSWERS,
                lines,
            },
            context,
        )
        .await?;
        let asked = asked_terms(&output, &searched);
        if asked.is_empty() || round >= SEARCH_ROUNDS {
            break output;
        }
        look_up(&elevated, &mut found, &asked, ASKED_SEARCH_LIMIT).await?;
        searched.extend(asked);
    };
    let kind = conversation::kind(&output);
    let proposal = if kind == KIND_PROPOSAL {
        Some(proposal_of(&elevated, &output, &subject, &creation).await?)
    } else {
        None
    };
    Ok(IdentifyReply {
        kind: kind.to_owned(),
        message: text(&output, "message"),
        options: conversation::options(&output),
        proposal,
        companies: creation.companies,
    })
}

fn asked_terms(output: &Value, searched: &[String]) -> Vec<String> {
    let mut terms: Vec<String> = Vec::new();
    for term in output
        .get("search")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .filter_map(search_term)
    {
        let known = |other: &String| other.eq_ignore_ascii_case(&term);
        if !searched.iter().any(known) && !terms.iter().any(known) {
            terms.push(term);
        }
    }
    terms.truncate(MAX_SEARCH_TERMS);
    terms
}

fn awaiting(record: &Value) -> Result<(), AppError> {
    if text(record, "status") != STATUS_AWAITING_CONTACT {
        return Err(invalid(
            "status",
            "the message is not waiting for a contact",
        ));
    }
    Ok(())
}

fn on_behalf(ctx: &Ctx<'_>) -> AccessScope {
    let scope = ctx.scope;
    let mut permissions = scope.permissions().clone();
    for permission in [
        Permission::CONTACTS_READ,
        Permission::CONTACTS_CREATE,
        Permission::CONTACTS_UPDATE,
        Permission::COMPANIES_READ,
        Permission::COMPANIES_CREATE,
    ] {
        permissions.grant(permission, RecordScope::Organization);
    }
    AccessScope::new(
        scope.user_id().clone(),
        scope.role_key().clone(),
        scope.team_ids().to_vec(),
        permissions,
    )
    .with_enabled_modules(scope.enabled_modules().to_vec())
    .acting_as(ACTOR, scope.user_id().as_str().to_owned())
}

struct Saved {
    contact_id: Uuid,
    contact_created: bool,
    company_id: Option<Uuid>,
    company_created: bool,
    others: Vec<Uuid>,
}

async fn save(
    elevated: &Ctx<'_>,
    owner: &str,
    mut proposal: IdentifyProposal,
    subject: &Subject,
) -> Result<Saved, AppError> {
    let creation = Creation::of(elevated).await?;
    let existing = normalize(elevated, &mut proposal, subject, &creation).await?;
    settle_others(elevated, &mut proposal, &creation).await?;
    let others: Vec<Uuid> = proposal
        .other_companies
        .iter()
        .filter_map(|other| Uuid::parse_str(&other.id).ok())
        .collect();
    let contact = &proposal.contact;
    let company = &proposal.company;
    if existing.is_none()
        && let Some(owner) = &creation.contacts_kept_by
    {
        return Err(invalid(
            "contact.existing_id",
            &format!("contacts come from {owner}; pick a contact already on file"),
        ));
    }
    if existing.is_none()
        && contact.first_name.trim().is_empty()
        && contact.email.trim().is_empty()
        && contact.phone.trim().is_empty()
    {
        return Err(invalid("contact.first_name", "give the contact a name"));
    }
    let mut tx = elevated.begin().await?;
    let mut pending = Vec::new();
    let (company_id, company_created) = match company.mode.as_str() {
        MODE_EXISTING => (Uuid::parse_str(&company.existing_id).ok(), false),
        MODE_NEW => {
            let commit = elevated
                .create_record_in_tx(
                    &mut tx,
                    RecordType::COMPANY.as_str(),
                    json!({
                        "name": company.name.trim(),
                        "domain": optional(&company.domain),
                        "tax_id": optional(&company.cnpj),
                        "phone": optional(&company.phone),
                        "owner_id": owner,
                    }),
                )
                .await?;
            let id = commit.record.record_id;
            pending.push(commit);
            (Some(id), true)
        }
        _ => (None, false),
    };
    let (contact_id, contact_created) = match &existing {
        Some(found) => {
            let id = Uuid::parse_str(&text(found, "id"))
                .map_err(|_| invalid("contact.existing_id", "unknown contact"))?;
            if let Some(company_id) = company_id
                && text(found, "company_id").is_empty()
                && let Some(commit) = elevated
                    .update_record_in_tx(
                        &mut tx,
                        RecordType::CONTACT.as_str(),
                        id,
                        json!({ "company_id": company_id.to_string() }),
                    )
                    .await?
            {
                pending.push(commit);
            }
            (id, false)
        }
        None => {
            let commit = elevated
                .create_record_in_tx(
                    &mut tx,
                    RecordType::CONTACT.as_str(),
                    json!({
                        "first_name": optional(&contact.first_name),
                        "last_name": optional(&contact.last_name),
                        "email": optional(&contact.email),
                        "phone": optional(&contact.phone),
                        "company_id": company_id.map(|id| id.to_string()),
                        "owner_id": owner,
                    }),
                )
                .await?;
            let id = commit.record.record_id;
            pending.push(commit);
            (id, true)
        }
    };
    tx.commit().await.map_err(AppError::from)?;
    for commit in pending {
        commit.committed(elevated).await;
    }
    if let (Some(company), Some(people)) = (company_id, aphel_sdk::people::companies()) {
        people.link(elevated, contact_id, company).await?;
        for other in &others {
            people.link(elevated, contact_id, *other).await?;
        }
    }
    Ok(Saved {
        contact_id,
        contact_created,
        company_id,
        company_created,
        others,
    })
}

fn result(saved: &Saved, ticket_id: Option<String>) -> IdentifyResult {
    IdentifyResult {
        contact_id: saved.contact_id.to_string(),
        contact_created: saved.contact_created,
        company_id: saved.company_id.map(|id| id.to_string()),
        company_created: saved.company_created,
        ticket_id,
    }
}

#[utoipa::path(post, path = "/tickets/triage/{id}/identify", tag = TAG, operation_id = "tickets_triage_identify",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Received message id")),
    request_body = ConversationInput,
    description = "One turn of the conversation that finds out who sent a request waiting for a contact and which company they speak for (permission `tickets.triage`). Send the lines so far (`assistant` and `user`); the answer is the next question, with suggested answers, or a proposal of the contact and company to use or create. Nothing is saved.",
    responses(
        (status = 200, description = "The next question or the proposal", body = Data<IdentifyReply>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown received message (`ticket_inbound_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The message is not waiting for a contact (`ticket_identify_invalid`)", body = ErrorEnvelope),
        (status = 503, description = "The AI is not configured (`ai_unavailable`)", body = ErrorEnvelope),
    ))]
async fn converse_inbound(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<ConversationInput>,
) -> Result<Json<Data<IdentifyReply>>, ApiError> {
    Ok(Json(Data::new(
        converse(&state, &tenant, INBOUND, &id, &input.lines).await?,
    )))
}

#[utoipa::path(post, path = "/tickets/triage/{id}/identify/apply", tag = TAG, operation_id = "tickets_triage_identify_apply",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Received message id")),
    request_body = IdentifyProposal,
    description = "Saves what an identification conversation proposed for a request waiting for a contact (permission `tickets.triage`): the new company and the new contact, or the company given to an existing contact that had none, then opens the ticket. The contact and the company are saved on behalf of the person even without permission to create them; an existing contact keeps the companies they had and gains the proposed one.",
    responses(
        (status = 200, description = "What was saved and the ticket opened", body = Data<IdentifyResult>),
        (status = 403, description = "Missing `tickets.triage` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown received message (`ticket_inbound_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The message is not waiting for a contact, or the contact has no name (`ticket_identify_invalid`)", body = ErrorEnvelope),
    ))]
async fn apply_inbound(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(proposal): JsonBody<IdentifyProposal>,
) -> Result<Json<Data<IdentifyResult>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(TRIAGE))?;
    let behalf = on_behalf(&ctx);
    let elevated = Ctx::from_state(&state, &behalf).await?;
    let id = record_id(&id, INBOUND_NOT_FOUND)?;
    let (subject, record) = inbound_subject(&elevated, id).await?;
    awaiting(&record)?;
    let saved = save(&elevated, ctx.scope.user_id().as_str(), proposal, &subject).await?;
    triage::link_contact(
        &ctx,
        id,
        &saved.contact_id.to_string(),
        saved
            .company_id
            .iter()
            .chain(&saved.others)
            .map(Uuid::to_string)
            .collect(),
    )
    .await?;
    let ticket = ctx
        .load_record(INBOUND, id)
        .await?
        .map(|record| text(&record, "ticket_id"))
        .filter(|ticket| !ticket.is_empty());
    Ok(Json(Data::new(result(&saved, ticket))))
}

#[utoipa::path(post, path = "/tickets/{id}/identify", tag = TAG, operation_id = "tickets_identify",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Ticket id")),
    request_body = ConversationInput,
    description = "One turn of the conversation that finds out who asked for a ticket and which company they speak for (permission `tickets.update`). Send the lines so far (`assistant` and `user`); the answer is the next question, with suggested answers, or a proposal of the contact and company to use or create. Nothing is saved.",
    responses(
        (status = 200, description = "The next question or the proposal", body = Data<IdentifyReply>),
        (status = 403, description = "Missing `tickets.update` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown ticket (`ticket_not_found`)", body = ErrorEnvelope),
        (status = 503, description = "The AI is not configured (`ai_unavailable`)", body = ErrorEnvelope),
    ))]
async fn converse_ticket(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(input): JsonBody<ConversationInput>,
) -> Result<Json<Data<IdentifyReply>>, ApiError> {
    Ok(Json(Data::new(
        converse(&state, &tenant, TICKET, &id, &input.lines).await?,
    )))
}

#[utoipa::path(post, path = "/tickets/{id}/identify/apply", tag = TAG, operation_id = "tickets_identify_apply",
    security(("session_cookie" = [])),
    params(("id" = String, Path, description = "Ticket id")),
    request_body = IdentifyProposal,
    description = "Saves what an identification conversation proposed for a ticket (permission `tickets.update`): the new company and the new contact, or the company given to an existing contact that had none, and sets the ticket's requester and company. The contact and the company are saved on behalf of the person even without permission to create them; an existing contact keeps the companies they had and gains the proposed one.",
    responses(
        (status = 200, description = "What was saved", body = Data<IdentifyResult>),
        (status = 403, description = "Missing `tickets.update` (`permission_denied`)", body = ErrorEnvelope),
        (status = 404, description = "Unknown ticket (`ticket_not_found`)", body = ErrorEnvelope),
        (status = 422, description = "The contact has no name (`ticket_identify_invalid`)", body = ErrorEnvelope),
    ))]
async fn apply_ticket(
    State(state): State<AppState>,
    tenant: AuthContext,
    Path(id): Path<String>,
    JsonBody(proposal): JsonBody<IdentifyProposal>,
) -> Result<Json<Data<IdentifyResult>>, ApiError> {
    let ctx = Ctx::from_state(&state, &tenant.scope).await?;
    ctx.scope.require(&Permission::from_static(UPDATE))?;
    let behalf = on_behalf(&ctx);
    let elevated = Ctx::from_state(&state, &behalf).await?;
    let id = record_id(&id, TICKET_NOT_FOUND)?;
    let (subject, _) = ticket_subject(&elevated, id).await?;
    let saved = save(&elevated, ctx.scope.user_id().as_str(), proposal, &subject).await?;
    let mut changes = json!({ "requester_id": saved.contact_id.to_string() });
    if let Some(company) = saved.company_id {
        changes["organization_id"] = json!(company.to_string());
    }
    ctx.update_record(TICKET, id, changes).await?;
    Ok(Json(Data::new(result(&saved, Some(id.to_string())))))
}

use chrono::NaiveDate;
use serde_json::{Value, json};
use uuid::Uuid;

use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::Ctx;
use aphel_sdk::platform::application::access::Authorizer;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{ArchivedFilter, RecordQuery};
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::database::Tx;
use aphel_sdk::platform::domain::access::Permission;
use aphel_sdk::records::{RecordAccess, accessible_record};

use crate::model::{
    Document, DocumentType, Download, DownloadFilter, Extraction, INBOX_DISCARDED, INBOX_OPEN,
    INBOX_RESOLVED, InboxItem, OwnerRule, REASON_INCOMPLETE, REASON_OLDER, REASON_OWNER_NOT_FOUND,
    REASON_SAME_DATE, REASON_UNRECOGNIZED, Rule, RuleScope, STATUS_EXPIRED, STATUS_VALID,
    VALIDITIES, VALIDITY_FIXED, VERSION_PERIOD, VERSION_SEQUENCE, VERSIONINGS,
};
use crate::model::{SOURCE_CONNECTOR, SOURCE_PLUGIN};
use crate::owners::{self, Owner};
use crate::recognize::{self, Detected, Text};
use crate::vocabulary;
use crate::{identifiers, pdf_text, store};

pub(crate) const DOCUMENT: &str = "document_library.document";
pub(crate) const TYPE: &str = "document_library.type";
pub(crate) const READ: &str = "document_library.read";
pub(crate) const UPLOAD: &str = "document_library.upload";
pub(crate) const MANAGE: &str = "document_library.manage";

pub(crate) const TYPE_NOT_FOUND: &str = "document_type_not_found";
pub(crate) const TYPE_KEY_TAKEN: &str = "document_type_key_taken";
pub(crate) const TYPE_INVALID: &str = "document_type_invalid";
pub(crate) const TYPE_IN_USE: &str = "document_type_in_use";
pub(crate) const DOCUMENT_NOT_FOUND: &str = "document_not_found";
pub(crate) const DOCUMENT_INVALID: &str = "document_invalid";
pub(crate) const OWNER_NOT_ALLOWED: &str = "document_owner_not_allowed";
pub(crate) const INBOX_NOT_FOUND: &str = "document_inbox_item_not_found";
pub(crate) const INBOX_CLOSED: &str = "document_inbox_item_closed";
pub(crate) const OWNER_RULES_INVALID: &str = "document_owner_rules_invalid";
pub(crate) const FILE_MISSING: &str = "document_file_missing";

const MAX_RULES: usize = 30;
const MAX_PATTERNS: usize = 10;
const MAX_PATTERN_CHARS: usize = 500;
const MAX_OWNER_RULES: usize = 20;
const EXCERPT_CHARS: usize = 4_000;

fn permission(key: &'static str) -> Permission {
    Permission::from_static(key)
}

pub(crate) fn require(ctx: &Ctx<'_>, key: &'static str) -> Result<(), AppError> {
    Authorizer::require(ctx.scope, &permission(key))?;
    Ok(())
}

fn actor_id(ctx: &Ctx<'_>) -> Option<String> {
    (!ctx.scope.is_system()).then(|| ctx.scope.user_id().as_str().to_owned())
}

pub(crate) async fn today(ctx: &Ctx<'_>) -> Result<NaiveDate, AppError> {
    let zone = ctx.organization_timezone().await?;
    Ok(ctx.now().with_timezone(&zone).date_naive())
}

pub(crate) async fn announce(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    record: RecordRef,
    event_type: &'static str,
    payload: Value,
    changes: Vec<FieldChange>,
) -> Result<(), AppError> {
    announce_from(ctx, tx, record, event_type, payload, changes, None).await
}

#[allow(clippy::too_many_arguments)]
pub(crate) async fn announce_from(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    record: RecordRef,
    event_type: &'static str,
    payload: Value,
    changes: Vec<FieldChange>,
    ip: Option<String>,
) -> Result<(), AppError> {
    publish_mutation(
        ctx.events(),
        ctx.audit(),
        tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record,
            event_type,
            payload,
            changes,
            ip,
        },
    )
    .await
}

pub(crate) fn document_ref(id: Uuid) -> RecordRef {
    RecordRef::new(RecordType::from_static(DOCUMENT), id)
}

fn type_ref(id: Uuid) -> RecordRef {
    RecordRef::new(RecordType::from_static(TYPE), id)
}

fn invalid(code: &'static str, violations: Vec<FieldViolation>) -> AppError {
    AppError::invalid_fields_code(code, "check the highlighted fields", violations)
}

pub(crate) struct TypeInput {
    pub(crate) key: String,
    pub(crate) name: String,
    pub(crate) group_name: String,
    pub(crate) record_types: Vec<String>,
    pub(crate) name_pattern: String,
    pub(crate) validity: String,
    pub(crate) validity_days: Option<u32>,
    pub(crate) versioning: String,
    pub(crate) owner_by_root: bool,
    pub(crate) rules: Vec<Rule>,
    pub(crate) extraction: Extraction,
    pub(crate) position: i32,
    pub(crate) is_active: bool,
    pub(crate) is_expected: bool,
    pub(crate) warn_days: u32,
    pub(crate) portal_roles: Vec<String>,
    pub(crate) request_assignee_field: Option<String>,
    pub(crate) request_service: Option<String>,
    pub(crate) tracking_field: Option<String>,
}

fn check_patterns(field: &str, patterns: &[String], violations: &mut Vec<FieldViolation>) {
    if patterns.len() > MAX_PATTERNS {
        violations.push(FieldViolation::new(
            field,
            format!("use at most {MAX_PATTERNS} patterns"),
        ));
    }
    for (index, pattern) in patterns.iter().enumerate() {
        if pattern.trim().is_empty() || pattern.chars().count() > MAX_PATTERN_CHARS {
            violations.push(FieldViolation::new(
                format!("{field}.{index}"),
                format!("write a pattern with up to {MAX_PATTERN_CHARS} characters"),
            ));
        } else if let Err(error) = recognize::compile(pattern) {
            violations.push(FieldViolation::new(
                format!("{field}.{index}"),
                format!("invalid pattern: {error}"),
            ));
        }
    }
}

pub(crate) fn given(value: Option<String>) -> Option<String> {
    value
        .map(|value| value.trim().to_owned())
        .filter(|value| !value.is_empty())
}

pub(crate) fn validate_type(
    known: &dyn Fn(&str) -> bool,
    input: &TypeInput,
) -> Vec<FieldViolation> {
    let mut violations = Vec::new();
    if input.warn_days > 365 {
        violations.push(FieldViolation::new(
            "warn_days",
            "warn at most 365 days before",
        ));
    }
    if input.portal_roles.len() > 20
        || input
            .portal_roles
            .iter()
            .any(|role| role.is_empty() || role.len() > 64)
    {
        violations.push(FieldViolation::new(
            "portal_roles",
            "choose up to 20 roles of the customer area",
        ));
    }
    if input
        .request_assignee_field
        .as_ref()
        .is_some_and(|field| field.trim().len() > 64)
    {
        violations.push(FieldViolation::new(
            "request_assignee_field",
            "choose a user field of the record",
        ));
    }
    if input
        .tracking_field
        .as_ref()
        .is_some_and(|field| field.trim().len() > 64)
    {
        violations.push(FieldViolation::new(
            "tracking_field",
            "choose a multiple choice field of the record",
        ));
    }
    if input
        .request_service
        .as_ref()
        .is_some_and(|service| service.trim().chars().count() > 150)
    {
        violations.push(FieldViolation::new(
            "request_service",
            "write a service name with up to 150 characters",
        ));
    }
    let key_ok = !input.key.is_empty()
        && input.key.len() <= 64
        && input.key.chars().all(|character| {
            character.is_ascii_lowercase() || character.is_ascii_digit() || character == '_'
        });
    if !key_ok {
        violations.push(FieldViolation::new(
            "key",
            "use up to 64 lowercase letters, digits or _",
        ));
    }
    if input.name.trim().is_empty() || input.name.chars().count() > 150 {
        violations.push(FieldViolation::new(
            "name",
            "write a name with up to 150 characters",
        ));
    }
    if input.group_name.trim().is_empty() || input.group_name.chars().count() > 100 {
        violations.push(FieldViolation::new(
            "group_name",
            "write a group with up to 100 characters",
        ));
    }
    if input.record_types.is_empty() {
        violations.push(FieldViolation::new(
            "record_types",
            "choose at least one kind of record",
        ));
    }
    for (index, record_type) in input.record_types.iter().enumerate() {
        if !known(record_type) {
            violations.push(FieldViolation::new(
                format!("record_types.{index}"),
                "unknown kind of record",
            ));
        }
    }
    if input.name_pattern.trim().is_empty() || input.name_pattern.chars().count() > 200 {
        violations.push(FieldViolation::new(
            "name_pattern",
            "write a file name pattern with up to 200 characters",
        ));
    }
    if !VALIDITIES.contains(&input.validity.as_str()) {
        violations.push(FieldViolation::new(
            "validity",
            "choose none, fixed_days or from_document",
        ));
    }
    if input.validity == VALIDITY_FIXED && input.validity_days.is_none_or(|days| days == 0) {
        violations.push(FieldViolation::new(
            "validity_days",
            "enter how many days the document is valid",
        ));
    }
    if input.validity_days.is_some_and(|days| days > 3_650) {
        violations.push(FieldViolation::new(
            "validity_days",
            "use at most 3650 days",
        ));
    }
    if !VERSIONINGS.contains(&input.versioning.as_str()) {
        violations.push(FieldViolation::new(
            "versioning",
            "choose replace, sequence or period",
        ));
    }
    if input.rules.len() > MAX_RULES {
        violations.push(FieldViolation::new(
            "rules",
            format!("use at most {MAX_RULES} rules"),
        ));
    }
    for (index, rule) in input.rules.iter().enumerate() {
        if rule.text.trim().is_empty() || rule.text.chars().count() > MAX_PATTERN_CHARS {
            violations.push(FieldViolation::new(
                format!("rules.{index}.text"),
                format!("write the text to look for, up to {MAX_PATTERN_CHARS} characters"),
            ));
        }
        if rule.scope == RuleScope::Line && rule.line.is_none_or(|line| line == 0) {
            violations.push(FieldViolation::new(
                format!("rules.{index}.line"),
                "enter the line number, starting at 1",
            ));
        }
    }
    check_patterns(
        "extraction.issued",
        &input.extraction.issued,
        &mut violations,
    );
    check_patterns(
        "extraction.expires",
        &input.extraction.expires,
        &mut violations,
    );
    check_patterns(
        "extraction.period",
        &input.extraction.period,
        &mut violations,
    );
    check_patterns("extraction.year", &input.extraction.year, &mut violations);
    check_patterns(
        "extraction.identifier",
        &input.extraction.identifier,
        &mut violations,
    );
    violations
}

pub(crate) async fn list_types(ctx: &Ctx<'_>) -> Result<Vec<DocumentType>, AppError> {
    require(ctx, READ)?;
    store::types(ctx.pool()).await
}

pub(crate) async fn save_type(
    ctx: &Ctx<'_>,
    id: Option<Uuid>,
    input: TypeInput,
) -> Result<DocumentType, AppError> {
    require(ctx, MANAGE)?;
    let violations = validate_type(
        &|record_type| ctx.registry().require(record_type).is_ok(),
        &input,
    );
    if !violations.is_empty() {
        return Err(invalid(TYPE_INVALID, violations));
    }
    let previous = match id {
        Some(id) => Some(
            store::find_type(ctx.pool(), id)
                .await?
                .ok_or_else(type_not_found)?,
        ),
        None => None,
    };
    if store::type_key_taken(ctx.pool(), &input.key, id).await? {
        return Err(AppError::conflict_code(
            TYPE_KEY_TAKEN,
            "another document type already uses this key",
        ));
    }
    let kind = DocumentType {
        id: id.unwrap_or_else(Uuid::now_v7),
        key: input.key,
        name: input.name.trim().to_owned(),
        group_name: input.group_name.trim().to_owned(),
        record_types: input.record_types,
        name_pattern: input.name_pattern.trim().to_owned(),
        validity: input.validity,
        validity_days: input.validity_days,
        versioning: input.versioning,
        owner_by_root: input.owner_by_root,
        rules: input.rules,
        extraction: input.extraction,
        position: input.position,
        is_active: input.is_active,
        is_expected: input.is_expected,
        warn_days: input.warn_days,
        portal_roles: input.portal_roles,
        request_assignee_field: given(input.request_assignee_field),
        request_service: given(input.request_service),
        tracking_field: given(input.tracking_field),
    };
    let mut tx = ctx.begin().await?;
    store::save_type(&mut tx, &kind).await?;
    let event = if previous.is_some() {
        "document_type.updated"
    } else {
        "document_type.created"
    };
    let changes = vec![FieldChange::new(
        "name",
        previous
            .as_ref()
            .map(|previous| json!(previous.name))
            .unwrap_or(Value::Null),
        json!(kind.name),
    )];
    announce(
        ctx,
        &mut tx,
        type_ref(kind.id),
        event,
        json!({ "key": kind.key }),
        changes,
    )
    .await?;
    tx.commit().await?;
    Ok(kind)
}

fn type_not_found() -> AppError {
    AppError::not_found_code(TYPE_NOT_FOUND, "document type not found")
}

pub(crate) async fn delete_type(ctx: &Ctx<'_>, id: Uuid) -> Result<(), AppError> {
    require(ctx, MANAGE)?;
    let kind = store::find_type(ctx.pool(), id)
        .await?
        .ok_or_else(type_not_found)?;
    if store::type_in_use(ctx.pool(), id).await? {
        return Err(AppError::conflict_code(
            TYPE_IN_USE,
            "documents of this type exist; deactivate the type instead of deleting it",
        ));
    }
    let mut tx = ctx.begin().await?;
    store::delete_type(&mut tx, id).await?;
    announce(
        ctx,
        &mut tx,
        type_ref(id),
        "document_type.deleted",
        json!({ "key": kind.key }),
        Vec::new(),
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn owner_rules(ctx: &Ctx<'_>) -> Result<Vec<OwnerRule>, AppError> {
    require(ctx, MANAGE)?;
    store::owner_rules(ctx.pool()).await
}

pub(crate) fn validate_owner_rules(
    known: &dyn Fn(&str) -> bool,
    rules: &[(String, String, String)],
) -> Vec<FieldViolation> {
    let mut violations = Vec::new();
    if rules.len() > MAX_OWNER_RULES {
        violations.push(FieldViolation::new(
            "rules",
            format!("use at most {MAX_OWNER_RULES} rules"),
        ));
    }
    for (index, (pattern, record_type, field)) in rules.iter().enumerate() {
        match recognize::compile(pattern) {
            Ok(regex) if regex.captures_len() > 1 => {}
            Ok(_) => violations.push(FieldViolation::new(
                format!("rules.{index}.pattern"),
                "the pattern needs a group, such as (?<value>\\d+), with the part of the path to look up",
            )),
            Err(error) => violations.push(FieldViolation::new(format!("rules.{index}.pattern"), format!("invalid pattern: {error}"))),
        }
        if !known(record_type) {
            violations.push(FieldViolation::new(
                format!("rules.{index}.record_type"),
                "unknown kind of record",
            ));
        }
        if field.trim().is_empty() || field.len() > 64 {
            violations.push(FieldViolation::new(
                format!("rules.{index}.field"),
                "choose the field to look up",
            ));
        }
    }
    violations
}

pub(crate) async fn save_owner_rules(
    ctx: &Ctx<'_>,
    rules: Vec<(String, String, String)>,
) -> Result<Vec<OwnerRule>, AppError> {
    require(ctx, MANAGE)?;
    let violations = validate_owner_rules(
        &|record_type| ctx.registry().require(record_type).is_ok(),
        &rules,
    );
    if !violations.is_empty() {
        return Err(invalid(OWNER_RULES_INVALID, violations));
    }
    let rules: Vec<OwnerRule> = rules
        .into_iter()
        .enumerate()
        .map(|(position, (pattern, record_type, field))| OwnerRule {
            id: Uuid::now_v7(),
            pattern,
            record_type,
            field: field.trim().to_owned(),
            position: position as i32,
        })
        .collect();
    let mut tx = ctx.begin().await?;
    store::replace_owner_rules(&mut tx, &rules).await?;
    tx.commit().await?;
    Ok(rules)
}

#[derive(Debug, Clone)]
pub(crate) struct Incoming {
    pub(crate) file_id: Uuid,
    pub(crate) file_name: String,
    pub(crate) checksum: String,
    pub(crate) size: u64,
    pub(crate) source: &'static str,
    pub(crate) source_detail: Option<String>,
    pub(crate) path: Option<String>,
    pub(crate) owner: Option<RecordRef>,
    pub(crate) type_id: Option<Uuid>,
    pub(crate) metadata: Detected,
    /// A file already in storage whose row is written in the same transaction as the
    /// document or the inbox item, so a delivery commits once.
    pub(crate) unregistered: Option<aphel_sdk::files::NewFile>,
    pub(crate) replaces: bool,
}

async fn register_pending(ctx: &Ctx<'_>, tx: &mut Tx, incoming: &Incoming) -> Result<(), AppError> {
    if let Some(file) = &incoming.unregistered {
        aphel_sdk::files::register(ctx.pool(), tx, file).await?;
    }
    Ok(())
}

#[derive(Debug, Clone)]
pub(crate) enum Outcome {
    Stored(Document),
    AlreadyStored(Document),
    Pending(InboxItem),
}

fn merge(found: Detected, given: &Detected) -> Detected {
    Detected {
        issued_on: given.issued_on.or(found.issued_on),
        expires_on: given.expires_on.or(found.expires_on),
        period: given.period.or(found.period),
        year: given.year.or(found.year),
        identifier: given.identifier.clone().or(found.identifier),
    }
}

pub(crate) fn allowed(kind: &DocumentType, owner: &RecordRef) -> bool {
    kind.record_types
        .iter()
        .any(|record_type| record_type == owner.record_type.as_str())
}

pub(crate) struct Analysis {
    pub(crate) text: Option<Text>,
    pub(crate) kind: Option<DocumentType>,
    pub(crate) matched_by: Option<&'static str>,
    pub(crate) owner: Option<Owner>,
    pub(crate) identifiers: Vec<String>,
    pub(crate) detected: Detected,
}

pub(crate) async fn analyze(
    ctx: &Ctx<'_>,
    incoming: &Incoming,
    content: Vec<u8>,
) -> Result<Analysis, AppError> {
    let types = store::types(ctx.pool()).await?;
    let vocabulary = vocabulary::load(ctx);
    let text = pdf_text::extract(&incoming.file_name, content)
        .await
        .and_then(|raw| Text::new(&raw));
    let by_name = recognize::from_file_name(&vocabulary, &types, &incoming.file_name);
    let (kind, matched_by) = if let Some(id) = incoming.type_id {
        (
            types.iter().find(|kind| kind.id == id).cloned(),
            Some("chosen"),
        )
    } else if let Some(kind) = text
        .as_ref()
        .and_then(|text| recognize::match_type(&types, text))
    {
        (Some(kind.clone()), Some("text"))
    } else {
        (
            by_name.as_ref().map(|found| found.kind.clone()),
            by_name.as_ref().map(|_| "file_name"),
        )
    };
    let mut identifiers = Vec::new();
    if let Some(text) = &text {
        let by_root = kind.as_ref().is_some_and(|kind| kind.owner_by_root);
        identifiers.extend(identifiers::find(&vocabulary, text.raw(), by_root));
    }
    if let Some(identifier) = by_name.as_ref().and_then(|found| found.identifier.clone()) {
        identifiers.push(identifier);
    }
    let record_types: Vec<String> = kind
        .as_ref()
        .map(|kind| kind.record_types.clone())
        .unwrap_or_default();
    let owner = match &incoming.owner {
        Some(record) => Some(Owner {
            record: record.clone(),
            found_by: "chosen".to_owned(),
        }),
        None => {
            let rules = store::owner_rules(ctx.pool()).await?;
            let from_path = match &incoming.path {
                Some(path) => owners::from_path(ctx, &rules, path).await?,
                None => None,
            };
            match from_path {
                Some(owner) => Some(owner),
                None => {
                    owners::from_identifiers(ctx, &vocabulary, &identifiers, &record_types).await?
                }
            }
        }
    };
    let today = today(ctx).await?;
    let found = match (&kind, &text) {
        (Some(kind), Some(text)) if matched_by != Some("file_name") => {
            recognize::extract(&vocabulary, kind, text)
        }
        (Some(kind), _) => {
            let extra = by_name
                .as_ref()
                .filter(|found| found.kind.id == kind.id)
                .and_then(|found| found.extra.clone());
            match &text {
                Some(text) => merge(
                    recognize::extract(&vocabulary, kind, text),
                    &recognize::from_extra(&vocabulary, kind, extra.as_deref(), today),
                ),
                None => recognize::from_extra(&vocabulary, kind, extra.as_deref(), today),
            }
        }
        _ => Detected::default(),
    };
    let mut detected = merge(found, &incoming.metadata);
    if let Some(kind) = &kind
        && (text.is_some() || kind.validity != crate::model::VALIDITY_DOCUMENT)
    {
        recognize::apply_validity(kind, &mut detected);
    }
    Ok(Analysis {
        text,
        kind,
        matched_by,
        owner,
        identifiers,
        detected,
    })
}

async fn read_content(ctx: &Ctx<'_>, file_id: Uuid) -> Result<Vec<u8>, AppError> {
    let file = aphel_sdk::files::find(ctx.pool(), file_id)
        .await?
        .ok_or_else(|| AppError::conflict_code(FILE_MISSING, "the stored file no longer exists"))?;
    aphel_sdk::files::read_all(&ctx.storage()?, &file.storage_key).await
}

pub(crate) async fn ingest(
    ctx: &Ctx<'_>,
    incoming: Incoming,
    content: Vec<u8>,
) -> Result<Outcome, AppError> {
    if incoming.owner.is_none()
        && let Some(existing) =
            store::open_inbox_by_checksum(ctx.pool(), &incoming.checksum).await?
    {
        return Ok(Outcome::Pending(existing));
    }
    let analysis = analyze(ctx, &incoming, content).await?;
    let detected_json = serde_json::to_value(&analysis.detected).unwrap_or(Value::Null);
    let Some(kind) = analysis.kind.clone() else {
        let detail = if analysis.text.is_none() {
            "no text could be read and the file name does not follow the type_identifier pattern"
        } else {
            "no document type rule matched the text and the file name does not follow the type_identifier pattern"
        };
        return pend(
            ctx,
            &incoming,
            REASON_UNRECOGNIZED,
            detail,
            &analysis,
            None,
            detected_json,
        )
        .await;
    };
    let Some(owner) = analysis.owner.clone() else {
        let detail = match analysis.identifiers.first() {
            Some(identifier) => format!("no record has the identifier {identifier}"),
            None => {
                "no identifier of the owner was found in the document, its file name or its folder"
                    .to_owned()
            }
        };
        return pend(
            ctx,
            &incoming,
            REASON_OWNER_NOT_FOUND,
            &detail,
            &analysis,
            None,
            detected_json,
        )
        .await;
    };
    if !allowed(&kind, &owner.record) {
        if incoming.owner.is_some() {
            return Err(AppError::invalid_fields_code(
                OWNER_NOT_ALLOWED,
                "this document type is not kept for this kind of record",
                vec![FieldViolation::new(
                    "document_type_id",
                    "choose a type kept for this kind of record",
                )],
            ));
        }
        let detail = format!(
            "{} documents are not kept for {}",
            kind.name,
            owner.record.record_type.as_str()
        );
        return pend(
            ctx,
            &incoming,
            REASON_OWNER_NOT_FOUND,
            &detail,
            &analysis,
            None,
            detected_json,
        )
        .await;
    }
    let chosen = incoming.owner.is_some()
        && (incoming.source == crate::model::SOURCE_UPLOAD || incoming.replaces);
    place(
        ctx,
        &incoming,
        &kind,
        &owner.record,
        analysis.detected.clone(),
        chosen,
        &analysis,
    )
    .await
}

#[allow(clippy::too_many_arguments)]
async fn pend(
    ctx: &Ctx<'_>,
    incoming: &Incoming,
    reason: &str,
    detail: &str,
    analysis: &Analysis,
    existing: Option<Uuid>,
    detected: Value,
) -> Result<Outcome, AppError> {
    let item = InboxItem {
        id: Uuid::now_v7(),
        file_id: incoming.file_id,
        file_name: incoming.file_name.chars().take(255).collect(),
        checksum: incoming.checksum.clone(),
        source: incoming.source.to_owned(),
        source_detail: incoming.source_detail.clone(),
        reason: reason.to_owned(),
        detail: Some(detail.chars().take(1_000).collect()),
        document_type_id: analysis.kind.as_ref().map(|kind| kind.id),
        record_type: analysis
            .owner
            .as_ref()
            .map(|owner| owner.record.record_type.as_str().to_owned()),
        record_id: analysis.owner.as_ref().map(|owner| owner.record.record_id),
        found_identifier: analysis.identifiers.first().cloned(),
        detected,
        existing_document_id: existing,
        status: INBOX_OPEN.to_owned(),
        resolved_document_id: None,
        created_at: ctx.now(),
    };
    let mut tx = ctx.begin().await?;
    register_pending(ctx, &mut tx, incoming).await?;
    store::insert_inbox(&mut tx, &item).await?;
    tx.commit().await?;
    Ok(Outcome::Pending(item))
}

fn with_extension(name: String, file_name: &str) -> String {
    let has_extension = name
        .rsplit_once('.')
        .is_some_and(|(_, extension)| (1..=5).contains(&extension.len()));
    match file_name.rsplit_once('.') {
        Some((_, extension)) if !has_extension && !extension.is_empty() && extension.len() <= 5 => {
            format!("{name}.{}", extension.to_lowercase())
        }
        _ => name,
    }
}

fn same_slot(kind: &DocumentType, current: &Document, detected: &Detected) -> bool {
    match kind.versioning.as_str() {
        VERSION_SEQUENCE => current.identifier.as_deref() == detected.identifier.as_deref(),
        VERSION_PERIOD => current.period == detected.period,
        _ => true,
    }
}

#[allow(clippy::too_many_arguments)]
async fn place(
    ctx: &Ctx<'_>,
    incoming: &Incoming,
    kind: &DocumentType,
    owner: &RecordRef,
    detected: Detected,
    force: bool,
    analysis: &Analysis,
) -> Result<Outcome, AppError> {
    let detected_json = serde_json::to_value(&detected).unwrap_or(Value::Null);
    let missing = match kind.versioning.as_str() {
        VERSION_SEQUENCE if detected.identifier.is_none() => {
            Some("the document number or identifier")
        }
        VERSION_PERIOD if detected.period.is_none() => Some("the month it refers to"),
        _ => None,
    };
    let name = recognize::format_name(&kind.name_pattern, &detected);
    let (Some(name), None) = (name, missing) else {
        let detail = format!(
            "{}: could not find {}",
            kind.name,
            missing.unwrap_or(
                "every value the file name pattern needs (dates, month, year or number)"
            )
        );
        if incoming.owner.is_some() && incoming.source == crate::model::SOURCE_UPLOAD {
            return Err(AppError::invalid_fields_code(
                DOCUMENT_INVALID,
                "fill in the missing information",
                vec![FieldViolation::new("metadata", detail)],
            ));
        }
        return pend(
            ctx,
            incoming,
            REASON_INCOMPLETE,
            &detail,
            analysis,
            None,
            detected_json,
        )
        .await;
    };
    let name = with_extension(name, &incoming.file_name);
    let today = today(ctx).await?;
    let mut tx = ctx.begin().await?;
    let current = store::current_documents(
        &mut tx,
        owner.record_type.as_str(),
        owner.record_id,
        kind.id,
    )
    .await?;
    let slot: Vec<&Document> = current
        .iter()
        .filter(|document| same_slot(kind, document, &detected))
        .collect();
    if let Some(same) = slot
        .iter()
        .find(|document| document.checksum == incoming.checksum)
    {
        let same = (*same).clone();
        register_pending(ctx, &mut tx, incoming).await?;
        tx.commit().await?;
        return Ok(Outcome::AlreadyStored(same));
    }
    let newest = slot.iter().filter_map(|document| document.issued_on).max();
    if !force
        && let (Some(newest), Some(issued)) = (newest, detected.issued_on)
        && issued < newest
    {
        drop(tx);
        let existing = slot.first().map(|document| document.id);
        let detail = format!(
            "{}: a newer one, issued on {}, is already kept",
            kind.name,
            newest.format("%d/%m/%Y")
        );
        return pend(
            ctx,
            incoming,
            REASON_OLDER,
            &detail,
            analysis,
            existing,
            detected_json,
        )
        .await;
    }
    if !force
        && let Some(issued) = detected.issued_on
        && let Some(existing) = slot
            .iter()
            .find(|document| document.issued_on == Some(issued))
    {
        let existing = existing.id;
        drop(tx);
        let detail = format!(
            "{}: a different file issued on {} is already kept",
            kind.name,
            issued.format("%d/%m/%Y")
        );
        return pend(
            ctx,
            incoming,
            REASON_SAME_DATE,
            &detail,
            analysis,
            Some(existing),
            detected_json,
        )
        .await;
    }
    let status = if detected.expires_on.is_some_and(|expires| expires < today) {
        STATUS_EXPIRED
    } else {
        STATUS_VALID
    };
    let document = Document {
        id: Uuid::now_v7(),
        name: name.chars().take(255).collect(),
        document_type_id: kind.id,
        record_type: owner.record_type.as_str().to_owned(),
        record_id: owner.record_id,
        period: detected.period,
        identifier: detected
            .identifier
            .clone()
            .map(|value| value.chars().take(64).collect()),
        issued_on: detected.issued_on,
        expires_on: detected.expires_on,
        status: status.to_owned(),
        file_id: incoming.file_id,
        checksum: incoming.checksum.clone(),
        size: incoming.size,
        source: incoming.source.to_owned(),
        source_detail: incoming
            .source_detail
            .clone()
            .map(|value| value.chars().take(1_000).collect()),
        replaced_by: None,
        notes: None,
        created_by: actor_id(ctx),
        created_at: ctx.now(),
    };
    register_pending(ctx, &mut tx, incoming).await?;
    store::insert_document(&mut tx, &document).await?;
    let replaced: Vec<Uuid> = slot.iter().map(|document| document.id).collect();
    store::mark_replaced(&mut tx, &replaced, document.id).await?;
    announce(
        ctx,
        &mut tx,
        document_ref(document.id),
        "document.created",
        json!({
            "document_id": document.id.to_string(),
            "document_type": kind.key,
            "record_type": document.record_type,
            "record_id": document.record_id.to_string(),
            "expires_on": document.expires_on,
            "replaced": replaced.iter().map(Uuid::to_string).collect::<Vec<_>>(),
        }),
        vec![FieldChange::new("name", Value::Null, json!(document.name))],
    )
    .await?;
    tx.commit().await?;
    Ok(Outcome::Stored(document))
}

pub(crate) struct Resolution {
    pub(crate) type_id: Uuid,
    pub(crate) record_type: String,
    pub(crate) record_id: String,
    pub(crate) metadata: Detected,
}

fn inbox_not_found() -> AppError {
    AppError::not_found_code(INBOX_NOT_FOUND, "this pending document no longer exists")
}

pub(crate) async fn inbox(ctx: &Ctx<'_>) -> Result<Vec<InboxItem>, AppError> {
    require(ctx, MANAGE)?;
    store::open_inbox(ctx.pool()).await
}

pub(crate) async fn inbox_count(ctx: &Ctx<'_>) -> Result<i64, AppError> {
    require(ctx, MANAGE)?;
    store::count_open_inbox(ctx.pool()).await
}

async fn open_item(ctx: &Ctx<'_>, id: Uuid) -> Result<InboxItem, AppError> {
    let item = store::find_inbox(ctx.pool(), id)
        .await?
        .ok_or_else(inbox_not_found)?;
    if item.status != INBOX_OPEN {
        return Err(AppError::conflict_code(
            INBOX_CLOSED,
            "this pending document was already handled",
        ));
    }
    Ok(item)
}

pub(crate) async fn resolve(
    ctx: &Ctx<'_>,
    id: Uuid,
    resolution: Resolution,
) -> Result<Document, AppError> {
    require(ctx, MANAGE)?;
    let item = open_item(ctx, id).await?;
    let owner = accessible_record(
        ctx,
        &resolution.record_type,
        &resolution.record_id,
        RecordAccess::Read,
    )
    .await?;
    let kind = store::find_type(ctx.pool(), resolution.type_id)
        .await?
        .ok_or_else(type_not_found)?;
    if !allowed(&kind, &owner) {
        return Err(AppError::invalid_fields_code(
            OWNER_NOT_ALLOWED,
            "this document type is not kept for this kind of record",
            vec![FieldViolation::new(
                "document_type_id",
                "choose a type kept for this kind of record",
            )],
        ));
    }
    let content = read_content(ctx, item.file_id).await?;
    let incoming = Incoming {
        replaces: false,
        file_id: item.file_id,
        file_name: item.file_name.clone(),
        checksum: item.checksum.clone(),
        size: content.len() as u64,
        source: crate::model::SOURCE_UPLOAD,
        source_detail: item.source_detail.clone(),
        path: None,
        owner: Some(owner.clone()),
        type_id: Some(kind.id),
        metadata: resolution.metadata,
        unregistered: None,
    };
    let analysis = analyze(ctx, &incoming, content).await?;
    let document = match place(
        ctx,
        &incoming,
        &kind,
        &owner,
        analysis.detected.clone(),
        true,
        &analysis,
    )
    .await?
    {
        Outcome::Stored(document) | Outcome::AlreadyStored(document) => document,
        Outcome::Pending(_) => {
            return Err(AppError::Validation(
                "the document could not be stored".to_owned(),
            ));
        }
    };
    let mut tx = ctx.begin().await?;
    store::close_inbox(
        &mut tx,
        item.id,
        INBOX_RESOLVED,
        Some(document.id),
        actor_id(ctx).as_deref(),
    )
    .await?;
    tx.commit().await?;
    Ok(document)
}

pub(crate) async fn inbox_text(ctx: &Ctx<'_>, id: Uuid) -> Result<Option<String>, AppError> {
    require(ctx, MANAGE)?;
    let item = open_item(ctx, id).await?;
    let content = read_content(ctx, item.file_id).await?;
    Ok(pdf_text::extract(&item.file_name, content)
        .await
        .map(|text| text.chars().take(EXCERPT_CHARS).collect()))
}

pub(crate) struct Reprocessed {
    pub(crate) stored: u64,
    pub(crate) pending: u64,
}

pub(crate) async fn reprocess(ctx: &Ctx<'_>) -> Result<Reprocessed, AppError> {
    require(ctx, MANAGE)?;
    let mut done = Reprocessed {
        stored: 0,
        pending: 0,
    };
    for item in store::open_inbox(ctx.pool()).await? {
        match reprocess_item(ctx, item.clone()).await {
            Ok(true) => done.stored += 1,
            Ok(false) => done.pending += 1,
            Err(error) => {
                tracing::warn!(%error, item = %item.id, "could not read a pending document again");
                done.pending += 1;
            }
        }
    }
    Ok(done)
}

async fn reprocess_item(ctx: &Ctx<'_>, mut item: InboxItem) -> Result<bool, AppError> {
    let content = read_content(ctx, item.file_id).await?;
    let source = [SOURCE_CONNECTOR, SOURCE_PLUGIN]
        .into_iter()
        .find(|source| *source == item.source)
        .unwrap_or(crate::model::SOURCE_UPLOAD);
    let incoming = Incoming {
        replaces: false,
        file_id: item.file_id,
        file_name: item.file_name.clone(),
        checksum: item.checksum.clone(),
        size: content.len() as u64,
        source,
        source_detail: item.source_detail.clone(),
        path: item
            .source_detail
            .clone()
            .filter(|_| source == SOURCE_CONNECTOR),
        owner: None,
        type_id: None,
        metadata: Detected::default(),
        unregistered: None,
    };
    let analysis = analyze(ctx, &incoming, content).await?;
    let ready = analysis
        .kind
        .as_ref()
        .zip(analysis.owner.as_ref())
        .filter(|(kind, owner)| allowed(kind, &owner.record));
    let Some((kind, owner)) = ready else {
        if let Some(kind) = &analysis.kind {
            item.document_type_id = Some(kind.id);
            item.reason = REASON_OWNER_NOT_FOUND.to_owned();
            item.detail = None;
        }
        if let Some(owner) = &analysis.owner {
            item.record_type = Some(owner.record.record_type.as_str().to_owned());
            item.record_id = Some(owner.record.record_id);
        }
        item.found_identifier = analysis.identifiers.first().cloned();
        item.detected = serde_json::to_value(&analysis.detected).unwrap_or(Value::Null);
        store::suggest_inbox(ctx.pool(), &item).await?;
        return Ok(false);
    };
    let outcome = place(
        ctx,
        &incoming,
        kind,
        &owner.record,
        analysis.detected.clone(),
        false,
        &analysis,
    )
    .await?;
    let (status, document_id) = match &outcome {
        Outcome::Stored(document) | Outcome::AlreadyStored(document) => {
            (INBOX_RESOLVED, Some(document.id))
        }
        Outcome::Pending(_) => (INBOX_DISCARDED, None),
    };
    let mut tx = ctx.begin().await?;
    store::close_inbox(
        &mut tx,
        item.id,
        status,
        document_id,
        actor_id(ctx).as_deref(),
    )
    .await?;
    tx.commit().await?;
    Ok(document_id.is_some())
}

pub(crate) async fn discard(ctx: &Ctx<'_>, id: Uuid) -> Result<(), AppError> {
    require(ctx, MANAGE)?;
    let item = open_item(ctx, id).await?;
    let mut tx = ctx.begin().await?;
    store::close_inbox(
        &mut tx,
        item.id,
        INBOX_DISCARDED,
        None,
        actor_id(ctx).as_deref(),
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn record_documents(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: &str,
) -> Result<(RecordRef, Vec<DocumentType>, Vec<Document>), AppError> {
    require(ctx, READ)?;
    let owner = accessible_record(ctx, record_type, record_id, RecordAccess::Read).await?;
    let types = store::types(ctx.pool())
        .await?
        .into_iter()
        .filter(|kind| kind.is_active && allowed(kind, &owner))
        .collect();
    let documents =
        store::owner_documents(ctx.pool(), owner.record_type.as_str(), owner.record_id).await?;
    Ok((owner, types, documents))
}

pub(crate) async fn readable_document(ctx: &Ctx<'_>, id: Uuid) -> Result<Document, AppError> {
    require(ctx, READ)?;
    let document = store::find_document(ctx.pool(), id)
        .await?
        .ok_or_else(|| AppError::not_found_code(DOCUMENT_NOT_FOUND, "document not found"))?;
    accessible_record(
        ctx,
        &document.record_type,
        &document.record_id.to_string(),
        RecordAccess::Read,
    )
    .await?;
    Ok(document)
}

pub(crate) struct FileContent {
    pub(crate) name: String,
    pub(crate) mime_type: String,
    pub(crate) content: Vec<u8>,
}

pub(crate) async fn file_content(
    ctx: &Ctx<'_>,
    file_id: Uuid,
    name: String,
) -> Result<FileContent, AppError> {
    let file = aphel_sdk::files::find(ctx.pool(), file_id)
        .await?
        .ok_or_else(|| AppError::conflict_code(FILE_MISSING, "the stored file no longer exists"))?;
    let content = aphel_sdk::files::read_all(&ctx.storage()?, &file.storage_key).await?;
    Ok(FileContent {
        name,
        mime_type: file.mime_type,
        content,
    })
}

pub(crate) async fn record_download(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    document: &Document,
    customer_name: Option<String>,
    ip: Option<String>,
) -> Result<(), AppError> {
    let user_id = customer_name.is_none().then(|| actor_id(ctx)).flatten();
    store::insert_download(
        tx,
        &Download {
            id: Uuid::now_v7(),
            document_id: document.id,
            record_type: document.record_type.clone(),
            record_id: document.record_id,
            file_name: document.name.clone(),
            user_id,
            customer_name,
            ip: ip.map(|ip| ip.chars().take(64).collect()),
            downloaded_at: ctx.now(),
        },
    )
    .await
}

pub(crate) struct DownloadSearch {
    pub(crate) record_id: Option<String>,
    pub(crate) user_id: Option<String>,
    pub(crate) customers_only: bool,
    pub(crate) from: Option<NaiveDate>,
    pub(crate) to: Option<NaiveDate>,
}

pub(crate) async fn downloads(
    ctx: &Ctx<'_>,
    search: DownloadSearch,
    offset: u64,
    limit: u32,
) -> Result<(Vec<Download>, u64), AppError> {
    require(ctx, MANAGE)?;
    let zone = ctx.organization_timezone().await?;
    let start = |date: NaiveDate| {
        date.and_time(chrono::NaiveTime::MIN)
            .and_local_timezone(zone)
            .earliest()
            .map(|local| local.with_timezone(&chrono::Utc))
    };
    let record_id = match given(search.record_id) {
        Some(value) => Some(Uuid::parse_str(&value).map_err(|_| {
            AppError::invalid_fields(
                "invalid record",
                vec![FieldViolation::new("record_id", "must be a valid id")],
            )
        })?),
        None => None,
    };
    let filter = DownloadFilter {
        record_id,
        user_id: given(search.user_id),
        customers_only: search.customers_only,
        from: search.from.and_then(start),
        until: search.to.and_then(|date| date.succ_opt()).and_then(start),
    };
    store::downloads(ctx.pool(), &filter, offset, limit).await
}

pub(crate) async fn download(
    ctx: &Ctx<'_>,
    id: Uuid,
    ip: Option<String>,
) -> Result<FileContent, AppError> {
    let document = readable_document(ctx, id).await?;
    let content = file_content(ctx, document.file_id, document.name.clone()).await?;
    let mut tx = ctx.begin().await?;
    record_download(ctx, &mut tx, &document, None, ip.clone()).await?;
    announce_from(
        ctx,
        &mut tx,
        document_ref(document.id),
        "document.downloaded",
        json!({
            "document_id": document.id.to_string(),
            "record_type": document.record_type,
            "record_id": document.record_id.to_string(),
        }),
        Vec::new(),
        ip,
    )
    .await?;
    tx.commit().await?;
    Ok(content)
}

pub(crate) async fn inbox_download(ctx: &Ctx<'_>, id: Uuid) -> Result<FileContent, AppError> {
    require(ctx, MANAGE)?;
    let item = store::find_inbox(ctx.pool(), id)
        .await?
        .ok_or_else(inbox_not_found)?;
    file_content(ctx, item.file_id, item.file_name).await
}

pub(crate) struct TestOutcome {
    pub(crate) text_excerpt: Option<String>,
    pub(crate) kind: Option<DocumentType>,
    pub(crate) matched_by: Option<&'static str>,
    pub(crate) owner: Option<Owner>,
    pub(crate) identifiers: Vec<String>,
    pub(crate) detected: Detected,
    pub(crate) file_name: Option<String>,
    pub(crate) rules_match: Option<bool>,
}

pub(crate) async fn test(
    ctx: &Ctx<'_>,
    file_name: String,
    content: Vec<u8>,
    candidate: Option<TypeInput>,
) -> Result<TestOutcome, AppError> {
    require(ctx, MANAGE)?;
    let incoming = Incoming {
        replaces: false,
        file_id: Uuid::nil(),
        file_name: file_name.clone(),
        checksum: String::new(),
        size: content.len() as u64,
        source: crate::model::SOURCE_UPLOAD,
        source_detail: None,
        path: None,
        owner: None,
        type_id: None,
        metadata: Detected::default(),
        unregistered: None,
    };
    let mut analysis = analyze(ctx, &incoming, content).await?;
    let mut rules_match = None;
    if let Some(candidate) = candidate {
        let violations = validate_type(
            &|record_type| ctx.registry().require(record_type).is_ok(),
            &candidate,
        );
        if !violations.is_empty() {
            return Err(invalid(TYPE_INVALID, violations));
        }
        let kind = DocumentType {
            id: Uuid::nil(),
            key: candidate.key,
            name: candidate.name,
            group_name: candidate.group_name,
            record_types: candidate.record_types,
            name_pattern: candidate.name_pattern,
            validity: candidate.validity,
            validity_days: candidate.validity_days,
            versioning: candidate.versioning,
            owner_by_root: candidate.owner_by_root,
            rules: candidate.rules,
            extraction: candidate.extraction,
            position: candidate.position,
            is_active: true,
            is_expected: candidate.is_expected,
            warn_days: candidate.warn_days,
            portal_roles: candidate.portal_roles,
            request_assignee_field: given(candidate.request_assignee_field),
            request_service: given(candidate.request_service),
            tracking_field: given(candidate.tracking_field),
        };
        rules_match = analysis
            .text
            .as_ref()
            .map(|text| recognize::rules_match(&kind.rules, text));
        if let Some(text) = &analysis.text {
            analysis.detected = recognize::extract(&vocabulary::load(ctx), &kind, text);
        }
        analysis.kind = Some(kind);
        analysis.matched_by = Some("chosen");
    }
    let file_name = analysis
        .kind
        .as_ref()
        .and_then(|kind| recognize::format_name(&kind.name_pattern, &analysis.detected))
        .map(|name| with_extension(name, &incoming.file_name));
    Ok(TestOutcome {
        text_excerpt: analysis
            .text
            .as_ref()
            .map(|text| text.excerpt(EXCERPT_CHARS)),
        kind: analysis.kind,
        matched_by: analysis.matched_by,
        owner: analysis.owner,
        identifiers: analysis.identifiers,
        detected: analysis.detected,
        file_name,
        rules_match,
    })
}

async fn type_name(ctx: &Ctx<'_>, id: Uuid) -> Result<Option<String>, AppError> {
    Ok(store::find_type(ctx.pool(), id)
        .await?
        .map(|kind| kind.name))
}

pub(crate) async fn expire_due(ctx: &Ctx<'_>) -> Result<u64, AppError> {
    let today = today(ctx).await?;
    let mut expired = 0;
    for document in store::due_to_expire(ctx.pool(), today).await? {
        let mut tx = ctx.begin().await?;
        if store::mark_expired(&mut tx, document.id).await? {
            announce(
                ctx,
                &mut tx,
                document_ref(document.id),
                "document.expired",
                json!({
                    "document_id": document.id.to_string(),
                    "document_type_name": type_name(ctx, document.document_type_id).await?,
                    "record_type": document.record_type,
                    "record_id": document.record_id.to_string(),
                    "expires_on": document.expires_on,
                }),
                vec![FieldChange::new(
                    "status",
                    json!(STATUS_VALID),
                    json!(STATUS_EXPIRED),
                )],
            )
            .await?;
            expired += 1;
        }
        tx.commit().await?;
    }
    Ok(expired)
}

pub(crate) async fn content_of(ctx: &Ctx<'_>, file_id: Uuid) -> Result<Vec<u8>, AppError> {
    read_content(ctx, file_id).await
}

pub(crate) fn situation(
    today: NaiveDate,
    warn_days: u32,
    document: Option<&Document>,
) -> &'static str {
    let Some(document) = document else {
        return "missing";
    };
    if document.status == STATUS_EXPIRED {
        return "expired";
    }
    match document.expires_on.map(|date| (date - today).num_days()) {
        Some(days) if days < 0 => "expired",
        Some(days) if days <= 5 => "due_5",
        Some(days) if days <= 15 => "due_15",
        Some(days) if days <= i64::from(warn_days) => "expiring",
        _ => "valid",
    }
}

pub(crate) fn best(documents: &[Document], record_id: Uuid, type_id: Uuid) -> Option<&Document> {
    documents
        .iter()
        .filter(|document| document.record_id == record_id && document.document_type_id == type_id)
        .max_by_key(|document| {
            (
                document.status != STATUS_EXPIRED,
                document.expires_on.unwrap_or(NaiveDate::MAX),
                document.created_at,
            )
        })
}

pub(crate) struct MatrixRow {
    pub(crate) record_id: Uuid,
    pub(crate) title: String,
    pub(crate) cells: Vec<(Uuid, &'static str, Option<Uuid>, Option<NaiveDate>)>,
}

pub(crate) struct Listed {
    id: Uuid,
    title: String,
    values: Value,
}

pub(crate) fn tracked(kind: &DocumentType, values: &Value) -> bool {
    let Some(field) = kind.tracking_field.as_deref() else {
        return true;
    };
    match values.get(field) {
        Some(Value::Array(items)) => items.iter().any(|item| {
            item.as_str() == Some(kind.key.as_str())
                || item.get("value").and_then(Value::as_str) == Some(kind.key.as_str())
        }),
        Some(Value::String(item)) => item == &kind.key,
        Some(Value::Bool(on)) => *on,
        _ => false,
    }
}

async fn expected_types(ctx: &Ctx<'_>) -> Result<Vec<DocumentType>, AppError> {
    Ok(store::types(ctx.pool())
        .await?
        .into_iter()
        .filter(|kind| kind.is_active && kind.is_expected)
        .collect())
}

async fn records_page(
    ctx: &Ctx<'_>,
    record_type: &str,
    search: Option<String>,
    offset: u32,
    limit: u32,
) -> Result<(Vec<Listed>, u64), AppError> {
    let title_field = ctx
        .registry()
        .require(record_type)?
        .title_field
        .clone()
        .unwrap_or_else(|| "name".into());
    let listing = ctx
        .list_records(
            record_type,
            RecordQuery {
                filter: None,
                sort: Vec::new(),
                search,
                archived: ArchivedFilter::Exclude,
                window: ListWindow {
                    offset: offset.into(),
                    limit: limit.into(),
                },
            },
        )
        .await?;
    let items = listing
        .items
        .iter()
        .filter_map(|item| {
            let id = Uuid::parse_str(item.get("id")?.as_str()?).ok()?;
            let title = item
                .get(title_field.as_str())
                .and_then(Value::as_str)
                .unwrap_or_default()
                .to_owned();
            Some(Listed {
                id,
                title,
                values: item.clone(),
            })
        })
        .collect();
    Ok((items, listing.total))
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Deserialize, utoipa::ToSchema)]
#[schema(as = DocumentSituationFilter)]
#[serde(rename_all = "snake_case")]
pub(crate) enum SituationFilter {
    Missing,
    Expired,
    Expiring,
}

impl SituationFilter {
    fn matches(self, situation: &str) -> bool {
        match self {
            Self::Missing => situation == "missing",
            Self::Expired => situation == "expired",
            Self::Expiring => matches!(situation, "due_5" | "due_15" | "expiring"),
        }
    }
}

async fn matrix_rows(
    ctx: &Ctx<'_>,
    record_type: &str,
    kinds: &[DocumentType],
    records: Vec<Listed>,
) -> Result<Vec<MatrixRow>, AppError> {
    let ids: Vec<Uuid> = records.iter().map(|owner| owner.id).collect();
    let documents = store::current_for_records(ctx.pool(), record_type, &ids).await?;
    let today = today(ctx).await?;
    Ok(records
        .into_iter()
        .map(|owner| MatrixRow {
            record_id: owner.id,
            title: owner.title,
            cells: kinds
                .iter()
                .filter_map(|kind| {
                    let document = best(&documents, owner.id, kind.id);
                    if document.is_none() && !tracked(kind, &owner.values) {
                        return None;
                    }
                    Some((
                        kind.id,
                        situation(today, kind.warn_days, document),
                        document.map(|document| document.id),
                        document.and_then(|document| document.expires_on),
                    ))
                })
                .collect(),
        })
        .collect())
}

pub(crate) async fn matrix(
    ctx: &Ctx<'_>,
    record_type: &str,
    search: Option<String>,
    filter: Option<SituationFilter>,
    offset: u32,
    limit: u32,
) -> Result<(Vec<MatrixRow>, u64), AppError> {
    require(ctx, READ)?;
    let kinds: Vec<DocumentType> = expected_types(ctx)
        .await?
        .into_iter()
        .filter(|kind| kind.record_types.iter().any(|known| known == record_type))
        .collect();
    if kinds.is_empty() {
        return Ok((Vec::new(), 0));
    }
    let Some(filter) = filter else {
        let (records, total) = records_page(ctx, record_type, search, offset, limit).await?;
        let rows = matrix_rows(ctx, record_type, &kinds, records).await?;
        return Ok((rows, total));
    };
    let mut found = Vec::new();
    let mut read = 0;
    loop {
        let (records, total) =
            records_page(ctx, record_type, search.clone(), read, GAP_PAGE).await?;
        found.extend(
            matrix_rows(ctx, record_type, &kinds, records)
                .await?
                .into_iter()
                .filter(|row| {
                    row.cells
                        .iter()
                        .any(|(_, situation, _, _)| filter.matches(situation))
                }),
        );
        read += GAP_PAGE;
        if u64::from(read) >= total || read >= GAP_RECORDS {
            break;
        }
    }
    let total = found.len() as u64;
    let rows = found
        .into_iter()
        .skip(offset as usize)
        .take(limit as usize)
        .collect();
    Ok((rows, total))
}

pub(crate) async fn warn_expiring(ctx: &Ctx<'_>) -> Result<u64, AppError> {
    let today = today(ctx).await?;
    let mut warned = 0;
    let kinds = store::types(ctx.pool()).await?;
    for document in store::due_to_warn(ctx.pool(), today).await? {
        let kind = kinds
            .iter()
            .find(|kind| kind.id == document.document_type_id);
        if let Some(kind) = kind.filter(|kind| kind.tracking_field.is_some()) {
            let values = ctx
                .load_record(&document.record_type, document.record_id)
                .await?
                .unwrap_or(Value::Null);
            if !tracked(kind, &values) {
                continue;
            }
        }
        let mut tx = ctx.begin().await?;
        if store::mark_warned(&mut tx, document.id).await? {
            announce(
                ctx,
                &mut tx,
                document_ref(document.id),
                "document.expiring",
                json!({
                    "document_id": document.id.to_string(),
                    "document_type_name": type_name(ctx, document.document_type_id).await?,
                    "record_type": document.record_type,
                    "record_id": document.record_id.to_string(),
                    "expires_on": document.expires_on,
                }),
                Vec::new(),
            )
            .await?;
            warned += 1;
        }
        tx.commit().await?;
    }
    Ok(warned)
}

const GAP_PAGE: u32 = 200;
const GAP_RECORDS: u32 = 20_000;

pub(crate) async fn notice_missing(ctx: &Ctx<'_>) -> Result<u64, AppError> {
    let kinds = expected_types(ctx).await?;
    let mut record_types: Vec<&str> = kinds
        .iter()
        .flat_map(|kind| kind.record_types.iter().map(String::as_str))
        .collect();
    record_types.sort_unstable();
    record_types.dedup();
    let mut noticed = 0;
    for record_type in record_types {
        let known = store::gaps(ctx.pool(), record_type).await?;
        let mut offset = 0;
        loop {
            let (records, total) = records_page(ctx, record_type, None, offset, GAP_PAGE).await?;
            let ids: Vec<Uuid> = records.iter().map(|owner| owner.id).collect();
            let documents = store::current_for_records(ctx.pool(), record_type, &ids).await?;
            for owner in &records {
                let record_id = owner.id;
                for kind in kinds
                    .iter()
                    .filter(|kind| kind.record_types.iter().any(|known| known == record_type))
                {
                    let missing = best(&documents, record_id, kind.id).is_none()
                        && tracked(kind, &owner.values);
                    let listed = known.contains(&(record_id, kind.id));
                    if missing && !listed {
                        let mut tx = ctx.begin().await?;
                        if store::insert_gap(&mut tx, record_type, record_id, kind.id).await? {
                            announce(
                                ctx,
                                &mut tx,
                                RecordRef::new(
                                    RecordType::parse(record_type.to_owned())?,
                                    record_id,
                                ),
                                "document.missing",
                                json!({
                                    "document_type": kind.key,
                                    "document_type_name": kind.name,
                                    "record_type": record_type,
                                    "record_id": record_id.to_string(),
                                }),
                                Vec::new(),
                            )
                            .await?;
                            noticed += 1;
                        }
                        tx.commit().await?;
                    } else if !missing && listed {
                        store::delete_gap(ctx.pool(), record_type, record_id, kind.id).await?;
                    }
                }
            }
            offset += GAP_PAGE;
            if u64::from(offset) >= total || offset >= GAP_RECORDS {
                break;
            }
        }
    }
    Ok(noticed)
}

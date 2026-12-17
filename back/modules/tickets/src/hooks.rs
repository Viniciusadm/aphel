use std::sync::Arc;

use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::store::{self, StageMark};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::HookCtx;
use aphel_kernel::records::{ChangedRecord, SavingRecord};
use aphel_sdk::platform::application::fields::WriteMode;
use aphel_sdk::platform::application::fields::builtin::PRIORITY_NORMAL;
use aphel_sdk::platform::application::shared::{
    Actor, DomainEvent, EventPublisher, RecordRef, RecordType,
};
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::infrastructure::audit::MySqlAuditLog;
use aphel_sdk::platform::infrastructure::events::MySqlEventPublisher;
use aphel_sdk::tickets::{
    CHANNEL_INTERNAL, KIND_INTERNAL, KIND_REQUEST, TICKET, TICKET_CANCELED, TICKET_REOPENED,
    TICKET_RESOLVED,
};
use aphel_sdk::workflow::{StageKind, WorkflowReader, changed_field, stage_change};

pub(crate) const INTERNAL_WITHOUT_COMPANY: &str = "ticket_internal_without_company";
pub(crate) const PARENT_LOCKED: &str = "ticket_parent_locked";
pub(crate) const PARENT_CLOSED: &str = "ticket_parent_closed";

fn is_ticket(record_type: &RecordType) -> bool {
    record_type.as_str() == TICKET
}

fn uuid_in(values: &Map<String, Value>, key: &str) -> Option<Uuid> {
    values
        .get(key)
        .and_then(Value::as_str)
        .and_then(|text| Uuid::parse_str(text).ok())
}

fn absent(values: &Map<String, Value>, key: &str) -> bool {
    values.get(key).is_none_or(Value::is_null)
}

fn refuse_internal_party(field: &str) -> AppError {
    AppError::invalid_fields_code(
        INTERNAL_WITHOUT_COMPANY,
        "an internal ticket has no company and no requester",
        vec![FieldViolation::new(
            field,
            "make it a customer ticket before choosing who it is for",
        )],
    )
}

async fn settle_kind(
    ctx: &mut HookCtx<'_>,
    mut saving: SavingRecord,
) -> Result<SavingRecord, AppError> {
    let creating = saving.draft.mode == WriteMode::Create;
    let record_id = saving.draft.record.record_id;
    let values = &mut saving.draft.values;
    let wanted = values
        .get("kind")
        .and_then(Value::as_str)
        .map(str::to_owned);
    let current = if creating {
        match uuid_in(values, "parent_id") {
            Some(parent) => store::kind_of(ctx.tx, parent).await?,
            None => None,
        }
    } else {
        store::kind_of(ctx.tx, record_id).await?
    };
    let current = current.unwrap_or_else(|| KIND_REQUEST.to_owned());
    let kind = wanted.unwrap_or_else(|| current.clone());
    if creating || values.contains_key("kind") {
        values.insert("kind".to_owned(), json!(kind));
    }
    if kind != KIND_INTERNAL {
        if !creating && current == KIND_INTERNAL {
            values.insert("no_reply".to_owned(), json!(false));
        }
        return Ok(saving);
    }
    let stored = if creating || current == KIND_INTERNAL {
        (None, None)
    } else {
        store::party_of(ctx.tx, record_id).await?
    };
    for (field, stored) in [("organization_id", stored.0), ("requester_id", stored.1)] {
        let given = values.get(field).and_then(Value::as_str);
        if given.is_some() && given != stored.as_deref() {
            return Err(refuse_internal_party(field));
        }
        values.insert(field.to_owned(), Value::Null);
    }
    values.insert("no_reply".to_owned(), json!(true));
    if creating
        && absent(values, "service_id")
        && absent(values, "team_id")
        && let Some(catalog) = aphel_sdk::service_catalog::catalog_in(ctx.services)
    {
        let teams: std::collections::BTreeSet<Uuid> = catalog
            .active(ctx.pool)
            .await?
            .into_iter()
            .filter(|service| service.serves(true) && !service.serves(false))
            .filter_map(|service| service.team_id)
            .collect();
        if let (Some(team), 1) = (teams.first(), teams.len()) {
            values.insert("team_id".to_owned(), json!(team.to_string()));
        }
    }
    Ok(saving)
}

pub(crate) async fn prepare(
    ctx: &mut HookCtx<'_>,
    mut saving: SavingRecord,
) -> Result<SavingRecord, AppError> {
    if !is_ticket(&saving.record_type) {
        return Ok(saving);
    }
    let draft = &mut saving.draft;
    if absent(&draft.values, "no_reply")
        && (draft.mode == WriteMode::Create || draft.values.contains_key("no_reply"))
    {
        draft.values.insert("no_reply".to_owned(), json!(false));
    }
    let mut saving = settle_kind(ctx, saving).await?;
    if saving.draft.mode == WriteMode::Update {
        let saving = company_from_new_requester(ctx, saving).await?;
        return team_from_new_service(ctx, saving).await;
    }
    let left_open = ctx.scope.is_system()
        && saving
            .draft
            .values
            .get("organization_id")
            .is_some_and(Value::is_null);
    if absent(&saving.draft.values, "organization_id") && !left_open {
        fill_company(ctx.pool, &mut saving).await?;
    }
    let number = store::next_number(ctx.tx).await?;
    let service = match uuid_in(&saving.draft.values, "service_id") {
        Some(id) => match aphel_sdk::service_catalog::catalog_in(ctx.services) {
            Some(catalog) => catalog.find(ctx.pool, id).await?,
            None => None,
        },
        None => None,
    };
    let root = match uuid_in(&saving.draft.values, "parent_id") {
        Some(parent) => store::root_of(ctx.tx, parent)
            .await?
            .map(|root| root.unwrap_or_else(|| parent.to_string())),
        None => None,
    };
    let values = &mut saving.draft.values;
    values.insert("number".to_owned(), json!(number));
    values.insert("reopened_count".to_owned(), json!(0));
    if !ctx.scope.is_system() {
        values.insert("created_by".to_owned(), json!(ctx.scope.user_id().as_str()));
    }
    if absent(values, "channel") {
        values.insert("channel".to_owned(), json!(CHANNEL_INTERNAL));
    }
    if let Some(service) = service {
        if absent(values, "team_id")
            && let Some(team) = service.team_id
        {
            values.insert("team_id".to_owned(), json!(team.to_string()));
        }
        if absent(values, "priority") {
            values.insert("priority".to_owned(), json!(service.default_priority));
        }
    }
    if absent(values, "priority") {
        values.insert("priority".to_owned(), json!(PRIORITY_NORMAL));
    }
    if let Some(root) = root {
        values.insert("root_id".to_owned(), json!(root));
    }
    Ok(saving)
}

async fn fill_company(
    pool: &aphel_sdk::platform::database::Db,
    saving: &mut SavingRecord,
) -> Result<(), AppError> {
    let Some(requester) = uuid_in(&saving.draft.values, "requester_id") else {
        return Ok(());
    };
    let scope = AccessScope::system();
    let reader = Ctx::from_parts(
        &scope,
        pool.clone(),
        saving.registry.clone(),
        Arc::new(MySqlEventPublisher::new()),
        Arc::new(MySqlAuditLog::new()),
    );
    if let Some(company) =
        crate::intake::company_of(&reader, Some(requester.to_string().as_str())).await?
    {
        saving
            .draft
            .values
            .insert("organization_id".to_owned(), json!(company));
    }
    Ok(())
}

async fn company_from_new_requester(
    ctx: &mut HookCtx<'_>,
    mut saving: SavingRecord,
) -> Result<SavingRecord, AppError> {
    let values = &saving.draft.values;
    let Some(requester) = uuid_in(values, "requester_id") else {
        return Ok(saving);
    };
    if !absent(values, "organization_id") {
        return Ok(saving);
    }
    let (company, previous) = store::party_of(ctx.tx, saving.draft.record.record_id).await?;
    if company.is_some() || previous.is_some_and(|previous| previous == requester.to_string()) {
        return Ok(saving);
    }
    fill_company(ctx.pool, &mut saving).await?;
    Ok(saving)
}

async fn team_from_new_service(
    ctx: &mut HookCtx<'_>,
    mut saving: SavingRecord,
) -> Result<SavingRecord, AppError> {
    let values = &saving.draft.values;
    let Some(service_id) = uuid_in(values, "service_id") else {
        return Ok(saving);
    };
    if !absent(values, "team_id")
        || store::team_of(ctx.tx, saving.draft.record.record_id)
            .await?
            .is_some()
    {
        return Ok(saving);
    }
    let Some(catalog) = aphel_sdk::service_catalog::catalog_in(ctx.services) else {
        return Ok(saving);
    };
    if let Some(team) = catalog
        .find(ctx.pool, service_id)
        .await?
        .and_then(|service| service.team_id)
    {
        saving
            .draft
            .values
            .insert("team_id".to_owned(), json!(team.to_string()));
    }
    Ok(saving)
}

pub(crate) async fn validate(ctx: &mut HookCtx<'_>, args: &ChangedRecord) -> Result<(), AppError> {
    if !is_ticket(&args.record_type) {
        return Ok(());
    }
    match args.mode {
        WriteMode::Update => {
            if changed_field(&args.changes, "parent_id").is_some() {
                return Err(AppError::invalid_fields_code(
                    PARENT_LOCKED,
                    "the parent of a ticket cannot change",
                    vec![FieldViolation::new(
                        "parent_id",
                        "open a new sub-ticket instead of moving this one",
                    )],
                ));
            }
        }
        WriteMode::Create => {
            let Some(parent) = args
                .values
                .get("parent_id")
                .and_then(Value::as_str)
                .and_then(|text| Uuid::parse_str(text).ok())
            else {
                return Ok(());
            };
            let workflow = WorkflowReader::new(ctx.pool.clone(), ctx.services)?;
            let open = workflow
                .record_stage(TICKET, parent)
                .await?
                .is_none_or(|stage| stage.kind == StageKind::Open);
            if !open {
                return Err(AppError::invalid_fields_code(
                    PARENT_CLOSED,
                    "sub-tickets can only be opened from an open ticket",
                    vec![FieldViolation::new(
                        "parent_id",
                        "reopen the parent ticket before opening a sub-ticket",
                    )],
                ));
            }
        }
    }
    Ok(())
}

fn record_ctx<'a>(
    scope: &'a aphel_sdk::platform::domain::access::AccessScope,
    pool: &aphel_sdk::platform::database::Db,
    args: &ChangedRecord,
) -> Ctx<'a> {
    Ctx::from_parts(
        scope,
        pool.clone(),
        args.registry.clone(),
        Arc::new(MySqlEventPublisher::new()),
        Arc::new(MySqlAuditLog::new()),
    )
}

pub(crate) async fn after_save(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    if !is_ticket(&args.record_type) {
        return Ok(());
    }
    if args.mode == WriteMode::Create
        && let Some(parent) = args
            .values
            .get("parent_id")
            .and_then(Value::as_str)
            .and_then(|text| Uuid::parse_str(text).ok())
        && let Some(writer) = aphel_sdk::dependencies::writer_in(ctx.services)
    {
        let parent = RecordRef::new(args.record_type.clone(), parent);
        let record_ctx = record_ctx(ctx.scope, ctx.pool, args);
        writer
            .add(&record_ctx, ctx.tx, &parent, &args.record)
            .await?;
    }
    if args.mode == WriteMode::Update
        && args.changes.iter().any(|change| {
            change.field == "organization_id" && change.old.is_null() && !change.new.is_null()
        })
    {
        MySqlEventPublisher::new()
            .publish(
                ctx.tx,
                DomainEvent::new(
                    Actor::from_scope(ctx.scope),
                    aphel_sdk::ai_agents::START_REQUESTED,
                    chrono::Utc::now(),
                )
                .with_record(args.record.clone()),
            )
            .await?;
    }
    let Some(change) = stage_change(args) else {
        return Ok(());
    };
    let workflow = WorkflowReader::new(ctx.pool.clone(), ctx.services)?;
    let kind_of = async |id: Option<Uuid>| -> Result<Option<StageKind>, AppError> {
        Ok(match id {
            Some(id) => workflow.find_stage(id).await?.map(|stage| stage.kind),
            None => None,
        })
    };
    let to = kind_of(change.to).await?;
    let from = kind_of(change.from).await?;
    let mark = match (from, to) {
        (_, Some(StageKind::Done)) if from != Some(StageKind::Done) => StageMark::Resolved,
        (_, Some(StageKind::Canceled)) if from != Some(StageKind::Canceled) => StageMark::Closed,
        (Some(StageKind::Done | StageKind::Canceled), Some(StageKind::Open)) => StageMark::Reopened,
        _ => return Ok(()),
    };
    let now = chrono::Utc::now();
    let event = match mark {
        StageMark::Resolved => TICKET_RESOLVED,
        StageMark::Reopened => TICKET_REOPENED,
        StageMark::Closed => TICKET_CANCELED,
    };
    store::mark_stage(ctx.tx, args.record.record_id, mark, now).await?;
    MySqlEventPublisher::new()
        .publish(
            ctx.tx,
            DomainEvent::new(Actor::from_scope(ctx.scope), event, now)
                .with_record(args.record.clone())
                .with_payload(json!({
                    "from_stage_id": change.from.map(|id| id.to_string()),
                    "stage_id": change.to.map(|id| id.to_string()),
                })),
        )
        .await?;
    Ok(())
}

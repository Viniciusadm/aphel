use aphel_sdk::workflow::WorkflowTraits;
use std::collections::BTreeSet;

use serde_json::{Map, Value};
use uuid::Uuid;

use crate::domain::PipelineStage;
use crate::guidance::domain::{CHECKLIST_PATH_PREFIX, STAGE_CHECKLIST_INCOMPLETE};
use crate::guidance::store::GuidanceStore;
use crate::requirements::{ensure_stage_requirements, needs_custom_values};
use crate::store::PipelineStore;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::modules::HookCtx;
use aphel_kernel::records::ChangedRecord;
use aphel_sdk::platform::application::fields::{
    CUSTOM_FIELDS_PREFIX, CustomFieldReader, FieldSet, WriteMode,
};
use aphel_sdk::platform::infrastructure::fields::{
    MySqlCustomFieldPorts, MySqlFieldDefinitionRepository,
};

use aphel_sdk::workflow::{record_value as field_value, stage_change};

fn field_change<'a>(
    write: &'a aphel_sdk::platform::application::fields::RecordWrite<'_>,
    field: &str,
) -> Option<&'a aphel_sdk::platform::application::shared::FieldChange> {
    aphel_sdk::workflow::changed_field(write.changes, field)
}

fn uuid_of(value: Option<&Value>) -> Option<Uuid> {
    value
        .and_then(Value::as_str)
        .and_then(|text| Uuid::parse_str(text).ok())
}

fn text_of(value: Option<&Value>) -> Option<&str> {
    value.and_then(Value::as_str)
}

async fn is_advance(
    workflow: &PipelineStore,
    from: Uuid,
    to: Uuid,
    old_status: &str,
    new_status: &str,
    mapping: &aphel_sdk::workflow::StagedMapping,
) -> Result<bool, AppError> {
    if mapping
        .completed_states
        .iter()
        .any(|state| state == new_status)
    {
        return Ok(!mapping
            .completed_states
            .iter()
            .any(|state| state == old_status));
    }
    if mapping
        .active_state
        .as_deref()
        .is_some_and(|state| old_status != state || new_status != state)
        || from == to
    {
        return Ok(false);
    }
    let (Some(from), Some(to)) = (
        workflow.find_stage(from).await?,
        workflow.find_stage(to).await?,
    ) else {
        return Ok(false);
    };
    Ok(from.pipeline_id == to.pipeline_id && to.position > from.position)
}

pub(crate) async fn check_stage_checklist(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    let write = args.write();
    let Some(mapping) = args
        .registry
        .get(&write.record.record_type)
        .and_then(|definition| definition.capabilities.stage_mapping())
    else {
        return Ok(());
    };
    let stage_field = mapping.stage_field.as_str();
    let status_field = mapping.state_field.as_deref().unwrap_or("");
    if write.mode != WriteMode::Update {
        return Ok(());
    }
    let stage_change = field_change(&write, stage_field);
    let status_change = field_change(&write, status_field);
    if stage_change.is_none() && status_change.is_none() {
        return Ok(());
    }
    let Some(to) = uuid_of(field_value(write.values, stage_field)) else {
        return Ok(());
    };
    let from = match stage_change {
        Some(change) => match uuid_of(Some(&change.old)) {
            Some(from) => from,
            None => return Ok(()),
        },
        None => to,
    };
    let new_status = text_of(field_value(write.values, status_field)).unwrap_or_default();
    let old_status = match status_change {
        Some(change) => text_of(Some(&change.old)).unwrap_or(new_status),
        None => new_status,
    };
    let workflow = PipelineStore::new(ctx.pool.clone());
    if !is_advance(&workflow, from, to, old_status, new_status, &mapping).await? {
        return Ok(());
    }
    let guidance = GuidanceStore::new(ctx.pool.clone());
    let required: Vec<_> = guidance
        .items(from)
        .await?
        .into_iter()
        .filter(|item| item.is_required)
        .collect();
    if required.is_empty() {
        return Ok(());
    }
    let done: BTreeSet<Uuid> = guidance
        .progress(&write.record.record_type, write.record.record_id)
        .await?
        .into_iter()
        .map(|progress| progress.item_id)
        .collect();
    let missing: Vec<FieldViolation> = required
        .iter()
        .filter(|item| !done.contains(&item.id))
        .map(|item| {
            FieldViolation::new(
                format!("{CHECKLIST_PATH_PREFIX}{}", item.key),
                item.label.clone(),
            )
        })
        .collect();
    if missing.is_empty() {
        return Ok(());
    }
    Err(AppError::invalid_fields_code(
        STAGE_CHECKLIST_INCOMPLETE,
        "the checklist of the current stage has required items that are not done",
        missing,
    ))
}

fn has_requirements(from: Option<&PipelineStage>, to: &PipelineStage) -> bool {
    from.is_some_and(|stage| !stage.exit_required_fields.is_empty())
        || !to.entry_required_fields.is_empty()
}

pub(crate) async fn check_stage_requirements(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    let Some(change) = stage_change(args) else {
        return Ok(());
    };
    let (from_id, Some(to_id)) = (change.from, change.to) else {
        return Ok(());
    };
    let workflow = PipelineStore::new(ctx.pool.clone());
    let Some(to) = workflow.find_stage(to_id).await? else {
        return Ok(());
    };
    let from = match from_id {
        Some(id) => workflow.find_stage(id).await?,
        None => None,
    };
    if !has_requirements(from.as_ref(), &to) {
        return Ok(());
    }
    let mut custom = Map::new();
    if needs_custom_values(from.as_ref(), &to) {
        if args.mode == WriteMode::Update {
            custom = CustomFieldReader::new(&MySqlCustomFieldPorts::new(
                ctx.pool.clone(),
                args.registry.clone(),
            ))
            .load_unrestricted(&args.record_type, &[args.record.record_id])
            .await?
            .remove(&args.record.record_id)
            .unwrap_or_default();
        }
        let prefix = format!("{CUSTOM_FIELDS_PREFIX}.");
        for change in &args.changes {
            if let Some(key) = change.field.strip_prefix(&prefix) {
                custom.insert(key.to_owned(), change.new.clone());
            }
        }
    }
    if ensure_stage_requirements(from.as_ref(), &to, &args.values, &custom, None).is_ok() {
        return Ok(());
    }
    let fields = match args.registry.get(&args.record_type) {
        Some(definition) => Some(
            FieldSet::for_scope(
                &MySqlFieldDefinitionRepository::new(ctx.pool.clone()),
                definition,
                ctx.scope,
            )
            .await?,
        ),
        None => None,
    };
    ensure_stage_requirements(from.as_ref(), &to, &args.values, &custom, fields.as_ref())
}

pub(crate) async fn check_pipeline_owner(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    let Some(mapping) = args
        .registry
        .get(&args.record_type)
        .and_then(|definition| definition.capabilities.stage_mapping())
    else {
        return Ok(());
    };
    let write = args.write();
    let chosen = |field: &str| {
        field_change(&write, field)
            .map(|change| &change.new)
            .and_then(|value| uuid_of(Some(value)))
    };
    let store = PipelineStore::new(ctx.pool.clone());
    let mut owners = Vec::new();
    if let Some(id) = chosen(&mapping.pipeline_field)
        && let Some(pipeline) = store.find_pipeline(id).await?
    {
        owners.push((mapping.pipeline_field.as_str(), pipeline.record_type));
    }
    if let Some(id) = chosen(&mapping.stage_field)
        && let Some(stage) = store.find_stage(id).await?
        && let Some(pipeline) = store.find_pipeline(stage.pipeline_id).await?
    {
        owners.push((mapping.stage_field.as_str(), pipeline.record_type));
    }
    let violations: Vec<FieldViolation> = owners
        .into_iter()
        .filter(|(_, owner)| owner != args.record_type.as_str())
        .map(|(field, _)| {
            FieldViolation::new(field, "the pipeline belongs to another kind of record")
        })
        .collect();
    if violations.is_empty() {
        return Ok(());
    }
    Err(AppError::invalid_fields("invalid pipeline", violations))
}

pub(crate) const STAGE_REQUIRED: &str = "stage_required";

pub(crate) async fn check_stage_kept(
    _ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    if args.mode != WriteMode::Update {
        return Ok(());
    }
    let Some(change) = stage_change(args) else {
        return Ok(());
    };
    if change.from.is_none() || change.to.is_some() {
        return Ok(());
    }
    let Some(mapping) = args
        .registry
        .get(&args.record_type)
        .and_then(|definition| definition.capabilities.stage_mapping())
    else {
        return Ok(());
    };
    Err(AppError::invalid_fields_code(
        STAGE_REQUIRED,
        "a record in a pipeline always has a stage",
        vec![FieldViolation::new(
            mapping.stage_field.as_str(),
            "choose the stage to move the record to; it cannot be left without a stage",
        )],
    ))
}

pub(crate) const COMPLETION_BY_TEAM: &str = "stage_completion_by_team";

pub(crate) async fn check_completion_team(
    ctx: &mut HookCtx<'_>,
    args: &ChangedRecord,
) -> Result<(), AppError> {
    use aphel_sdk::platform::application::access::Authorizer;
    use aphel_sdk::platform::domain::access::Permission;
    let Some(definition) = args.registry.get(&args.record_type) else {
        return Ok(());
    };
    let (Some(mapping), Some(team_column)) = (
        definition.capabilities.stage_mapping(),
        definition.team_column.as_deref(),
    ) else {
        return Ok(());
    };
    if !mapping.completion_by_team
        || ctx.scope.is_system()
        || ctx.scope.require(&Permission::SETTINGS_MANAGE).is_ok()
    {
        return Ok(());
    }
    let stage_field = mapping.stage_field.as_str();
    if args.mode == WriteMode::Create {
        return Ok(());
    }
    let Some(target) = stage_change(args).and_then(|change| change.to) else {
        return Ok(());
    };
    let Some(stage) = PipelineStore::new(ctx.pool.clone())
        .find_stage(target)
        .await?
    else {
        return Ok(());
    };
    if stage.kind == aphel_sdk::workflow::StageKind::Open {
        return Ok(());
    }
    let team_key = definition
        .system_fields
        .iter()
        .find(|field| field.column == team_column)
        .map_or(team_column, |field| field.key.as_str());
    let Some(team) = text_of(field_value(&args.values, team_key)) else {
        return Ok(());
    };
    if ctx
        .scope
        .team_ids()
        .iter()
        .any(|member| member.as_str() == team)
    {
        return Ok(());
    }
    Err(AppError::invalid_fields_code(
        COMPLETION_BY_TEAM,
        "only the responsible team can close this record",
        vec![FieldViolation::new(
            stage_field,
            "only members of the responsible team can move the record to this stage",
        )],
    ))
}

fn missing(values: &serde_json::Map<String, Value>, field: &str) -> bool {
    values.get(field).is_none_or(Value::is_null)
}

pub(crate) async fn fill_stage(
    ctx: &mut HookCtx<'_>,
    mut saving: aphel_kernel::records::SavingRecord,
) -> Result<aphel_kernel::records::SavingRecord, AppError> {
    let Some(definition) = saving.registry.get(&saving.record_type) else {
        return Ok(saving);
    };
    let Some(mapping) = definition.capabilities.stage_mapping() else {
        return Ok(saving);
    };
    let system = |key: &str| {
        definition
            .system_fields
            .iter()
            .any(|field| field.key.as_str() == key)
    };
    if mapping.state_field.is_some()
        || !system(&mapping.stage_field)
        || !system(&mapping.pipeline_field)
    {
        return Ok(saving);
    }
    let entered_at = definition
        .system_fields
        .iter()
        .any(|field| field.key.as_str() == mapping.entered_at_field)
        .then_some(mapping.entered_at_field.as_str());
    let store = PipelineStore::new(ctx.pool.clone());
    let values = &mut saving.draft.values;
    let chosen_stage = uuid_of(values.get(&mapping.stage_field));
    if let Some(stage_id) = chosen_stage {
        if let Some(stage) = store.find_stage(stage_id).await? {
            values.insert(
                mapping.pipeline_field.clone(),
                Value::String(stage.pipeline_id.to_string()),
            );
        }
        if let Some(field) = entered_at
            && missing(values, field)
        {
            values.insert(
                field.to_owned(),
                Value::String(chrono::Utc::now().to_rfc3339()),
            );
        }
        return Ok(saving);
    }
    if saving.draft.mode != WriteMode::Create || !missing(values, &mapping.stage_field) {
        return Ok(saving);
    }
    let record_type = saving.record_type.as_str().to_owned();
    let mut pipeline = match uuid_of(values.get(&mapping.pipeline_field)) {
        Some(id) => store.find_pipeline(id).await?,
        None => store.default_pipeline(&record_type).await?,
    };
    if pipeline.is_none() {
        let scope = aphel_sdk::platform::domain::access::AccessScope::system();
        let system = aphel_kernel::Ctx::from_parts(
            &scope,
            ctx.pool.clone(),
            saving.registry.clone(),
            std::sync::Arc::new(
                aphel_sdk::platform::infrastructure::events::MySqlEventPublisher::new(),
            ),
            std::sync::Arc::new(aphel_sdk::platform::infrastructure::audit::MySqlAuditLog::new()),
        );
        crate::defaults::ensure_default_pipeline(&system, &record_type).await?;
        pipeline = store.default_pipeline(&record_type).await?;
    }
    let Some(pipeline) = pipeline else {
        return Ok(saving);
    };
    let stages = store.list_stages(pipeline.id).await?;
    let Some(stage) = stages
        .iter()
        .find(|stage| stage.is_active && stage.kind == aphel_sdk::workflow::StageKind::Open)
    else {
        return Ok(saving);
    };
    let values = &mut saving.draft.values;
    values.insert(
        mapping.pipeline_field.clone(),
        Value::String(pipeline.id.to_string()),
    );
    values.insert(
        mapping.stage_field.clone(),
        Value::String(stage.id.to_string()),
    );
    if let Some(field) = entered_at
        && missing(values, field)
    {
        values.insert(
            field.to_owned(),
            Value::String(chrono::Utc::now().to_rfc3339()),
        );
    }
    Ok(saving)
}

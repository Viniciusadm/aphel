use std::collections::HashSet;

use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store::{self, Dependency};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::dependencies::{
    DEPENDENCIES_OPEN, DEPENDENCY_ADDED, DEPENDENCY_REMOVED, DependencyWriter,
};
use aphel_sdk::platform::application::fields::CustomFieldPorts;
use aphel_sdk::platform::application::shared::{
    Actor, AuditEntry, AuditLog, DomainEvent, EventPublisher, FieldChange, RecordRef,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::records::RecordAccess;
use aphel_sdk::workflow::{PipelineStage, StageKind, WorkflowReader, WorkflowTraits};

pub(crate) const MAX_DEPENDENCIES: i64 = 50;
const MAX_WALK: usize = 2_000;
pub(crate) const DEPENDENCY_NOT_FOUND: &str = "dependency_not_found";
pub(crate) const DEPENDENCY_CYCLE: &str = "dependency_cycle";
pub(crate) const DEPENDENCY_NOT_STAGED: &str = "dependency_not_staged";
pub(crate) const TOO_MANY_DEPENDENCIES: &str = "too_many_dependencies";

pub(crate) struct Linked {
    pub(crate) dependency: Dependency,
    pub(crate) other: RecordRef,
    pub(crate) title: Option<String>,
    pub(crate) visible: bool,
    pub(crate) stage: Option<PipelineStage>,
}

pub(crate) struct Overview {
    pub(crate) record: RecordRef,
    pub(crate) depends_on: Vec<Linked>,
    pub(crate) dependents: Vec<Linked>,
    pub(crate) open: usize,
}

pub(crate) fn is_open(stage: Option<&PipelineStage>) -> bool {
    stage.is_some_and(|stage| stage.kind == StageKind::Open)
}

pub(crate) async fn accessible(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: &str,
    access: RecordAccess,
) -> Result<RecordRef, AppError> {
    aphel_sdk::records::accessible_record(ctx, record_type, record_id, access).await
}

fn ensure_staged(ctx: &Ctx<'_>, record: &RecordRef) -> Result<(), AppError> {
    let staged = ctx
        .registry()
        .get(&record.record_type)
        .is_some_and(|definition| definition.capabilities.stage_mapping().is_some());
    if staged {
        return Ok(());
    }
    Err(AppError::validation_code(
        DEPENDENCY_NOT_STAGED,
        format!(
            "{} has no stages, so it cannot take part in a dependency",
            record.record_type.as_str()
        ),
    ))
}

async fn creates_cycle(
    tx: &mut Tx,
    record: &RecordRef,
    depends_on: &RecordRef,
) -> Result<bool, AppError> {
    let mut seen: HashSet<RecordRef> = HashSet::from([depends_on.clone()]);
    let mut frontier = vec![depends_on.clone()];
    while !frontier.is_empty() && seen.len() < MAX_WALK {
        let next = store::targets_of(tx, &frontier).await?;
        frontier = Vec::new();
        for target in next {
            if &target == record {
                return Ok(true);
            }
            if seen.insert(target.clone()) {
                frontier.push(target);
            }
        }
    }
    Ok(false)
}

async fn publish(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    action: &str,
    dependency: &Dependency,
) -> Result<(), AppError> {
    let now = ctx.now();
    let actor = Actor::from_scope(ctx.scope);
    let target = json!({
        "record_type": dependency.depends_on.record_type.as_str(),
        "record_id": dependency.depends_on.record_id.to_string(),
    });
    let payload = json!({
        "dependency_id": dependency.id.to_string(),
        "depends_on": target,
    });
    let (old, new) = if action == DEPENDENCY_ADDED {
        (Value::Null, target)
    } else {
        (target, Value::Null)
    };
    ctx.events()
        .publish(
            tx,
            DomainEvent::new(actor.clone(), action, now)
                .with_record(dependency.record.clone())
                .with_payload(payload),
        )
        .await?;
    ctx.audit()
        .record(
            tx,
            AuditEntry::new(actor, action, now)
                .with_record(dependency.record.clone())
                .with_changes(vec![FieldChange {
                    field: "depends_on".to_owned(),
                    old,
                    new,
                }]),
        )
        .await
}

pub(crate) async fn add_in(
    ctx: &Ctx<'_>,
    tx: &mut Tx,
    record: &RecordRef,
    depends_on: &RecordRef,
) -> Result<(), AppError> {
    ensure_staged(ctx, record)?;
    ensure_staged(ctx, depends_on)?;
    if record == depends_on {
        return Err(AppError::validation_code(
            DEPENDENCY_CYCLE,
            "a record cannot depend on itself",
        ));
    }
    if store::count_for(tx, record).await? >= MAX_DEPENDENCIES {
        return Err(AppError::validation_code(
            TOO_MANY_DEPENDENCIES,
            format!("a record can depend on at most {MAX_DEPENDENCIES} records"),
        ));
    }
    if creates_cycle(tx, record, depends_on).await? {
        return Err(AppError::validation_code(
            DEPENDENCY_CYCLE,
            "the other record already depends on this one, directly or through other records",
        ));
    }
    let dependency = Dependency {
        id: Uuid::now_v7(),
        record: record.clone(),
        depends_on: depends_on.clone(),
        created_by: (!ctx.scope.is_system()).then(|| ctx.scope.user_id().to_string()),
        created_at: ctx.now(),
    };
    if store::insert(tx, &dependency).await? {
        publish(ctx, tx, DEPENDENCY_ADDED, &dependency).await?;
    }
    Ok(())
}

pub(crate) async fn add(
    ctx: &Ctx<'_>,
    record: RecordRef,
    depends_on_type: &str,
    depends_on_id: &str,
) -> Result<Overview, AppError> {
    let depends_on = accessible(ctx, depends_on_type, depends_on_id, RecordAccess::Read).await?;
    let mut tx = ctx.begin().await?;
    add_in(ctx, &mut tx, &record, &depends_on).await?;
    tx.commit().await?;
    overview(ctx, record).await
}

pub(crate) async fn remove(ctx: &Ctx<'_>, id: &str) -> Result<(), AppError> {
    let not_found = || AppError::not_found_code(DEPENDENCY_NOT_FOUND, "dependency not found");
    let id = Uuid::parse_str(id.trim()).map_err(|_| not_found())?;
    let dependency = store::find(ctx.pool(), id).await?.ok_or_else(not_found)?;
    accessible(
        ctx,
        dependency.record.record_type.as_str(),
        &dependency.record.record_id.to_string(),
        RecordAccess::Update,
    )
    .await
    .map_err(|_| not_found())?;
    let mut tx = ctx.begin().await?;
    if store::delete(&mut tx, id).await? {
        publish(ctx, &mut tx, DEPENDENCY_REMOVED, &dependency).await?;
    }
    tx.commit().await?;
    Ok(())
}

async fn linked(
    ctx: &Ctx<'_>,
    workflow: &WorkflowReader,
    dependencies: Vec<Dependency>,
    other: impl Fn(&Dependency) -> RecordRef,
) -> Result<Vec<Linked>, AppError> {
    let mut items = Vec::with_capacity(dependencies.len());
    for dependency in dependencies {
        let other = other(&dependency);
        let label = aphel_sdk::records::visible_record_label(
            ctx.pool(),
            ctx.registry(),
            ctx.fields().definitions(),
            ctx.scope,
            &other,
        )
        .await?;
        let stage = workflow
            .record_stage(other.record_type.as_str(), other.record_id)
            .await?;
        items.push(Linked {
            visible: label.is_some(),
            title: label.and_then(|label| label.title),
            stage,
            other,
            dependency,
        });
    }
    Ok(items)
}

pub(crate) async fn overview(ctx: &Ctx<'_>, record: RecordRef) -> Result<Overview, AppError> {
    let workflow = WorkflowReader::of(ctx)?;
    let depends_on = linked(
        ctx,
        &workflow,
        store::depends_on(ctx.pool(), &record).await?,
        |dependency| dependency.depends_on.clone(),
    )
    .await?;
    let dependents = linked(
        ctx,
        &workflow,
        store::dependents(ctx.pool(), &record).await?,
        |dependency| dependency.record.clone(),
    )
    .await?;
    let open = depends_on
        .iter()
        .filter(|item| is_open(item.stage.as_ref()))
        .count();
    Ok(Overview {
        record,
        depends_on,
        dependents,
        open,
    })
}

pub(crate) async fn open_count(
    pool: &Db,
    workflow: &WorkflowReader,
    record: &RecordRef,
    except: Option<&RecordRef>,
) -> Result<usize, AppError> {
    let mut open = 0;
    for dependency in store::depends_on(pool, record).await? {
        if except == Some(&dependency.depends_on) {
            continue;
        }
        let stage = workflow
            .record_stage(
                dependency.depends_on.record_type.as_str(),
                dependency.depends_on.record_id,
            )
            .await?;
        if is_open(stage.as_ref()) {
            open += 1;
        }
    }
    Ok(open)
}

pub(crate) fn open_error(stage_field: &str, open: usize) -> AppError {
    AppError::invalid_fields_code(
        DEPENDENCIES_OPEN,
        "records this one depends on are still open",
        vec![FieldViolation::new(
            stage_field,
            format!("{open} record(s) this one depends on must be done first"),
        )],
    )
}

pub(crate) struct Writer;

#[async_trait]
impl DependencyWriter for Writer {
    async fn add(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        record: &RecordRef,
        depends_on: &RecordRef,
    ) -> Result<(), AppError> {
        add_in(ctx, tx, record, depends_on).await
    }

    async fn depends_on(
        &self,
        ctx: &Ctx<'_>,
        record: &RecordRef,
    ) -> Result<Vec<RecordRef>, AppError> {
        Ok(store::depends_on(ctx.pool(), record)
            .await?
            .into_iter()
            .map(|dependency| dependency.depends_on)
            .collect())
    }

    async fn dependents(
        &self,
        ctx: &Ctx<'_>,
        record: &RecordRef,
    ) -> Result<Vec<RecordRef>, AppError> {
        Ok(store::dependents(ctx.pool(), record)
            .await?
            .into_iter()
            .map(|dependency| dependency.record)
            .collect())
    }
}

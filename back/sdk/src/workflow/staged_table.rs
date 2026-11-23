use std::collections::HashMap;

use aphel_kernel::application::access::Authorizer;
use aphel_kernel::application::fields::EntityDefinition;
use aphel_kernel::application::shared::{
    Actor, AuditEntry, AuditLog, DomainEvent, EventPublisher, RecordRef, RecordType,
};
use aphel_kernel::database::Db;
use aphel_kernel::database::transaction::Tx;
use aphel_kernel::domain::access::Permission;
use async_trait::async_trait;
use serde_json::json;
use uuid::Uuid;

use super::staged_table_store as store;
use super::{
    StageLocation, StageMove, StageUsage, StagedRecordSource, UsageTarget, WorkflowTraits,
};
use crate::{AppError, Ctx};

#[derive(Debug, Clone)]
pub(crate) struct StagedColumns {
    pub(crate) table: String,
    pub(crate) stage: String,
    pub(crate) pipeline: String,
    pub(crate) entered_at: Option<String>,
    pub(crate) deleted: Option<String>,
}

pub struct StagedTable {
    record_type: RecordType,
    event_prefix: String,
    stage_field: String,
    pipeline_field: String,
    columns: StagedColumns,
}

fn column_of(definition: &EntityDefinition, key: &str) -> Option<String> {
    definition
        .system_fields
        .iter()
        .find(|field| field.key.as_str() == key)
        .map(|field| field.column.clone())
}

fn parse(value: &str, column: &str) -> Result<Uuid, AppError> {
    aphel_kernel::infrastructure::repositories::mapper::parse_uuid(value, column)
}

impl StagedTable {
    pub fn of(definition: &EntityDefinition) -> Result<Self, AppError> {
        let mapping = definition.capabilities.stage_mapping().ok_or_else(|| {
            AppError::Configuration(format!("{} has no stage mapping", definition.key))
        })?;
        let column = |key: &str| {
            column_of(definition, key).ok_or_else(|| {
                AppError::Configuration(format!("{} has no field {key}", definition.key))
            })
        };
        Ok(Self {
            record_type: definition.record_type.clone(),
            event_prefix: definition.event_prefix.clone(),
            columns: StagedColumns {
                table: definition.table.clone(),
                stage: column(&mapping.stage_field)?,
                pipeline: column(&mapping.pipeline_field)?,
                entered_at: column_of(definition, &mapping.entered_at_field),
                deleted: definition.deleted_column.clone(),
            },
            stage_field: mapping.stage_field,
            pipeline_field: mapping.pipeline_field,
        })
    }
}

#[async_trait]
impl StagedRecordSource for StagedTable {
    fn record_type(&self) -> RecordType {
        self.record_type.clone()
    }

    async fn stage_counts(
        &self,
        ctx: &Ctx<'_>,
        pipeline_id: Uuid,
    ) -> Result<HashMap<Uuid, u64>, AppError> {
        let definition = ctx.registry().require(self.record_type.as_str())?;
        let Ok(visibility) = ctx.scope.record_filter(&definition.read_permission) else {
            return Ok(HashMap::new());
        };
        let fields = ctx.field_set(ctx.scope, self.record_type.as_str()).await?;
        if [&self.stage_field, &self.pipeline_field].iter().any(|key| {
            fields
                .find_active(key)
                .is_none_or(|field| field.is_hidden())
        }) {
            return Ok(HashMap::new());
        }
        let column = format!("{}.{}", self.columns.table, self.columns.stage);
        store::stage_counts(
            ctx.pool(),
            ctx.scope,
            definition,
            &visibility,
            &self.columns,
            pipeline_id,
        )
        .await?
        .into_iter()
        .map(|(id, count)| {
            Ok((
                parse(&id, &column)?,
                u64::try_from(count).unwrap_or_default(),
            ))
        })
        .collect()
    }

    async fn usage(&self, pool: &Db, target: UsageTarget) -> Result<StageUsage, AppError> {
        let (by_pipeline, id) = match target {
            UsageTarget::Stage(id) => (false, id),
            UsageTarget::Pipeline(id) => (true, id),
        };
        let (total, active) = store::usage(pool, &self.columns, by_pipeline, id).await?;
        Ok(StageUsage {
            total: u64::try_from(total).unwrap_or_default(),
            active,
        })
    }

    async fn location(&self, pool: &Db, id: Uuid) -> Result<Option<StageLocation>, AppError> {
        let Some((Some(pipeline), Some(stage))) = store::location(pool, &self.columns, id).await?
        else {
            return Ok(None);
        };
        Ok(Some(StageLocation {
            pipeline_id: parse(&pipeline, &self.columns.pipeline)?,
            stage_id: parse(&stage, &self.columns.stage)?,
        }))
    }

    async fn move_records(
        &self,
        ctx: &Ctx<'_>,
        tx: &mut Tx,
        movement: &StageMove,
    ) -> Result<u64, AppError> {
        ctx.scope.require(&Permission::SETTINGS_MANAGE)?;
        let rows = store::lock_stage(tx, &self.columns, movement.from.id).await?;
        if rows.is_empty() {
            return Ok(0);
        }
        let now = ctx.now();
        store::move_stage(
            tx,
            &self.columns,
            movement.from.id,
            movement.to.id,
            movement.target_pipeline_id,
            now.naive_utc(),
        )
        .await?;
        let stage_changed = format!("{}.stage_changed", self.event_prefix);
        let pipeline_changed = format!("{}.pipeline_changed", self.event_prefix);
        for (id, deleted) in &rows {
            if *deleted {
                continue;
            }
            let record = RecordRef::new(self.record_type.clone(), parse(id, "id")?);
            let actor = Actor::from_scope(ctx.scope);
            ctx.audit()
                .record(
                    tx,
                    AuditEntry::new(actor.clone(), &stage_changed, now).with_record(record.clone()),
                )
                .await?;
            ctx.events()
                .publish(
                    tx,
                    DomainEvent::new(actor.clone(), &stage_changed, now)
                        .with_record(record.clone())
                        .with_payload(json!({
                            "from": movement.from,
                            "to": movement.to,
                            "stage_entered_at": now.to_rfc3339_opts(chrono::SecondsFormat::Micros, true),
                        })),
                )
                .await?;
            if let Some((from, to)) = &movement.pipelines {
                ctx.events()
                    .publish(
                        tx,
                        DomainEvent::new(actor, &pipeline_changed, now)
                            .with_record(record)
                            .with_payload(json!({
                                "from": from,
                                "to": to,
                                "from_stage": movement.from,
                                "to_stage": movement.to,
                            })),
                    )
                    .await?;
            }
        }
        Ok(rows.len() as u64)
    }
}

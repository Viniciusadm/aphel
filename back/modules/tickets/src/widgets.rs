use std::collections::HashMap;
use std::sync::Mutex;

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::store;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::ai::{AiCallOptions, AiMessage, AiRequest, AiTask, AiTier};
use aphel_sdk::dashboard::aggregate::{count_at, run};
use aphel_sdk::dashboard::settings::{SettingsReader, invalid_settings};
use aphel_sdk::dashboard::{
    DashboardPorts, DashboardRepository, SubjectKind, WidgetContext, WidgetProvider, WidgetSize,
};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::RecordQueryPorts;
use aphel_sdk::platform::application::query::{
    ArchivedFilter, Filter, FilterOperator, RecordQuery, RecordQueryEngine, SortSpec,
};
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::platform::domain::access::{AccessScope, Permission};
use aphel_sdk::platform::tenancy::TenantLocal;
use aphel_sdk::sla::{LEVEL_BREACHED, LEVEL_CRITICAL, LEVEL_WARNING, SlaClockView, level_rank};
use aphel_sdk::tickets::{KIND_INTERNAL, READ, TICKET};
use aphel_sdk::workflow::WorkflowReader;

pub(crate) const BRIEF_TASK: &str = "tickets.operations_brief";
pub(crate) const BRIEF_AI_TASK: AiTask = AiTask::new(
    BRIEF_TASK,
    AiTier::Fast,
    "Situação da operação no painel",
    "Operations status on boards",
);
const CATEGORY: &str = "service_desk";
const MAX_OPEN: u64 = 2000;
const MAX_CLOCKS: u32 = 1000;
const BRIEF_TTL_SECONDS: i64 = 600;

fn read() -> Permission {
    Permission::from_static(READ)
}

fn open_conditions<P: DashboardPorts>(context: &WidgetContext<'_, P>) -> Vec<Filter> {
    let mut conditions = vec![
        Filter::condition("resolved_at", FilterOperator::IsEmpty, Value::Null),
        Filter::condition("closed_at", FilterOperator::IsEmpty, Value::Null),
    ];
    match &context.subject {
        Some(subject) if subject.kind == SubjectKind::Team => conditions.push(Filter::condition(
            "team_id",
            FilterOperator::Eq,
            json!(subject.id),
        )),
        Some(subject) => conditions.push(Filter::condition(
            "owner_id",
            FilterOperator::Eq,
            json!(subject.id),
        )),
        None => {}
    }
    conditions
}

fn filter_json(conditions: &[Filter]) -> Value {
    serde_json::to_value(Filter::and(conditions.to_vec())).unwrap_or(Value::Null)
}

async fn visible_ids<P: DashboardPorts>(
    context: &WidgetContext<'_, P>,
    mut conditions: Vec<Filter>,
    ids: Option<&[Uuid]>,
    limit: u64,
) -> Result<Vec<Uuid>, AppError> {
    if let Some(ids) = ids {
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        conditions.push(Filter::condition(
            "id",
            FilterOperator::In,
            json!(ids.iter().map(ToString::to_string).collect::<Vec<_>>()),
        ));
    }
    Ok(RecordQueryEngine::new(context.ports.query())
        .query(
            context.scope,
            TICKET,
            RecordQuery {
                filter: Some(Filter::and(conditions)),
                sort: vec![SortSpec::asc("number")],
                search: None,
                archived: ArchivedFilter::Exclude,
                window: ListWindow { offset: 0, limit },
            },
        )
        .await?
        .items)
}

async fn clocks<P: DashboardPorts>(
    context: &WidgetContext<'_, P>,
) -> Result<Vec<SlaClockView>, AppError> {
    match aphel_sdk::sla::reader(context.ports.services()) {
        Some(reader) => {
            reader
                .running(context.ports.pool(), TICKET, MAX_CLOCKS)
                .await
        }
        None => Ok(Vec::new()),
    }
}

fn worst_clock(clocks: &[SlaClockView]) -> HashMap<Uuid, SlaClockView> {
    let mut worst: HashMap<Uuid, SlaClockView> = HashMap::new();
    for clock in clocks {
        let replace = worst.get(&clock.record_id).is_none_or(|current| {
            (level_rank(&clock.level), std::cmp::Reverse(clock.due_at))
                > (
                    level_rank(&current.level),
                    std::cmp::Reverse(current.due_at),
                )
        });
        if replace {
            worst.insert(clock.record_id, clock.clone());
        }
    }
    worst
}

struct Levels {
    breached: u64,
    critical: u64,
    warning: u64,
}

fn count_levels<'a>(clocks: impl Iterator<Item = &'a SlaClockView>) -> Levels {
    let mut levels = Levels {
        breached: 0,
        critical: 0,
        warning: 0,
    };
    for clock in clocks {
        match clock.level.as_str() {
            LEVEL_BREACHED => levels.breached += 1,
            LEVEL_CRITICAL => levels.critical += 1,
            LEVEL_WARNING => levels.warning += 1,
            _ => {}
        }
    }
    levels
}

struct Names {
    users: HashMap<String, String>,
    teams: HashMap<String, String>,
}

async fn names<P: DashboardPorts>(context: &WidgetContext<'_, P>) -> Result<Names, AppError> {
    let directory = context.ports.dashboard().subject_directory().await?;
    Ok(Names {
        users: directory
            .users
            .into_iter()
            .map(|user| (user.id.as_str().to_owned(), user.display_name))
            .collect(),
        teams: directory
            .teams
            .into_iter()
            .map(|team| (team.id.as_str().to_owned(), team.name))
            .collect(),
    })
}

pub(crate) struct QueueWidget;

#[async_trait]
impl<P> WidgetProvider<P> for QueueWidget
where
    P: DashboardPorts,
{
    fn key(&self) -> &str {
        "tickets_queue"
    }
    fn title(&self) -> &str {
        "Fila de chamados"
    }
    fn category(&self) -> &str {
        CATEGORY
    }
    fn required_permissions(&self) -> Vec<Permission> {
        vec![read()]
    }
    fn uses_period(&self) -> bool {
        false
    }
    fn display_safe(&self) -> bool {
        true
    }
    fn default_size(&self) -> WidgetSize {
        WidgetSize::Large
    }

    async fn data(
        &self,
        context: &WidgetContext<'_, P>,
        _settings: &Value,
    ) -> Result<Value, AppError> {
        let conditions = open_conditions(context);
        let by_stage = run(
            context,
            json!({
                "record_type": TICKET,
                "filter": filter_json(&conditions),
                "group_by": [{ "field": "stage_id" }],
                "metrics": [{ "fn": "count" }],
                "sort": [{ "key": "count", "direction": "desc" }],
                "limit": 50,
            }),
        )
        .await?;
        let mut unassigned_conditions = conditions.clone();
        unassigned_conditions.push(Filter::condition(
            "owner_id",
            FilterOperator::IsEmpty,
            Value::Null,
        ));
        let unassigned = run(
            context,
            json!({
                "record_type": TICKET,
                "filter": filter_json(&unassigned_conditions),
                "metrics": [{ "fn": "count" }],
            }),
        )
        .await?;
        let mut internal_conditions = conditions.clone();
        internal_conditions.push(Filter::condition(
            "kind",
            FilterOperator::Eq,
            json!(KIND_INTERNAL),
        ));
        let internal = run(
            context,
            json!({
                "record_type": TICKET,
                "filter": filter_json(&internal_conditions),
                "metrics": [{ "fn": "count" }],
            }),
        )
        .await?;
        let worst = worst_clock(&clocks(context).await?);
        let ids: Vec<Uuid> = worst.keys().copied().collect();
        let visible = visible_ids(context, conditions, Some(&ids), MAX_OPEN).await?;
        let levels = count_levels(visible.iter().filter_map(|id| worst.get(id)));
        let workflow =
            WorkflowReader::new(context.ports.pool().clone(), context.ports.services()).ok();
        let mut stages = Vec::with_capacity(by_stage.rows.len());
        for row in &by_stage.rows {
            let group = row.groups.first();
            let mut name = group.and_then(|group| group.label.clone());
            if let (None, Some(workflow), Some(id)) = (
                &name,
                &workflow,
                group
                    .and_then(|group| group.value.as_deref())
                    .and_then(|id| Uuid::parse_str(id).ok()),
            ) {
                name = workflow.find_stage(id).await?.map(|stage| stage.name);
            }
            stages.push(json!({ "name": name, "count": count_at(&row.values, 0) }));
        }
        Ok(json!({
            "open": count_at(&by_stage.totals, 0),
            "unassigned": count_at(&unassigned.totals, 0),
            "internal": count_at(&internal.totals, 0),
            "breached": levels.breached,
            "critical": levels.critical,
            "warning": levels.warning,
            "stages": stages,
        }))
    }
}

pub(crate) struct ByTeamWidget;

#[async_trait]
impl<P> WidgetProvider<P> for ByTeamWidget
where
    P: DashboardPorts,
{
    fn key(&self) -> &str {
        "tickets_by_team"
    }
    fn title(&self) -> &str {
        "Chamados por setor"
    }
    fn category(&self) -> &str {
        CATEGORY
    }
    fn required_permissions(&self) -> Vec<Permission> {
        vec![read()]
    }
    fn uses_period(&self) -> bool {
        false
    }
    fn display_safe(&self) -> bool {
        true
    }
    fn default_size(&self) -> WidgetSize {
        WidgetSize::Large
    }

    async fn data(
        &self,
        context: &WidgetContext<'_, P>,
        _settings: &Value,
    ) -> Result<Value, AppError> {
        let conditions = open_conditions(context);
        let ids = visible_ids(context, conditions, None, MAX_OPEN).await?;
        let rows = store::board_rows(context.ports.pool(), &ids).await?;
        let worst = worst_clock(&clocks(context).await?);
        let names = names(context).await?;
        let mut teams: HashMap<Option<Uuid>, (u64, u64, Vec<&SlaClockView>, DateTime<Utc>)> =
            HashMap::new();
        for row in &rows {
            let entry = teams
                .entry(row.team_id)
                .or_insert((0, 0, Vec::new(), row.created_at));
            entry.0 += 1;
            if row.owner_id.is_none() {
                entry.1 += 1;
            }
            if let Some(clock) = worst.get(&row.id) {
                entry.2.push(clock);
            }
            entry.3 = entry.3.min(row.created_at);
        }
        let mut result: Vec<Value> = teams
            .into_iter()
            .map(|(team, (open, unassigned, clocks, oldest))| {
                let levels = count_levels(clocks.into_iter());
                json!({
                    "team_id": team,
                    "team": team.and_then(|id| names.teams.get(&id.to_string()).cloned()),
                    "open": open,
                    "unassigned": unassigned,
                    "breached": levels.breached,
                    "critical": levels.critical,
                    "warning": levels.warning,
                    "oldest_hours": (context.now - oldest).num_hours().max(0),
                })
            })
            .collect();
        result.sort_by_key(|team| {
            std::cmp::Reverse((
                team["breached"].as_u64().unwrap_or(0),
                team["critical"].as_u64().unwrap_or(0),
                team["open"].as_u64().unwrap_or(0),
            ))
        });
        Ok(json!({ "teams": result }))
    }
}

pub(crate) struct AttentionWidget;

fn attention_settings(settings: &Value) -> Result<(u64, Value), Vec<FieldViolation>> {
    let mut reader = SettingsReader::new(settings)?;
    let limit = reader.integer("limit", 10, 3, 30);
    let normalized = reader.finish()?;
    Ok((u64::try_from(limit).unwrap_or(10), normalized))
}

#[async_trait]
impl<P> WidgetProvider<P> for AttentionWidget
where
    P: DashboardPorts,
{
    fn key(&self) -> &str {
        "tickets_attention"
    }
    fn title(&self) -> &str {
        "Chamados em atenção"
    }
    fn category(&self) -> &str {
        CATEGORY
    }
    fn required_permissions(&self) -> Vec<Permission> {
        vec![read()]
    }
    fn uses_period(&self) -> bool {
        false
    }
    fn display_safe(&self) -> bool {
        true
    }
    fn default_size(&self) -> WidgetSize {
        WidgetSize::Large
    }
    fn default_settings(&self) -> Value {
        json!({ "limit": 10 })
    }
    fn normalize_settings(&self, settings: &Value) -> Result<Value, Vec<FieldViolation>> {
        attention_settings(settings).map(|(_, normalized)| normalized)
    }

    async fn data(
        &self,
        context: &WidgetContext<'_, P>,
        settings: &Value,
    ) -> Result<Value, AppError> {
        let (limit, _) = attention_settings(settings).map_err(invalid_settings)?;
        let conditions = open_conditions(context);
        let worst = worst_clock(&clocks(context).await?);
        let mut ranked: Vec<&SlaClockView> = worst.values().collect();
        ranked.sort_by_key(|clock| (std::cmp::Reverse(level_rank(&clock.level)), clock.due_at));
        let candidates: Vec<Uuid> = ranked.iter().map(|clock| clock.record_id).collect();
        let mut ids = visible_ids(context, conditions.clone(), Some(&candidates), MAX_OPEN).await?;
        ids.sort_by_key(|id| candidates.iter().position(|candidate| candidate == id));
        ids.truncate(usize::try_from(limit).unwrap_or(10));
        if (ids.len() as u64) < limit {
            let extra = visible_ids(context, conditions, None, limit * 3).await?;
            for id in extra {
                if ids.len() as u64 >= limit {
                    break;
                }
                if !ids.contains(&id) {
                    ids.push(id);
                }
            }
        }
        let rows = store::board_rows(context.ports.pool(), &ids).await?;
        let blocked: HashMap<Uuid, u64> = store::open_children(context.ports.pool(), &ids)
            .await?
            .into_iter()
            .collect();
        let names = names(context).await?;
        let catalog = aphel_sdk::service_catalog::catalog_in(context.ports.services());
        let workflow =
            WorkflowReader::new(context.ports.pool().clone(), context.ports.services()).ok();
        let organizations = organization_names(context, &rows).await?;
        let mut items = Vec::with_capacity(ids.len());
        for id in &ids {
            let Some(row) = rows.iter().find(|row| row.id == *id) else {
                continue;
            };
            let service = match (&catalog, row.service_id) {
                (Some(catalog), Some(service)) => catalog
                    .find(context.ports.pool(), service)
                    .await?
                    .map(|service| service.name),
                _ => None,
            };
            let stage = match (&workflow, row.stage_id) {
                (Some(workflow), Some(stage)) => {
                    workflow.find_stage(stage).await?.map(|stage| stage.name)
                }
                _ => None,
            };
            let clock = worst.get(id);
            items.push(json!({
                "number": row.number,
                "subject": row.subject,
                "channel": row.channel,
                "kind": row.kind,
                "organization": row.organization_id.and_then(|organization| organizations.get(&organization).cloned()),
                "service": service,
                "team": row.team_id.and_then(|team| names.teams.get(&team.to_string()).cloned()),
                "owner": row.owner_id.and_then(|owner| names.users.get(&owner.to_string()).cloned()),
                "stage": stage,
                "priority": row.priority,
                "level": clock.map(|clock| clock.level.clone()),
                "due_at": clock.map(|clock| clock.due_at),
                "paused": clock.is_some_and(|clock| clock.paused),
                "blocked_by": blocked.get(id).copied().unwrap_or(0),
                "age_hours": (context.now - row.created_at).num_hours().max(0),
                "age_minutes": (context.now - row.created_at).num_minutes().max(0),
            }));
        }
        Ok(json!({ "items": items }))
    }
}

async fn organization_names<P: DashboardPorts>(
    context: &WidgetContext<'_, P>,
    rows: &[store::BoardRow],
) -> Result<HashMap<Uuid, String>, AppError> {
    let ids: Vec<Uuid> = rows.iter().filter_map(|row| row.organization_id).collect();
    if ids.is_empty() {
        return Ok(HashMap::new());
    }
    let registry = context.ports.query().registry();
    let Some(record_type) = registry
        .get(&RecordType::from_static(TICKET))
        .and_then(|definition| definition.system_field_by_key("organization_id"))
        .and_then(|field| field.config.target_record_type.clone())
        .and_then(|target| RecordType::parse(target).ok())
        .filter(|target| registry.get(target).is_some())
    else {
        return Ok(HashMap::new());
    };
    let labels = aphel_sdk::records::visible_record_labels(
        context.ports.pool(),
        &std::sync::Arc::new(registry.clone()),
        context.ports.query().definitions(),
        context.scope,
        &record_type,
        &ids,
    )
    .await?;
    Ok(labels
        .into_iter()
        .filter_map(|(id, label)| label.display().map(|name| (id, name)))
        .collect())
}

pub(crate) struct BriefWidget;

type BriefCache = Mutex<HashMap<String, (DateTime<Utc>, Option<String>)>>;
static BRIEFS: TenantLocal<BriefCache> = TenantLocal::new(|| Mutex::new(HashMap::new()));

fn alerts(teams: &[Value]) -> Vec<Value> {
    let mut alerts = Vec::new();
    for team in teams {
        let name = &team["team"];
        let breached = team["breached"].as_u64().unwrap_or(0);
        let critical = team["critical"].as_u64().unwrap_or(0);
        let unassigned = team["unassigned"].as_u64().unwrap_or(0);
        let open = team["open"].as_u64().unwrap_or(0);
        if breached > 0 {
            alerts.push(json!({ "kind": "breached", "team": name, "count": breached }));
        }
        if critical > 0 {
            alerts.push(json!({ "kind": "critical", "team": name, "count": critical }));
        }
        if unassigned >= 3 && unassigned * 2 >= open {
            alerts.push(
                json!({ "kind": "unassigned", "team": name, "count": unassigned, "open": open }),
            );
        }
    }
    let loads: Vec<(&Value, u64)> = teams
        .iter()
        .map(|team| (&team["team"], team["open"].as_u64().unwrap_or(0)))
        .collect();
    if let (Some(max), Some(min)) = (
        loads.iter().max_by_key(|load| load.1),
        loads.iter().min_by_key(|load| load.1),
    ) && loads.len() > 1
        && max.1 >= 10
        && max.1 >= min.1.saturating_mul(3)
    {
        alerts.push(json!({
            "kind": "imbalance",
            "team": max.0,
            "count": max.1,
            "other_team": min.0,
            "other_count": min.1,
        }));
    }
    alerts.truncate(8);
    alerts
}

async fn ai_summary(numbers: &Value) -> Option<String> {
    let runtime = aphel_sdk::runtime().ok()?;
    let scope = AccessScope::system();
    let ctx = runtime.ctx(&scope).await.ok()?;
    let gateway = aphel_sdk::ai::gateway(&ctx).ok()?;
    let outcome = gateway
        .complete(
            &ctx,
            AiCallOptions::task(BRIEF_TASK),
            AiRequest::new(
                "Você resume a situação de uma central de serviços para um painel de TV. Use só os números recebidos. \
                 Escreva em português, no máximo 3 frases curtas, apontando acúmulos, atrasos, gargalos e sugestões de redistribuição. \
                 Não invente dados nem cite pessoas.",
                vec![AiMessage::user(numbers.to_string())],
                300,
            )
            .temperature(0.2),
        )
        .await
        .ok()?;
    Some(outcome.response.text.trim().to_owned()).filter(|text| !text.is_empty())
}

#[async_trait]
impl<P> WidgetProvider<P> for BriefWidget
where
    P: DashboardPorts,
{
    fn key(&self) -> &str {
        "tickets_operations_brief"
    }
    fn title(&self) -> &str {
        "Situação da operação"
    }
    fn category(&self) -> &str {
        CATEGORY
    }
    fn required_permissions(&self) -> Vec<Permission> {
        vec![read()]
    }
    fn uses_period(&self) -> bool {
        false
    }
    fn display_safe(&self) -> bool {
        true
    }
    fn default_size(&self) -> WidgetSize {
        WidgetSize::Medium
    }

    async fn data(
        &self,
        context: &WidgetContext<'_, P>,
        settings: &Value,
    ) -> Result<Value, AppError> {
        let teams = ByTeamWidget.data(context, settings).await?;
        let teams: Vec<Value> = teams["teams"].as_array().cloned().unwrap_or_default();
        let alerts = alerts(&teams);
        let numbers: Vec<Value> = teams
            .iter()
            .map(|team| {
                json!({
                    "setor": team["team"],
                    "abertos": team["open"],
                    "sem_responsavel": team["unassigned"],
                    "vencidos": team["breached"],
                    "criticos": team["critical"],
                    "atencao": team["warning"],
                    "mais_antigo_horas": team["oldest_hours"],
                })
            })
            .collect();
        let key = format!(
            "{}:{}",
            context
                .subject
                .as_ref()
                .map_or("all", |subject| subject.id.as_str()),
            serde_json::to_string(&numbers).unwrap_or_default()
        );
        let cache = BRIEFS.get();
        let cached = cache.as_ref().and_then(|cache| {
            cache
                .lock()
                .ok()?
                .get(&key)
                .filter(|(at, _)| (context.now - *at).num_seconds() < BRIEF_TTL_SECONDS)
                .map(|(_, text)| text.clone())
        });
        let summary = match cached {
            Some(text) => text,
            None => {
                let text = ai_summary(&json!({ "setores": numbers })).await;
                if let Some(cache) = &cache
                    && let Ok(mut cache) = cache.lock()
                {
                    cache
                        .retain(|_, (at, _)| (context.now - *at).num_seconds() < BRIEF_TTL_SECONDS);
                    cache.insert(key, (context.now, text.clone()));
                }
                text
            }
        };
        Ok(json!({ "summary": summary, "alerts": alerts, "generated_at": context.now }))
    }
}

pub(crate) struct TicketPendingSource;

struct PendingSettings {
    only_mine: bool,
    limit: usize,
}

fn pending_settings(settings: &Value) -> Result<PendingSettings, Vec<FieldViolation>> {
    let mut reader = SettingsReader::new(settings)?;
    reader.integer("stale_days", 14, 1, 365);
    let only_mine = reader.boolean("only_mine", true);
    let limit = reader.integer("limit", 5, 1, 20);
    reader.finish()?;
    Ok(PendingSettings {
        only_mine,
        limit: usize::try_from(limit).unwrap_or(5),
    })
}

#[async_trait]
impl aphel_sdk::dashboard::DashboardSource for TicketPendingSource {
    fn key(&self) -> &str {
        "tickets.pending"
    }
    fn collection(&self) -> &str {
        "pending"
    }
    fn available(&self, scope: &AccessScope) -> bool {
        scope.filter_for(&read()).is_some()
    }
    async fn data(
        &self,
        context: &WidgetContext<'_, aphel_sdk::dashboard::WidgetPorts>,
        settings: &Value,
    ) -> Result<Value, AppError> {
        let settings = pending_settings(settings).map_err(invalid_settings)?;
        let mine = settings.only_mine && context.subject.is_none();
        let mut conditions = open_conditions(context);
        if mine {
            conditions.push(Filter::condition(
                "owner_id",
                FilterOperator::Eq,
                json!("me"),
            ));
        }
        let mut ids = visible_ids(context, conditions, None, MAX_OPEN).await?;
        let total = ids.len();
        let worst = worst_clock(&clocks(context).await?);
        ids.sort_by_key(|id| match worst.get(id) {
            Some(clock) => (
                0,
                std::cmp::Reverse(level_rank(&clock.level)),
                Some(clock.due_at),
            ),
            None => (1, std::cmp::Reverse(0), None),
        });
        ids.truncate(settings.limit);
        let rows = store::board_rows(context.ports.pool(), &ids).await?;
        let organizations = organization_names(context, &rows).await?;
        let workflow =
            WorkflowReader::new(context.ports.pool().clone(), context.ports.services()).ok();
        let mut items = Vec::with_capacity(ids.len());
        for id in &ids {
            let Some(row) = rows.iter().find(|row| row.id == *id) else {
                continue;
            };
            let stage = match (&workflow, row.stage_id) {
                (Some(workflow), Some(stage)) => {
                    workflow.find_stage(stage).await?.map(|stage| stage.name)
                }
                _ => None,
            };
            let clock = worst.get(id);
            items.push(json!({
                "id": row.id.to_string(),
                "number": row.number,
                "subject": row.subject,
                "priority": row.priority,
                "stage": stage,
                "organization_id": row.organization_id.map(|id| id.to_string()),
                "kind": row.kind,
                "organization": row.organization_id.and_then(|id| organizations.get(&id).cloned()),
                "level": clock.map(|clock| clock.level.clone()),
                "due_at": clock.map(|clock| clock.due_at),
                "paused": clock.is_some_and(|clock| clock.paused),
                "age_minutes": (context.now - row.created_at).num_minutes().max(0),
            }));
        }
        Ok(json!({ "mine": mine, "open": { "count": total, "items": items } }))
    }
}

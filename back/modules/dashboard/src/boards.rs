use std::collections::HashSet;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::engine::{LayoutSubject, SubjectKind, WidgetRegistry};
use crate::layout::{DashboardLayout, LayoutPeriod, LayoutWidget, SubjectQuery, WidgetDataQuery};
use crate::repository::MySqlDashboardPorts;
use crate::service::{self, WidgetData};
use crate::store::{self, BoardWriteError, StoredBoard};
use aphel_kernel::context::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_kernel::records::{RecordMutation, publish_mutation};
use aphel_sdk::platform::application::access::{Authorizer, PERMISSION_DENIED};
use aphel_sdk::platform::application::shared::{FieldChange, RecordRef, RecordType};
use aphel_sdk::platform::domain::access::{AccessScope, Permission};

pub(crate) const MANAGE_BOARDS: &str = "dashboard.manage_boards";
pub(crate) const BOARD_RECORD_TYPE: &str = "dashboard.board";
pub(crate) const BOARD_CREATED: &str = "dashboard_board.created";
pub(crate) const BOARD_UPDATED: &str = "dashboard_board.updated";
pub(crate) const BOARD_DELETED: &str = "dashboard_board.deleted";
pub(crate) const BOARD_NOT_FOUND: &str = "dashboard_board_not_found";
pub(crate) const BOARD_NAME_TAKEN: &str = "dashboard_board_name_taken";
const MAX_PAGES: usize = 10;
const MAX_PAGE_WIDGETS: usize = 12;
const MAX_DEVICES: usize = 50;
const ROTATION: (u16, u16) = (5, 3600);
const REFRESH: (u16, u16) = (10, 3600);

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub(crate) struct BoardPage {
    pub(crate) id: String,
    #[serde(default)]
    pub(crate) title: String,
    #[serde(default)]
    pub(crate) widgets: Vec<LayoutWidget>,
}

#[derive(Debug, Clone, PartialEq)]
pub(crate) struct Board {
    pub(crate) id: Uuid,
    pub(crate) name: String,
    pub(crate) team_id: Option<Uuid>,
    pub(crate) period: LayoutPeriod,
    pub(crate) pages: Vec<BoardPage>,
    pub(crate) rotation_seconds: u16,
    pub(crate) refresh_seconds: u16,
    pub(crate) devices: Vec<Uuid>,
    pub(crate) updated_at: chrono::DateTime<chrono::Utc>,
}

#[derive(Debug, Clone)]
pub(crate) struct BoardInput {
    pub(crate) name: String,
    pub(crate) team_id: Option<String>,
    pub(crate) period: LayoutPeriod,
    pub(crate) pages: Vec<BoardPage>,
    pub(crate) rotation_seconds: u16,
    pub(crate) refresh_seconds: u16,
    pub(crate) devices: Vec<String>,
}

type Widgets = WidgetRegistry<MySqlDashboardPorts>;

fn not_found() -> AppError {
    AppError::not_found_code(BOARD_NOT_FOUND, "dashboard board not found")
}

fn manage() -> Permission {
    Permission::from_static(MANAGE_BOARDS)
}

fn device_of(scope: &AccessScope) -> Option<&str> {
    scope.api_token_id()
}

fn board_of(stored: StoredBoard) -> Board {
    Board {
        id: stored.id,
        name: stored.name,
        team_id: stored.team_id,
        period: serde_json::from_value(stored.period).unwrap_or_default(),
        pages: serde_json::from_value(stored.pages).unwrap_or_default(),
        rotation_seconds: stored.rotation_seconds,
        refresh_seconds: stored.refresh_seconds,
        devices: stored.devices,
        updated_at: stored.updated_at,
    }
}

fn visible_to(scope: &AccessScope, board: &Board) -> bool {
    match device_of(scope) {
        Some(device) => board.devices.iter().any(|id| id.to_string() == device),
        None => true,
    }
}

fn shown_widgets(registry: &Widgets, scope: &AccessScope, mut board: Board) -> Board {
    let device = device_of(scope).is_some();
    for page in &mut board.pages {
        page.widgets.retain(|widget| {
            registry.get(&widget.key).is_some_and(|provider| {
                provider.is_available(scope) && (!device || provider.display_safe())
            })
        });
    }
    if device {
        board.devices.clear();
    }
    board
}

pub(crate) async fn list(ctx: &Ctx<'_>) -> Result<Vec<Board>, AppError> {
    let registry = Widgets::builtin();
    let stored = match device_of(ctx.scope) {
        Some(device) => store::device_boards(ctx.pool(), device).await?,
        None => store::list_boards(ctx.pool()).await?,
    };
    Ok(stored
        .into_iter()
        .map(board_of)
        .map(|board| shown_widgets(&registry, ctx.scope, board))
        .collect())
}

async fn load(ctx: &Ctx<'_>, id: Uuid) -> Result<Board, AppError> {
    store::find_board(ctx.pool(), id)
        .await?
        .map(board_of)
        .filter(|board| visible_to(ctx.scope, board))
        .ok_or_else(not_found)
}

pub(crate) async fn get(ctx: &Ctx<'_>, id: Uuid) -> Result<Board, AppError> {
    Ok(shown_widgets(
        &Widgets::builtin(),
        ctx.scope,
        load(ctx, id).await?,
    ))
}

struct ValidBoard {
    name: String,
    team_id: Option<Uuid>,
    period: LayoutPeriod,
    pages: Vec<BoardPage>,
    devices: Vec<Uuid>,
}

fn validate(
    ctx: &Ctx<'_>,
    input: BoardInput,
    subjects: &crate::engine::SubjectOptions,
) -> Result<ValidBoard, AppError> {
    let registry = Widgets::builtin();
    let mut violations = Vec::new();
    let name = input.name.trim().to_owned();
    if name.is_empty() || name.chars().count() > 120 {
        violations.push(FieldViolation::new("name", "use de 1 a 120 caracteres"));
    }
    let team_id = match input
        .team_id
        .as_deref()
        .map(str::trim)
        .filter(|id| !id.is_empty())
    {
        None => None,
        Some(id) => match subjects.resolve(SubjectKind::Team, id) {
            Some(_) => Uuid::parse_str(id).ok(),
            None => {
                violations.push(FieldViolation::new(
                    "team_id",
                    "equipe inexistente ou sem acesso",
                ));
                None
            }
        },
    };
    if !(ROTATION.0..=ROTATION.1).contains(&input.rotation_seconds) {
        violations.push(FieldViolation::new(
            "rotation_seconds",
            format!("use de {} a {} segundos", ROTATION.0, ROTATION.1),
        ));
    }
    if !(REFRESH.0..=REFRESH.1).contains(&input.refresh_seconds) {
        violations.push(FieldViolation::new(
            "refresh_seconds",
            format!("use de {} a {} segundos", REFRESH.0, REFRESH.1),
        ));
    }
    if input.pages.is_empty() || input.pages.len() > MAX_PAGES {
        violations.push(FieldViolation::new(
            "pages",
            format!("use de 1 a {MAX_PAGES} páginas"),
        ));
    }
    let subject = team_id.map(|id| LayoutSubject {
        kind: SubjectKind::Team,
        id: id.to_string(),
    });
    let mut period = input.period.clone();
    let mut pages = Vec::with_capacity(input.pages.len());
    let mut page_ids = HashSet::new();
    let mut widget_ids = HashSet::new();
    for (index, page) in input.pages.into_iter().enumerate() {
        let path = format!("pages.{index}");
        if page.id.trim().is_empty() || page.id.len() > 64 || !page_ids.insert(page.id.clone()) {
            violations.push(FieldViolation::new(
                format!("{path}.id"),
                "cada página precisa de um id único",
            ));
        }
        if page.title.chars().count() > 80 {
            violations.push(FieldViolation::new(
                format!("{path}.title"),
                "use até 80 caracteres",
            ));
        }
        if page.widgets.len() > MAX_PAGE_WIDGETS {
            violations.push(FieldViolation::new(
                format!("{path}.widgets"),
                format!("use até {MAX_PAGE_WIDGETS} widgets por página"),
            ));
        }
        for widget in &page.widgets {
            if !widget_ids.insert(widget.id.clone()) {
                violations.push(FieldViolation::new(
                    format!("{path}.widgets"),
                    "o id de cada widget precisa ser único no painel",
                ));
            }
        }
        match service::validate_layout(
            ctx,
            &registry,
            subjects,
            DashboardLayout {
                widgets: page.widgets,
                period: input.period.clone(),
                subject: subject.clone(),
                compare_to_previous: false,
            },
        ) {
            Ok(layout) => {
                period = layout.period;
                pages.push(BoardPage {
                    id: page.id,
                    title: page.title.trim().to_owned(),
                    widgets: layout.widgets,
                });
            }
            Err(AppError::InvalidFields { fields, .. }) => {
                violations.extend(fields.into_iter().map(|field| {
                    FieldViolation::new(format!("{path}.{}", field.field), field.message)
                }))
            }
            Err(error) => return Err(error),
        }
    }
    let mut devices = Vec::new();
    for (index, id) in input.devices.iter().enumerate() {
        match Uuid::parse_str(id.trim()) {
            Ok(id) if !devices.contains(&id) => devices.push(id),
            Ok(_) => {}
            Err(_) => violations.push(FieldViolation::new(
                format!("devices.{index}"),
                "dispositivo inválido",
            )),
        }
    }
    if devices.len() > MAX_DEVICES {
        violations.push(FieldViolation::new(
            "devices",
            format!("use até {MAX_DEVICES} dispositivos"),
        ));
    }
    if violations.is_empty() {
        Ok(ValidBoard {
            name,
            team_id,
            period,
            pages,
            devices,
        })
    } else {
        Err(AppError::invalid_fields(
            "invalid dashboard board",
            violations,
        ))
    }
}

fn snapshot(board: &Board) -> Value {
    json!({
        "name": board.name,
        "team_id": board.team_id,
        "pages": board.pages.len(),
        "widgets": board.pages.iter().map(|page| page.widgets.len()).sum::<usize>(),
        "rotation_seconds": board.rotation_seconds,
        "refresh_seconds": board.refresh_seconds,
        "devices": board.devices,
    })
}

fn write_error(error: BoardWriteError) -> AppError {
    match error {
        BoardWriteError::NameTaken => AppError::invalid_fields_code(
            BOARD_NAME_TAKEN,
            "board name taken",
            vec![FieldViolation::new(
                "name",
                "já existe um painel com este nome",
            )],
        ),
        BoardWriteError::UnknownReference => AppError::invalid_fields(
            "invalid dashboard board",
            vec![FieldViolation::new(
                "devices",
                "algum dispositivo ou equipe não existe mais",
            )],
        ),
        BoardWriteError::Other(error) => error,
    }
}

pub(crate) async fn save(
    ctx: &Ctx<'_>,
    id: Option<Uuid>,
    input: BoardInput,
) -> Result<Board, AppError> {
    ctx.scope.require(&manage())?;
    let rotation_seconds = input.rotation_seconds;
    let refresh_seconds = input.refresh_seconds;
    let subjects = service::subjects(ctx).await?;
    let ValidBoard {
        name,
        team_id,
        period,
        pages,
        devices,
    } = validate(ctx, input, &subjects)?;
    let previous = match id {
        Some(id) => Some(load(ctx, id).await?),
        None => None,
    };
    let board = Board {
        id: id.unwrap_or_else(Uuid::now_v7),
        name,
        team_id,
        period,
        pages,
        rotation_seconds,
        refresh_seconds,
        devices,
        updated_at: ctx.now(),
    };
    let stored = StoredBoard {
        id: board.id,
        name: board.name.clone(),
        team_id: board.team_id,
        period: serde_json::to_value(&board.period).unwrap_or(Value::Null),
        pages: serde_json::to_value(&board.pages).unwrap_or(Value::Null),
        rotation_seconds: board.rotation_seconds,
        refresh_seconds: board.refresh_seconds,
        devices: board.devices.clone(),
        updated_at: board.updated_at,
    };
    let mut tx = ctx.begin().await?;
    store::save_board(&mut tx, &stored, Some(ctx.scope.user_id().as_str()))
        .await
        .map_err(write_error)?;
    let old = previous.as_ref().map(snapshot).unwrap_or(Value::Null);
    publish_mutation(
        ctx.events().as_ref(),
        ctx.audit().as_ref(),
        &mut tx,
        ctx.scope,
        board.updated_at,
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(BOARD_RECORD_TYPE), board.id),
            event_type: if previous.is_some() {
                BOARD_UPDATED
            } else {
                BOARD_CREATED
            },
            payload: json!({ "board": snapshot(&board) }),
            changes: vec![FieldChange::new("board", old, snapshot(&board))],
            ip: None,
        },
    )
    .await?;
    tx.commit().await?;
    Ok(board)
}

pub(crate) async fn delete(ctx: &Ctx<'_>, id: Uuid) -> Result<(), AppError> {
    ctx.scope.require(&manage())?;
    let board = load(ctx, id).await?;
    let mut tx = ctx.begin().await?;
    if !store::delete_board(&mut tx, id).await? {
        return Err(not_found());
    }
    publish_mutation(
        ctx.events().as_ref(),
        ctx.audit().as_ref(),
        &mut tx,
        ctx.scope,
        ctx.now(),
        RecordMutation {
            record: RecordRef::new(RecordType::from_static(BOARD_RECORD_TYPE), id),
            event_type: BOARD_DELETED,
            payload: json!({ "board": snapshot(&board) }),
            changes: vec![FieldChange::new("board", snapshot(&board), Value::Null)],
            ip: None,
        },
    )
    .await?;
    tx.commit().await?;
    Ok(())
}

pub(crate) async fn widget_data(
    ctx: &Ctx<'_>,
    board_id: Uuid,
    widget_id: &str,
) -> Result<WidgetData, AppError> {
    let board = get(ctx, board_id).await?;
    let widget = board
        .pages
        .iter()
        .flat_map(|page| page.widgets.iter())
        .find(|widget| widget.id == widget_id)
        .ok_or_else(|| {
            AppError::forbidden_code(PERMISSION_DENIED, "this widget is not shown on the board")
        })?;
    service::widget_data(
        ctx,
        &widget.key,
        WidgetDataQuery {
            period: crate::engine::PeriodQuery {
                period: Some(board.period.preset.clone()),
                from: board.period.from.clone(),
                to: board.period.to.clone(),
            },
            settings: Some(widget.settings.clone()),
            subject: SubjectQuery {
                user_id: None,
                team_id: board.team_id.map(|id| id.to_string()),
            },
            compare_to_previous: false,
        },
    )
    .await
}

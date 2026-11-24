use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};
use uuid::Uuid;

use crate::boards::BoardPage;
use crate::engine::WidgetSize;
use crate::engine_domain::PeriodPreset;
use crate::layout::{LayoutPeriod, LayoutWidget, MAX_WIDGET_SETTINGS_BYTES};
use crate::section::{WidgetReferences, export_settings, import_settings};
use crate::store::{self, BoardWriteError, StoredBoard};
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, KeyedItem, PackageIssue, PlanAction, PlanChange, PlanItem,
    assign_keys, package_reference_keys, parse_section, reference_keys,
};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const BOARDS_SECTION: &str = "dashboard_boards";
const BOARD_KIND: ConfigReferenceKind = ConfigReferenceKind::new("dashboard.board");
const TEAM_KIND: ConfigReferenceKind = ConfigReferenceKind::new("teams.team");
const BOARD_ITEM: &str = "board";
const MAX_BOARDS: usize = 50;
const MAX_PAGES: usize = 10;
const MAX_PAGE_WIDGETS: usize = 12;

fn default_period() -> String {
    PeriodPreset::Today.as_str().to_owned()
}

const fn default_rotation() -> u16 {
    30
}

const fn default_refresh() -> u16 {
    60
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageBoardWidget {
    key: String,
    size: String,
    #[serde(default, skip_serializing_if = "Map::is_empty")]
    settings: Map<String, Value>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageBoardPage {
    #[serde(default)]
    title: String,
    #[serde(default)]
    widgets: Vec<PackageBoardWidget>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageBoard {
    key: String,
    name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    team: Option<String>,
    #[serde(default = "default_period")]
    period: String,
    #[serde(default = "default_rotation")]
    rotation_seconds: u16,
    #[serde(default = "default_refresh")]
    refresh_seconds: u16,
    pages: Vec<PackageBoardPage>,
}

struct BoardPlan {
    item: PlanItem,
    entry: PackageBoard,
    current: Option<StoredBoard>,
}

pub(crate) struct BoardsSection {
    widgets: WidgetReferences,
    pool: Db,
    keys: ConfigKeyClient,
}

fn parse(content: &Value) -> Result<Vec<PackageBoard>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

fn snapshot(board: &PackageBoard) -> Vec<(String, Value)> {
    vec![
        ("name".to_owned(), json!(board.name)),
        ("team".to_owned(), json!(board.team)),
        ("period".to_owned(), json!(board.period)),
        ("rotation_seconds".to_owned(), json!(board.rotation_seconds)),
        ("refresh_seconds".to_owned(), json!(board.refresh_seconds)),
        ("pages".to_owned(), json!(board.pages)),
    ]
}

impl BoardsSection {
    pub(crate) fn new(widgets: WidgetReferences, pool: Db) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            widgets,
            pool,
        }
    }

    async fn keyed(&self) -> Result<Vec<(StoredBoard, KeyedItem)>, AppError> {
        let boards = store::list_boards(&self.pool).await?;
        let stored = self.keys.keys(BOARD_KIND).await?;
        let keyed = assign_keys(
            boards.iter().map(|board| (board.id, board.name.as_str())),
            &stored,
        );
        Ok(boards.into_iter().zip(keyed).collect())
    }

    async fn to_package(
        &self,
        board: &StoredBoard,
        key: &str,
        teams: &HashMap<Uuid, String>,
    ) -> Result<PackageBoard, AppError> {
        let period: LayoutPeriod = serde_json::from_value(board.period.clone()).unwrap_or_default();
        let pages: Vec<BoardPage> = serde_json::from_value(board.pages.clone()).unwrap_or_default();
        let mut package_pages = Vec::with_capacity(pages.len());
        for page in pages {
            let mut widgets = Vec::with_capacity(page.widgets.len());
            for widget in page.widgets {
                widgets.push(PackageBoardWidget {
                    settings: export_settings(
                        &self.widgets,
                        &self.pool,
                        &widget.key,
                        &widget.settings.as_object().cloned().unwrap_or_default(),
                    )
                    .await?,
                    key: widget.key,
                    size: widget.size,
                });
            }
            package_pages.push(PackageBoardPage {
                title: page.title,
                widgets,
            });
        }
        Ok(PackageBoard {
            key: key.to_owned(),
            name: board.name.clone(),
            team: board.team_id.and_then(|id| teams.get(&id).cloned()),
            period: if period.preset == PeriodPreset::Custom.as_str() {
                default_period()
            } else {
                period.preset
            },
            rotation_seconds: board.rotation_seconds,
            refresh_seconds: board.refresh_seconds,
            pages: package_pages,
        })
    }

    async fn reconcile(&self, package: Vec<PackageBoard>) -> Result<Vec<BoardPlan>, AppError> {
        let existing = self.keyed().await?;
        let teams = reference_keys(&self.pool, TEAM_KIND).await?;
        let mut plans = Vec::with_capacity(package.len());
        for entry in package {
            let item = PlanItem::new(
                BOARDS_SECTION,
                BOARD_ITEM,
                entry.key.clone(),
                entry.name.clone(),
            );
            let current = existing
                .iter()
                .find(|(_, keyed)| keyed.key == entry.key)
                .map(|(board, _)| board.clone());
            let item = match &current {
                None => item.created(
                    snapshot(&entry)
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect(),
                ),
                Some(board) => {
                    let stored = self.to_package(board, &entry.key, &teams).await?;
                    item.compared(diff(&snapshot(&stored), &snapshot(&entry)))
                }
            };
            plans.push(BoardPlan {
                item,
                entry,
                current,
            });
        }
        Ok(plans)
    }

    async fn stored(
        &self,
        entry: &PackageBoard,
        current: Option<&StoredBoard>,
        context: &ApplyContext,
        teams: &HashMap<String, Uuid>,
    ) -> Result<StoredBoard, AppError> {
        let mut pages = Vec::with_capacity(entry.pages.len());
        for (page_index, page) in entry.pages.iter().enumerate() {
            let mut widgets = Vec::with_capacity(page.widgets.len());
            for (index, widget) in page.widgets.iter().enumerate() {
                let settings = import_settings(
                    &self.widgets,
                    &self.pool,
                    &widget.key,
                    &widget.settings,
                    Some(context),
                )
                .await?;
                widgets.push(LayoutWidget {
                    id: format!("p{}-w{}", page_index + 1, index + 1),
                    key: widget.key.clone(),
                    size: widget.size.clone(),
                    settings: Value::Object(settings),
                });
            }
            pages.push(BoardPage {
                id: format!("p{}", page_index + 1),
                title: page.title.trim().to_owned(),
                widgets,
            });
        }
        let team_id = match &entry.team {
            Some(key) => Some(
                context
                    .resolved(TEAM_KIND, key)
                    .or_else(|| teams.get(key).copied())
                    .ok_or_else(|| {
                        AppError::Validation(format!(
                            "the board {} references the team {key}, which was not applied",
                            entry.key
                        ))
                    })?,
            ),
            None => None,
        };
        Ok(StoredBoard {
            id: current.map_or_else(Uuid::now_v7, |board| board.id),
            name: entry.name.trim().to_owned(),
            team_id,
            period: json!(LayoutPeriod {
                preset: entry.period.clone(),
                from: None,
                to: None,
            }),
            pages: serde_json::to_value(&pages).unwrap_or(Value::Null),
            rotation_seconds: entry.rotation_seconds,
            refresh_seconds: entry.refresh_seconds,
            devices: current
                .map(|board| board.devices.clone())
                .unwrap_or_default(),
            updated_at: context.at,
        })
    }
}

#[async_trait]
impl ConfigSection<Tx> for BoardsSection {
    fn key(&self) -> &'static str {
        BOARDS_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let keyed = self.keyed().await?;
        if keyed.is_empty() {
            return Ok(None);
        }
        let teams = reference_keys(&self.pool, TEAM_KIND).await?;
        let mut boards = Vec::with_capacity(keyed.len());
        for (board, key) in &keyed {
            boards.push(self.to_package(board, &key.key, &teams).await?);
        }
        Ok(Some(json!(boards)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let boards: Vec<PackageBoard> = match parse_section(content) {
            Ok(boards) => boards,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if boards.len() > MAX_BOARDS {
            issues.push(PackageIssue::new(
                "",
                "too_many_boards",
                format!("at most {MAX_BOARDS} boards"),
            ));
        }
        let known_teams: BTreeSet<String> = package_reference_keys(package, TEAM_KIND)
            .into_iter()
            .chain(reference_keys(&self.pool, TEAM_KIND).await?.into_values())
            .collect();
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        for (index, board) in boards.iter().enumerate() {
            let path = |field: &str| format!("{index}.{field}");
            check_key(&board.key, &path("key"), &mut keys, &mut issues);
            let name = board.name.trim();
            if name.is_empty() || name.chars().count() > 120 {
                issues.push(PackageIssue::new(
                    path("name"),
                    "invalid_name",
                    "must have 1 to 120 characters",
                ));
            } else if !names.insert(name.to_lowercase()) {
                issues.push(PackageIssue::new(
                    path("name"),
                    "duplicate_name",
                    "is repeated",
                ));
            }
            if let Some(team) = &board.team
                && !known_teams.contains(team)
            {
                issues.push(PackageIssue::new(
                    path("team"),
                    "unknown_reference",
                    "must be a team key of the package or installation",
                ));
            }
            if PeriodPreset::parse(&board.period)
                .is_none_or(|preset| preset == PeriodPreset::Custom)
            {
                issues.push(PackageIssue::new(
                    path("period"),
                    "invalid_period",
                    "must be a period preset other than custom",
                ));
            }
            if !(5..=3600).contains(&board.rotation_seconds) {
                issues.push(PackageIssue::new(
                    path("rotation_seconds"),
                    "out_of_range",
                    "must be 5 to 3600",
                ));
            }
            if !(10..=3600).contains(&board.refresh_seconds) {
                issues.push(PackageIssue::new(
                    path("refresh_seconds"),
                    "out_of_range",
                    "must be 10 to 3600",
                ));
            }
            if board.pages.is_empty() || board.pages.len() > MAX_PAGES {
                issues.push(PackageIssue::new(
                    path("pages"),
                    "invalid_pages",
                    format!("must have 1 to {MAX_PAGES} pages"),
                ));
            }
            for (page_index, page) in board.pages.iter().enumerate() {
                let page_path = path(&format!("pages.{page_index}"));
                if page.title.chars().count() > 80 {
                    issues.push(PackageIssue::new(
                        format!("{page_path}.title"),
                        "too_long",
                        "must have at most 80 characters",
                    ));
                }
                if page.widgets.len() > MAX_PAGE_WIDGETS {
                    issues.push(PackageIssue::new(
                        format!("{page_path}.widgets"),
                        "too_many_widgets",
                        format!("at most {MAX_PAGE_WIDGETS} widgets per page"),
                    ));
                }
                for (widget_index, widget) in page.widgets.iter().enumerate() {
                    let widget_path = format!("{page_path}.widgets.{widget_index}");
                    if !self.widgets.contains_key(&widget.key) {
                        issues.push(PackageIssue::new(
                            format!("{widget_path}.key"),
                            "unknown_widget",
                            "is not a widget known by this Aphel",
                        ));
                    }
                    if WidgetSize::parse(&widget.size).is_none() {
                        issues.push(PackageIssue::new(
                            format!("{widget_path}.size"),
                            "invalid_size",
                            "must be small, medium or large",
                        ));
                    }
                    if Value::Object(widget.settings.clone()).to_string().len()
                        > MAX_WIDGET_SETTINGS_BYTES
                    {
                        issues.push(PackageIssue::new(
                            format!("{widget_path}.settings"),
                            "settings_too_large",
                            format!("must have at most {MAX_WIDGET_SETTINGS_BYTES} bytes"),
                        ));
                    }
                }
            }
        }
        Ok(issues)
    }

    async fn plan(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PlanItem>, AppError> {
        Ok(self
            .reconcile(parse(content)?)
            .await?
            .into_iter()
            .map(|plan| plan.item)
            .collect())
    }

    async fn apply(
        &self,
        tx: &mut Tx,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
        decisions: &Decisions,
        context: &mut ApplyContext,
    ) -> Result<(), AppError> {
        let teams: HashMap<String, Uuid> = reference_keys(&self.pool, TEAM_KIND)
            .await?
            .into_iter()
            .map(|(id, key)| (key, id))
            .collect();
        for plan in self.reconcile(parse(content)?).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            let board = self
                .stored(&plan.entry, plan.current.as_ref(), context, &teams)
                .await?;
            if executes {
                store::save_board(tx, &board, None)
                    .await
                    .map_err(|error| match error {
                        BoardWriteError::NameTaken => AppError::Validation(format!(
                            "another board is already named {}",
                            plan.entry.name
                        )),
                        BoardWriteError::UnknownReference => {
                            AppError::Validation("the board references a missing team".to_owned())
                        }
                        BoardWriteError::Other(error) => error,
                    })?;
            }
            self.keys
                .assign(tx, BOARD_KIND, board.id, &plan.entry.key)
                .await?;
            context.resolve(BOARD_KIND, &plan.entry.key, board.id);
        }
        Ok(())
    }
}

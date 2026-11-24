use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::article::{ARTICLE, PUBLISHED, STATE_FIELD};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, KeyedItem, PackageIssue, PlanAction, PlanChange, PlanItem,
    assign_keys, package_reference_keys, parse_section, reference_keys,
};
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{RecordQuery, RecordQueryEngine};
use aphel_sdk::platform::application::shared::{RecordRef, RecordType};
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const ARTICLES_SECTION: &str = "knowledge_articles";
pub(crate) const ARTICLE_KIND: ConfigReferenceKind = ConfigReferenceKind::new("knowledge.article");
const TEAM_KIND: ConfigReferenceKind = ConfigReferenceKind::new("teams.team");
const ARTICLE_ITEM: &str = "knowledge_article";
const PUBLISH_REASON: &str = "config_package";
const MAX_ARTICLES: usize = 500;
const MAX_TITLE_CHARS: usize = 200;
const MAX_SUMMARY_CHARS: usize = 600;
const MAX_BODY_CHARS: usize = 65_535;
const PAGE: u64 = 200;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageArticle {
    pub(crate) key: String,
    title: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    summary: Option<String>,
    body: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    team: Option<String>,
    #[serde(default)]
    published: bool,
}

#[derive(Debug, Clone)]
pub(crate) struct StoredArticle {
    pub(crate) id: Uuid,
    pub(crate) title: String,
    summary: Option<String>,
    body: String,
    team_id: Option<Uuid>,
    published: bool,
}

struct ArticlePlan {
    item: PlanItem,
    id: Option<Uuid>,
    entry: PackageArticle,
    team: Option<String>,
}

pub(crate) struct ArticlesSection {
    pool: Db,
    keys: ConfigKeyClient,
}

fn text(value: Option<&str>) -> Option<String> {
    value
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_owned)
}

fn string(values: &Value, key: &str) -> Option<String> {
    values.get(key).and_then(Value::as_str).map(str::to_owned)
}

fn stored(id: Uuid, values: &Value) -> StoredArticle {
    StoredArticle {
        id,
        title: string(values, "draft_title")
            .or_else(|| string(values, "title"))
            .unwrap_or_default(),
        summary: text(string(values, "draft_summary").as_deref()),
        body: string(values, "draft_body").unwrap_or_default(),
        team_id: string(values, "team_id").and_then(|id| Uuid::parse_str(&id).ok()),
        published: values.get(STATE_FIELD).and_then(Value::as_str) == Some(PUBLISHED),
    }
}

fn snapshot(
    title: &str,
    summary: Option<&str>,
    body: &str,
    team: Option<&str>,
    published: bool,
) -> Vec<(String, Value)> {
    vec![
        ("title".to_owned(), json!(title)),
        ("summary".to_owned(), json!(summary)),
        ("body".to_owned(), json!(body)),
        ("team".to_owned(), json!(team)),
        ("published".to_owned(), json!(published)),
    ]
}

fn proposed(entry: &PackageArticle, team: Option<&str>, published: bool) -> Vec<(String, Value)> {
    snapshot(
        entry.title.trim(),
        text(entry.summary.as_deref()).as_deref(),
        &entry.body,
        team,
        published,
    )
}

fn parse(content: &Value) -> Result<Vec<PackageArticle>, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

pub(crate) async fn context<'a>(scope: &'a AccessScope) -> Result<Ctx<'a>, AppError> {
    let state = aphel_sdk::runtime()?;
    Ctx::from_state(state.as_ref(), scope).await
}

pub(crate) async fn articles(ctx: &Ctx<'_>) -> Result<Vec<StoredArticle>, AppError> {
    let query = ctx.query();
    let engine = RecordQueryEngine::new(&query);
    let mut found = Vec::new();
    let mut offset = 0;
    loop {
        let listing = engine
            .query(
                ctx.scope,
                ARTICLE,
                RecordQuery {
                    window: ListWindow {
                        offset,
                        limit: PAGE,
                    },
                    ..RecordQuery::default()
                },
            )
            .await?;
        let count = listing.items.len() as u64;
        for id in listing.items {
            if let Some(values) = ctx.load_record(ARTICLE, id).await? {
                found.push(stored(id, &values));
            }
        }
        offset += PAGE;
        if count < PAGE {
            break;
        }
    }
    found.sort_by_key(|article| article.id);
    Ok(found)
}

impl ArticlesSection {
    pub(crate) fn new(pool: Db) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
        }
    }

    async fn keyed(&self, ctx: &Ctx<'_>) -> Result<Vec<(StoredArticle, KeyedItem)>, AppError> {
        let articles = articles(ctx).await?;
        let stored = self.keys.keys(ARTICLE_KIND).await?;
        let keyed = assign_keys(
            articles
                .iter()
                .map(|article| (article.id, article.title.as_str())),
            &stored,
        );
        Ok(articles.into_iter().zip(keyed).collect())
    }

    async fn team_keys(&self) -> Result<HashMap<Uuid, String>, AppError> {
        reference_keys(&self.pool, TEAM_KIND).await
    }

    async fn reconcile(
        &self,
        ctx: &Ctx<'_>,
        package: &[PackageArticle],
    ) -> Result<Vec<ArticlePlan>, AppError> {
        let existing = self.keyed(ctx).await?;
        let team_keys = self.team_keys().await?;
        let mut plans = Vec::new();
        for entry in package {
            let team = text(entry.team.as_deref());
            let item = PlanItem::new(
                ARTICLES_SECTION,
                ARTICLE_ITEM,
                entry.key.clone(),
                entry.title.trim(),
            );
            let plan = match existing.iter().find(|(_, keyed)| keyed.key == entry.key) {
                None => ArticlePlan {
                    item: item.created(
                        proposed(entry, team.as_deref(), entry.published)
                            .into_iter()
                            .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                            .collect(),
                    ),
                    id: None,
                    entry: entry.clone(),
                    team,
                },
                Some((article, _)) => {
                    let current_team = article.team_id.map(|id| {
                        team_keys
                            .get(&id)
                            .cloned()
                            .unwrap_or_else(|| id.to_string())
                    });
                    let current = snapshot(
                        &article.title,
                        article.summary.as_deref(),
                        &article.body,
                        current_team.as_deref(),
                        article.published,
                    );
                    ArticlePlan {
                        item: item.compared(diff(
                            &current,
                            &proposed(entry, team.as_deref(), entry.published || article.published),
                        )),
                        id: Some(article.id),
                        entry: entry.clone(),
                        team,
                    }
                }
            };
            plans.push(plan);
        }
        Ok(plans)
    }
}

#[async_trait]
impl ConfigSection<Tx> for ArticlesSection {
    fn key(&self) -> &'static str {
        ARTICLES_SECTION
    }

    async fn export(&self, scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let ctx = context(scope).await?;
        let team_keys = self.team_keys().await?;
        let articles: Vec<PackageArticle> = self
            .keyed(&ctx)
            .await?
            .into_iter()
            .map(|(article, keyed)| PackageArticle {
                key: keyed.key,
                title: article.title,
                summary: article.summary,
                body: article.body,
                team: article.team_id.and_then(|id| team_keys.get(&id).cloned()),
                published: article.published,
            })
            .collect();
        Ok(Some(json!(articles)))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let articles: Vec<PackageArticle> = match parse_section(content) {
            Ok(articles) => articles,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        if articles.len() > MAX_ARTICLES {
            issues.push(PackageIssue::new(
                "",
                "too_many_articles",
                format!("a package can have at most {MAX_ARTICLES} articles"),
            ));
        }
        let known_teams: BTreeSet<String> = package_reference_keys(package, TEAM_KIND)
            .into_iter()
            .chain(self.team_keys().await?.into_values())
            .collect();
        let mut keys = BTreeSet::new();
        for (index, entry) in articles.iter().enumerate() {
            let path = |field: &str| format!("{index}.{field}");
            check_key(&entry.key, &path("key"), &mut keys, &mut issues);
            let title = entry.title.trim().chars().count();
            if title == 0 || title > MAX_TITLE_CHARS {
                issues.push(PackageIssue::new(
                    path("title"),
                    "invalid_title",
                    format!("must have between 1 and {MAX_TITLE_CHARS} characters"),
                ));
            }
            if entry
                .summary
                .as_deref()
                .is_some_and(|summary| summary.trim().chars().count() > MAX_SUMMARY_CHARS)
            {
                issues.push(PackageIssue::new(
                    path("summary"),
                    "too_long",
                    format!("must have at most {MAX_SUMMARY_CHARS} characters"),
                ));
            }
            if entry.body.chars().count() > MAX_BODY_CHARS {
                issues.push(PackageIssue::new(
                    path("body"),
                    "too_long",
                    format!("must have at most {MAX_BODY_CHARS} characters"),
                ));
            }
            if entry.published && entry.body.trim().is_empty() {
                issues.push(PackageIssue::new(
                    path("body"),
                    "empty_body",
                    "a published article needs content",
                ));
            }
            if let Some(team) = text(entry.team.as_deref())
                && !known_teams.contains(&team)
            {
                issues.push(PackageIssue::new(
                    path("team"),
                    "unknown_team",
                    "must be the key of a team in the package or in the organization",
                ));
            }
        }
        Ok(issues)
    }

    async fn plan(
        &self,
        scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PlanItem>, AppError> {
        let ctx = context(scope).await?;
        Ok(self
            .reconcile(&ctx, &parse(content)?)
            .await?
            .into_iter()
            .map(|plan| plan.item)
            .collect())
    }

    async fn apply(
        &self,
        tx: &mut Tx,
        scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
        decisions: &Decisions,
        context: &mut ApplyContext,
    ) -> Result<(), AppError> {
        let ctx = self::context(scope).await?;
        let publisher = aphel_sdk::publication::publisher(ctx.services()).ok_or_else(|| {
            AppError::Configuration("the publication module is not enabled".to_owned())
        })?;
        let stored_teams: HashMap<String, Uuid> = self
            .team_keys()
            .await?
            .into_iter()
            .map(|(id, key)| (key, id))
            .collect();
        for plan in self.reconcile(&ctx, &parse(content)?).await? {
            let executes = decisions.executes(&plan.item);
            if !executes && plan.item.action != PlanAction::Unchanged {
                continue;
            }
            let id = match (executes, plan.id) {
                (false, Some(id)) => id,
                (false, None) => continue,
                (true, existing) => {
                    let team_id = match &plan.team {
                        Some(key) => Some(
                            context
                                .resolved(TEAM_KIND, key)
                                .or_else(|| stored_teams.get(key).copied())
                                .ok_or_else(|| {
                                    AppError::Validation(format!(
                                        "the article {} references the team {key}, which was not applied",
                                        plan.entry.key
                                    ))
                                })?,
                        ),
                        None => None,
                    };
                    let values = json!({
                        "draft_title": plan.entry.title.trim(),
                        "draft_summary": text(plan.entry.summary.as_deref()),
                        "draft_body": plan.entry.body,
                        "team_id": team_id,
                    });
                    let id = match existing {
                        Some(id) => {
                            ctx.update_record_in_tx(tx, ARTICLE, id, values).await?;
                            id
                        }
                        None => {
                            ctx.create_record_in_tx(tx, ARTICLE, values)
                                .await?
                                .record
                                .record_id
                        }
                    };
                    if plan.entry.published {
                        publisher
                            .publish_in_tx(
                                &ctx,
                                tx,
                                &RecordRef::new(RecordType::from_static(ARTICLE), id),
                                PUBLISH_REASON,
                            )
                            .await?;
                    }
                    id
                }
            };
            self.keys
                .assign(tx, ARTICLE_KIND, id, &plan.entry.key)
                .await?;
            context.resolve(ARTICLE_KIND, &plan.entry.key, id);
        }
        Ok(())
    }
}

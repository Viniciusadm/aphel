use std::collections::{BTreeSet, HashMap};

use async_trait::async_trait;
use rust_decimal::Decimal;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use uuid::Uuid;

use crate::profiles::{
    AiProfile, ModelInput, Route, RouteInput, SaveProfileCommand, build_routes,
    embedding_route_changed, validated,
};
use crate::provider::Protocol;
use crate::store::config as store;
use aphel_kernel::errors::AppError;
use aphel_sdk::configuration::sections::common::{check_key, diff};
use aphel_sdk::configuration::{
    ApplyContext, ConfigKeyClient, ConfigKeyRepository, ConfigPackage, ConfigReferenceKind,
    ConfigSection, Decisions, PackageIssue, PlanAction, PlanChange, PlanItem, assign_keys,
    parse_section,
};
use aphel_sdk::platform::application::shared::JobQueue;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::database::transaction::Tx;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::text::fold;

pub(crate) const AI_SECTION: &str = "ai";
const ROUTING_NEEDS_PROFILE: &str = "ai_routing_needs_profile";
const PROFILE_KIND: ConfigReferenceKind = ConfigReferenceKind::new("ai.profile");
const PROFILE_ITEM: &str = "ai_profile";
const ROUTING_ITEM: &str = "ai_routing";
const ROUTING_KEY: &str = "routing";

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageModel {
    model: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    label: Option<String>,
    capabilities: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    input_price: Option<Decimal>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    output_price: Option<Decimal>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    audio_minute_price: Option<Decimal>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageProfile {
    key: String,
    name: String,
    protocol: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    base_url: Option<String>,
    #[serde(default = "yes")]
    is_active: bool,
    models: Vec<PackageModel>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageModelRef {
    profile: String,
    model: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageRoute {
    target: String,
    models: Vec<PackageModelRef>,
    #[serde(default = "yes")]
    enabled: bool,
}

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub(crate) struct PackageAi {
    #[serde(default)]
    profiles: Vec<PackageProfile>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    routes: Option<Vec<PackageRoute>>,
}

fn yes() -> bool {
    true
}

struct Plan {
    items: Vec<PlanItem>,
    profiles: Vec<(PlanItem, AiProfile, bool, String)>,
    routes: Option<(PlanItem, Vec<Route>, bool)>,
}

pub(crate) struct AiSection {
    pool: Db,
    keys: ConfigKeyClient,
}

impl AiSection {
    pub(crate) fn new(pool: Db) -> Self {
        Self {
            keys: ConfigKeyClient::new(pool.clone()),
            pool,
        }
    }

    async fn keyed(&self) -> Result<Vec<(AiProfile, String)>, AppError> {
        let profiles = store::profiles(&self.pool).await?;
        let stored = self.keys.keys(PROFILE_KIND).await?;
        let keyed = assign_keys(
            profiles
                .iter()
                .map(|profile| (profile.id, profile.name.as_str())),
            &stored,
        );
        Ok(profiles
            .into_iter()
            .zip(keyed.into_iter().map(|keyed| keyed.key))
            .collect())
    }

    async fn reconcile(
        &self,
        package: &PackageAi,
        at: chrono::DateTime<chrono::Utc>,
    ) -> Result<Plan, AppError> {
        let existing = self.keyed().await?;
        let mut items = Vec::new();
        let mut profiles = Vec::new();
        for entry in &package.profiles {
            let current = existing.iter().find(|(_, key)| key == &entry.key);
            let base = current.map_or_else(
                || AiProfile {
                    id: Uuid::now_v7(),
                    name: String::new(),
                    protocol: Protocol::OpenAiCompatible,
                    base_url: String::new(),
                    is_active: true,
                    models: Vec::new(),
                    key_configured: false,
                    created_at: at,
                    updated_at: at,
                },
                |(profile, _)| AiProfile {
                    updated_at: at,
                    ..profile.clone()
                },
            );
            let proposed = validated(base, &command(entry)).map_err(|_| {
                AppError::Validation("invalid AI provider in the package".to_owned())
            })?;
            let item = PlanItem::new(
                AI_SECTION,
                PROFILE_ITEM,
                entry.key.clone(),
                proposed.name.clone(),
            );
            let name_owner = existing.iter().any(|(profile, key)| {
                key != &entry.key && fold(&profile.name) == fold(&proposed.name)
            });
            let (item, is_new) = match current {
                None => {
                    let changes: Vec<PlanChange> = snapshot(&proposed)
                        .into_iter()
                        .map(|(property, value)| PlanChange::new(property, Value::Null, value))
                        .collect();
                    let item = if name_owner {
                        item.conflicting(
                            changes,
                            crate::profiles::PROFILE_NAME_TAKEN,
                            format!("another AI provider is already named {}", proposed.name),
                            false,
                        )
                    } else {
                        item.created(changes)
                    };
                    (item, true)
                }
                Some((profile, _)) => {
                    let changes = diff(&snapshot(profile), &snapshot(&proposed));
                    let item = if name_owner && profile.name != proposed.name {
                        item.conflicting(
                            changes,
                            crate::profiles::PROFILE_NAME_TAKEN,
                            format!("another AI provider is already named {}", proposed.name),
                            false,
                        )
                    } else {
                        item.compared(changes)
                    };
                    (item, false)
                }
            };
            items.push(item.clone());
            profiles.push((item, proposed, is_new, entry.key.clone()));
        }
        let routes = match &package.routes {
            None => None,
            Some(routes) => {
                let mut all: Vec<AiProfile> = existing
                    .iter()
                    .filter(|(_, key)| !profiles.iter().any(|(_, _, _, planned)| planned == key))
                    .map(|(profile, _)| profile.clone())
                    .collect();
                all.extend(profiles.iter().map(|(_, profile, _, _)| profile.clone()));
                let mut keys: HashMap<String, Uuid> = existing
                    .iter()
                    .map(|(profile, key)| (key.clone(), profile.id))
                    .collect();
                for (_, profile, _, key) in &profiles {
                    keys.insert(key.clone(), profile.id);
                }
                let inputs = route_inputs(routes, &all, &keys);
                let tasks = tasks();
                let proposed = build_routes(&all, &tasks, &inputs).map_err(|_| {
                    AppError::Validation("invalid AI routing in the package".to_owned())
                })?;
                let current = store::routes(&self.pool).await?;
                let reindex = embedding_route_changed(&tasks, &current, &proposed);
                let names = model_names(&all, &keys);
                let before = route_snapshot(&current, &names);
                let mut after = route_snapshot(&proposed, &names);
                for (target, _) in &before {
                    if !after.iter().any(|(planned, _)| planned == target) {
                        after.push((target.clone(), Value::Null));
                    }
                }
                let changes = diff(&before, &after);
                let item = PlanItem::new(AI_SECTION, ROUTING_ITEM, ROUTING_KEY, "AI routing");
                let blocked = routes
                    .iter()
                    .flat_map(|route| &route.models)
                    .find_map(|reference| {
                        profiles
                            .iter()
                            .find(|(item, _, _, key)| {
                                key == &reference.profile && item.action == PlanAction::SkipConflict
                            })
                            .map(|(item, _, _, _)| item.label.clone())
                    });
                let item = match blocked {
                    Some(profile) => item.conflicting(
                        changes,
                        ROUTING_NEEDS_PROFILE,
                        format!(
                            "resolve the AI provider {profile} first: the routing uses it and it will not be saved"
                        ),
                        false,
                    ),
                    None => item.compared(changes),
                };
                items.push(item.clone());
                Some((item, proposed, reindex))
            }
        };
        Ok(Plan {
            items,
            profiles,
            routes,
        })
    }
}

fn tasks() -> Vec<std::sync::Arc<aphel_sdk::ai::AiTask>> {
    aphel_sdk::platform::modules::app().contributions::<aphel_sdk::ai::AiTask>()
}

fn command(entry: &PackageProfile) -> SaveProfileCommand {
    SaveProfileCommand {
        name: Some(entry.name.clone()),
        protocol: Some(entry.protocol.clone()),
        base_url: Some(entry.base_url.clone().unwrap_or_default()),
        is_active: Some(entry.is_active),
        models: Some(
            entry
                .models
                .iter()
                .map(|model| ModelInput {
                    model: model.model.clone(),
                    label: model.label.clone(),
                    capabilities: model.capabilities.clone(),
                    input_price: model.input_price,
                    output_price: model.output_price,
                    audio_minute_price: model.audio_minute_price,
                })
                .collect(),
        ),
        ..SaveProfileCommand::default()
    }
}

fn route_inputs(
    routes: &[PackageRoute],
    profiles: &[AiProfile],
    keys: &HashMap<String, Uuid>,
) -> Vec<RouteInput> {
    routes
        .iter()
        .map(|route| RouteInput {
            target: route.target.clone(),
            model_ids: route
                .models
                .iter()
                .map(|reference| {
                    keys.get(&reference.profile)
                        .and_then(|id| profiles.iter().find(|profile| &profile.id == id))
                        .and_then(|profile| {
                            profile
                                .models
                                .iter()
                                .find(|model| model.model == reference.model)
                        })
                        .map_or_else(String::new, |model| model.id.to_string())
                })
                .collect(),
            enabled: route.enabled,
        })
        .collect()
}

fn model_names(profiles: &[AiProfile], keys: &HashMap<String, Uuid>) -> HashMap<Uuid, String> {
    profiles
        .iter()
        .flat_map(|profile| {
            let key = keys
                .iter()
                .find(|(_, id)| **id == profile.id)
                .map_or_else(|| profile.name.clone(), |(key, _)| key.clone());
            profile
                .models
                .iter()
                .map(move |model| (model.id, format!("{key}:{}", model.model)))
        })
        .collect()
}

fn snapshot(profile: &AiProfile) -> Vec<(String, Value)> {
    vec![
        ("name".to_owned(), json!(profile.name)),
        ("protocol".to_owned(), json!(profile.protocol.as_str())),
        ("base_url".to_owned(), json!(profile.base_url)),
        ("is_active".to_owned(), json!(profile.is_active)),
        (
            "models".to_owned(),
            json!(
                profile
                    .models
                    .iter()
                    .map(|model| json!({
                        "model": model.model,
                        "label": model.label,
                        "capabilities": model.capabilities.iter().map(|capability| capability.as_str()).collect::<Vec<_>>(),
                        "input_price": model.input_price,
                        "output_price": model.output_price,
                        "audio_minute_price": model.audio_minute_price,
                    }))
                    .collect::<Vec<_>>()
            ),
        ),
    ]
}

fn route_snapshot(routes: &[Route], names: &HashMap<Uuid, String>) -> Vec<(String, Value)> {
    routes
        .iter()
        .map(|route| {
            (
                route.target.clone(),
                json!({
                    "models": route
                        .model_ids
                        .iter()
                        .map(|id| names.get(id).cloned().unwrap_or_else(|| id.to_string()))
                        .collect::<Vec<_>>(),
                    "enabled": route.enabled,
                }),
            )
        })
        .collect()
}

fn parse(content: &Value) -> Result<PackageAi, AppError> {
    parse_section(content).map_err(|issue| AppError::Validation(issue.message))
}

#[async_trait]
impl ConfigSection<Tx> for AiSection {
    fn key(&self) -> &'static str {
        AI_SECTION
    }

    async fn export(&self, _scope: &AccessScope) -> Result<Option<Value>, AppError> {
        let keyed = self.keyed().await?;
        let profiles: Vec<PackageProfile> = keyed
            .iter()
            .map(|(profile, key)| PackageProfile {
                key: key.clone(),
                name: profile.name.clone(),
                protocol: profile.protocol.as_str().to_owned(),
                base_url: Some(profile.base_url.clone()),
                is_active: profile.is_active,
                models: profile
                    .models
                    .iter()
                    .map(|model| PackageModel {
                        model: model.model.clone(),
                        label: model.label.clone(),
                        capabilities: model
                            .capabilities
                            .iter()
                            .map(|capability| capability.as_str().to_owned())
                            .collect(),
                        input_price: model.input_price,
                        output_price: model.output_price,
                        audio_minute_price: model.audio_minute_price,
                    })
                    .collect(),
            })
            .collect();
        let models: HashMap<Uuid, PackageModelRef> = keyed
            .iter()
            .flat_map(|(profile, key)| {
                profile.models.iter().map(move |model| {
                    (
                        model.id,
                        PackageModelRef {
                            profile: key.clone(),
                            model: model.model.clone(),
                        },
                    )
                })
            })
            .collect();
        let routes: Vec<PackageRoute> = store::routes(&self.pool)
            .await?
            .into_iter()
            .map(|route| PackageRoute {
                target: route.target,
                models: route
                    .model_ids
                    .iter()
                    .filter_map(|id| models.get(id).cloned())
                    .collect(),
                enabled: route.enabled,
            })
            .collect();
        if profiles.is_empty() && routes.is_empty() {
            return Ok(None);
        }
        Ok(Some(json!(PackageAi {
            profiles,
            routes: Some(routes),
        })))
    }

    async fn validate(
        &self,
        _scope: &AccessScope,
        _package: &ConfigPackage,
        content: &Value,
    ) -> Result<Vec<PackageIssue>, AppError> {
        let package: PackageAi = match parse_section(content) {
            Ok(package) => package,
            Err(issue) => return Ok(vec![issue]),
        };
        let mut issues = Vec::new();
        let mut keys = BTreeSet::new();
        let mut names = BTreeSet::new();
        let existing = self.keyed().await?;
        let mut profiles: Vec<AiProfile> = existing
            .iter()
            .filter(|(_, key)| !package.profiles.iter().any(|entry| &entry.key == key))
            .map(|(profile, _)| profile.clone())
            .collect();
        let mut ids: HashMap<String, Uuid> = existing
            .iter()
            .map(|(profile, key)| (key.clone(), profile.id))
            .collect();
        for (index, entry) in package.profiles.iter().enumerate() {
            check_key(
                &entry.key,
                &format!("profiles.{index}.key"),
                &mut keys,
                &mut issues,
            );
            if !names.insert(fold(entry.name.trim())) {
                issues.push(PackageIssue::new(
                    format!("profiles.{index}.name"),
                    "duplicated_name",
                    "is declared more than once",
                ));
            }
            let base = existing
                .iter()
                .find(|(_, key)| key == &entry.key)
                .map_or_else(
                    || AiProfile {
                        id: Uuid::now_v7(),
                        name: String::new(),
                        protocol: Protocol::OpenAiCompatible,
                        base_url: String::new(),
                        is_active: true,
                        models: Vec::new(),
                        key_configured: false,
                        created_at: chrono::DateTime::UNIX_EPOCH,
                        updated_at: chrono::DateTime::UNIX_EPOCH,
                    },
                    |(profile, _)| profile.clone(),
                );
            match validated(base, &command(entry)) {
                Ok(profile) => {
                    ids.insert(entry.key.clone(), profile.id);
                    profiles.push(profile);
                }
                Err(violations) => issues.extend(violations.into_iter().map(|violation| {
                    PackageIssue::new(
                        format!("profiles.{index}.{}", violation.field),
                        "invalid_profile",
                        violation.message,
                    )
                })),
            }
        }
        if let Some(routes) = &package.routes {
            for (index, route) in routes.iter().enumerate() {
                for (model_index, reference) in route.models.iter().enumerate() {
                    let known = ids
                        .get(&reference.profile)
                        .and_then(|id| profiles.iter().find(|profile| &profile.id == id))
                        .is_some_and(|profile| {
                            profile
                                .models
                                .iter()
                                .any(|model| model.model == reference.model)
                        });
                    if !known {
                        issues.push(PackageIssue::new(
                            format!("routes.{index}.models.{model_index}"),
                            "unknown_model",
                            "must name a profile key and one of its models",
                        ));
                    }
                }
            }
            if issues.is_empty()
                && let Err(violations) =
                    build_routes(&profiles, &tasks(), &route_inputs(routes, &profiles, &ids))
            {
                issues.extend(violations.into_iter().map(|violation| {
                    PackageIssue::new(violation.field, "invalid_route", violation.message)
                }));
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
            .reconcile(&parse(content)?, chrono::DateTime::UNIX_EPOCH)
            .await?
            .items)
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
        let plan = self.reconcile(&parse(content)?, context.at).await?;
        for (item, profile, _, key) in plan.profiles {
            let executes = decisions.executes(&item);
            if !executes && item.action != PlanAction::Unchanged {
                continue;
            }
            if executes {
                store::save_profile(tx, &profile).await?;
            }
            self.keys.assign(tx, PROFILE_KIND, profile.id, &key).await?;
            context.resolve(PROFILE_KIND, &key, profile.id);
        }
        if let Some((item, routes, reindex)) = plan.routes
            && decisions.executes(&item)
        {
            store::replace_routes(tx, &routes).await?;
            if reindex {
                aphel_sdk::platform::infrastructure::jobs::MySqlJobQueue::new(self.pool.clone())
                    .enqueue(tx, crate::vectors::reindex_job())
                    .await?;
            }
        }
        Ok(())
    }
}

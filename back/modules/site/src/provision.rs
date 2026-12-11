use async_trait::async_trait;
use serde_json::{Value, json};

use crate::settings::{NavigationItem, site_settings};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::organization_profile::{
    OrganizationConfigUseCases, SecretChange, UpdateOrganizationConfig,
};
use aphel_sdk::platform::infrastructure::organization_profile::MySqlOrganizationConfigPorts;
use aphel_sdk::provisioning::{ProvisionAction, ProvisionOutcome, ProvisionRequest, Provisioner};

pub(crate) const LINK_KIND: &str = "site.link";
pub(crate) const HOME_KIND: &str = "site.home";
pub(crate) const SETTINGS_KIND: &str = "site.settings";
const SETTINGS_KEY: &str = "site";

pub(crate) struct LinkProvisioner;

fn link_of(request: &ProvisionRequest) -> Result<NavigationItem, AppError> {
    serde_json::from_value::<NavigationItem>(request.data.clone())
        .ok()
        .filter(|item| item.target.is_some() != item.url.is_some() && item.children.is_empty())
        .ok_or_else(|| {
            AppError::validation_code(
                "plugin_pack_invalid",
                format!(
                    "{}: a site link needs an id, a label and either a target or a url",
                    request.key
                ),
            )
        })
}

fn applied(link: &NavigationItem) -> Value {
    json!({ "id": link.id, "label": link.label, "url": link.url, "target": link.target })
}

async fn save(ctx: &Ctx<'_>, links: Vec<NavigationItem>) -> Result<(), AppError> {
    let state = aphel_sdk::runtime()?;
    let mut settings = site_settings(&state.as_ref().organization_config.snapshot());
    settings.navigation = links;
    save_settings(ctx.scope, settings).await
}

pub(crate) async fn save_settings(
    scope: &aphel_sdk::platform::domain::access::AccessScope,
    settings: crate::settings::SiteSettings,
) -> Result<(), AppError> {
    save_config(scope, settings, None).await
}

async fn save_config(
    scope: &aphel_sdk::platform::domain::access::AccessScope,
    settings: crate::settings::SiteSettings,
    site_base_path: Option<String>,
) -> Result<(), AppError> {
    let state = aphel_sdk::runtime()?;
    let state = state.as_ref();
    let value = serde_json::to_value(&settings)
        .map_err(|error| AppError::Internal(format!("site settings: {error}")))?;
    OrganizationConfigUseCases::new(MySqlOrganizationConfigPorts::new(
        state.db()?,
        state.secrets.clone(),
        state.events.clone(),
        state.audit.clone(),
        state.organization_config.clone(),
    ))
    .update(
        scope,
        UpdateOrganizationConfig {
            public_base_url: None,
            app_base_path: None,
            site_base_path,
            site_host: None,
            site_redirect_hosts: None,
            max_upload_mb: None,
            storage: None,
            storage_secret: SecretChange::Keep,
            mail: None,
            mail_secret: SecretChange::Keep,
            api_tokens: None,
            extensions: [(SETTINGS_KEY.to_owned(), value)].into_iter().collect(),
            ip: None,
        },
    )
    .await?;
    crate::cache::invalidate(&state.db()?, &[crate::cache::ALL_TAG.to_owned()]).await?;
    crate::cache::forget_all();
    Ok(())
}

#[async_trait]
impl Provisioner for LinkProvisioner {
    fn kind(&self) -> &'static str {
        LINK_KIND
    }

    async fn apply(
        &self,
        ctx: &Ctx<'_>,
        request: &ProvisionRequest,
    ) -> Result<ProvisionOutcome, AppError> {
        let wanted = link_of(request)?;
        let state = aphel_sdk::runtime()?;
        let mut links = site_settings(&state.as_ref().organization_config.snapshot()).navigation;
        let position = links.iter().position(|link| link.id == wanted.id);
        if let Some(existing) = &request.existing {
            let Some(position) = position else {
                return Ok(ProvisionOutcome {
                    action: ProvisionAction::Removed,
                    id: existing.id.clone(),
                    applied: existing.applied.clone(),
                });
            };
            if applied(&links[position]) != existing.applied {
                return Ok(ProvisionOutcome {
                    action: ProvisionAction::UserChanged,
                    id: existing.id.clone(),
                    applied: existing.applied.clone(),
                });
            }
            links[position] = wanted.clone();
            save(ctx, links).await?;
            return Ok(ProvisionOutcome {
                action: ProvisionAction::Updated,
                id: wanted.id.clone(),
                applied: applied(&wanted),
            });
        }
        if let Some(position) = position {
            return Ok(ProvisionOutcome {
                action: ProvisionAction::Kept,
                id: wanted.id.clone(),
                applied: applied(&links[position]),
            });
        }
        links.push(wanted.clone());
        save(ctx, links).await?;
        Ok(ProvisionOutcome {
            action: ProvisionAction::Created,
            id: wanted.id.clone(),
            applied: applied(&wanted),
        })
    }
}

pub(crate) struct HomeProvisioner;

fn home_of(request: &ProvisionRequest) -> Result<String, AppError> {
    request
        .data
        .get("target")
        .and_then(Value::as_str)
        .filter(|target| crate::targets::Target::parse(target).is_some())
        .map(str::to_owned)
        .ok_or_else(|| {
            AppError::validation_code(
                "plugin_pack_invalid",
                format!("{}: a site home needs a target", request.key),
            )
        })
}

#[async_trait]
impl Provisioner for HomeProvisioner {
    fn kind(&self) -> &'static str {
        HOME_KIND
    }

    async fn apply(
        &self,
        ctx: &Ctx<'_>,
        request: &ProvisionRequest,
    ) -> Result<ProvisionOutcome, AppError> {
        let wanted = home_of(request)?;
        let state = aphel_sdk::runtime()?;
        let mut settings = site_settings(&state.as_ref().organization_config.snapshot());
        let current = settings.home.clone();
        if let Some(existing) = &request.existing {
            let action = match current.as_deref() == existing.applied["target"].as_str() {
                true => ProvisionAction::Kept,
                false => ProvisionAction::UserChanged,
            };
            return Ok(ProvisionOutcome {
                action,
                id: existing.id.clone(),
                applied: existing.applied.clone(),
            });
        }
        if let Some(current) = current {
            return Ok(ProvisionOutcome {
                action: ProvisionAction::Kept,
                id: request.key.clone(),
                applied: json!({ "target": current }),
            });
        }
        settings.home = Some(wanted.clone());
        save_settings(ctx.scope, settings).await?;
        Ok(ProvisionOutcome {
            action: ProvisionAction::Created,
            id: request.key.clone(),
            applied: json!({ "target": wanted }),
        })
    }
}

pub(crate) struct SettingsProvisioner;

#[derive(Debug, Clone, Default, PartialEq, Eq, serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct WantedSettings {
    #[serde(default)]
    base_path: Option<String>,
    #[serde(default)]
    accounts: Option<bool>,
    #[serde(default)]
    indexing: Option<bool>,
    #[serde(default)]
    tagline: Option<String>,
}

fn settings_of(request: &ProvisionRequest) -> Result<WantedSettings, AppError> {
    serde_json::from_value::<WantedSettings>(request.data.clone())
        .ok()
        .filter(|wanted| *wanted != WantedSettings::default())
        .ok_or_else(|| {
            AppError::validation_code(
                "plugin_pack_invalid",
                format!(
                    "{}: site settings take base_path, accounts, indexing or tagline",
                    request.key
                ),
            )
        })
}

fn current_settings(wanted: &WantedSettings) -> Value {
    let state = aphel_sdk::runtime().ok();
    let Some(state) = state else {
        return json!({});
    };
    let config = state.as_ref().organization_config.snapshot();
    let settings = site_settings(&config);
    let mut current = serde_json::Map::new();
    if wanted.base_path.is_some() {
        current.insert(
            "base_path".to_owned(),
            json!(config.mounts.site.base_path.clone()),
        );
    }
    if wanted.accounts.is_some() {
        current.insert("accounts".to_owned(), json!(settings.accounts));
    }
    if wanted.indexing.is_some() {
        current.insert("indexing".to_owned(), json!(settings.indexing));
    }
    if wanted.tagline.is_some() {
        current.insert("tagline".to_owned(), json!(settings.tagline));
    }
    Value::Object(current)
}

async fn apply_settings(ctx: &Ctx<'_>, wanted: &WantedSettings) -> Result<Value, AppError> {
    let state = aphel_sdk::runtime()?;
    let mut settings = site_settings(&state.as_ref().organization_config.snapshot());
    if let Some(accounts) = wanted.accounts {
        settings.accounts = accounts;
    }
    if let Some(indexing) = wanted.indexing {
        settings.indexing = indexing;
    }
    if let Some(tagline) = &wanted.tagline {
        settings.tagline = crate::settings::filled(Some(tagline)).map(str::to_owned);
    }
    save_config(ctx.scope, settings, wanted.base_path.clone()).await?;
    Ok(current_settings(wanted))
}

#[async_trait]
impl Provisioner for SettingsProvisioner {
    fn kind(&self) -> &'static str {
        SETTINGS_KIND
    }

    async fn apply(
        &self,
        ctx: &Ctx<'_>,
        request: &ProvisionRequest,
    ) -> Result<ProvisionOutcome, AppError> {
        let wanted = settings_of(request)?;
        let current = current_settings(&wanted);
        if let Some(existing) = &request.existing {
            let previous: serde_json::Map<String, Value> = existing
                .applied
                .as_object()
                .cloned()
                .unwrap_or_default();
            let changed = previous
                .iter()
                .any(|(key, value)| current.get(key).is_some_and(|now| now != value));
            if changed {
                return Ok(ProvisionOutcome {
                    action: ProvisionAction::UserChanged,
                    id: existing.id.clone(),
                    applied: existing.applied.clone(),
                });
            }
            let applied = apply_settings(ctx, &wanted).await?;
            let action = match applied == current {
                true => ProvisionAction::Kept,
                false => ProvisionAction::Updated,
            };
            return Ok(ProvisionOutcome {
                action,
                id: existing.id.clone(),
                applied,
            });
        }
        let applied = apply_settings(ctx, &wanted).await?;
        Ok(ProvisionOutcome {
            action: ProvisionAction::Created,
            id: request.key.clone(),
            applied,
        })
    }
}

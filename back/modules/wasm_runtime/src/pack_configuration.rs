use std::collections::HashMap;

use serde::Serialize;
use utoipa::ToSchema;

use crate::pack::{PackPluginError, PluginPack};
use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, FieldViolation};
use aphel_sdk::configuration::{ApplyCommand, PackageSource, configuration_packages};
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::domain::access::AccessScope;

pub const PACK_CONFIGURATION_INVALID: &str = "plugin_pack_configuration_invalid";
const APPLIED: &str = "applied";
const FAILED: &str = "failed";
const SKIPPED: &str = "skipped";

#[derive(Debug, Serialize, ToSchema)]
pub struct ConfigurationPlanResponse {
    pub folder: String,
    pub name: String,
}

#[derive(Debug, Serialize, ToSchema)]
pub struct ConfigurationResultResponse {
    pub folder: String,
    pub name: String,
    pub status: &'static str,
    pub error: Option<PackPluginError>,
}

pub async fn plan(
    state: &AppState,
    scope: &AccessScope,
    pack: &PluginPack,
) -> Result<Vec<ConfigurationPlanResponse>, AppError> {
    if pack.configuration.is_empty() {
        return Ok(Vec::new());
    }
    let ctx = Ctx::from_state(state, scope).await?;
    let locale = ctx.organization_locale().await?;
    Ok(pack
        .configuration
        .iter()
        .map(|configuration| ConfigurationPlanResponse {
            folder: configuration.folder.clone(),
            name: configuration.name(&locale),
        })
        .collect())
}

pub async fn apply(
    state: &AppState,
    scope: &AccessScope,
    ip: Option<String>,
    pack: &PluginPack,
    skip: bool,
) -> Result<(Vec<ConfigurationResultResponse>, bool), AppError> {
    if pack.configuration.is_empty() {
        return Ok((Vec::new(), false));
    }
    let ctx = Ctx::from_state(state, scope).await?;
    let locale = ctx.organization_locale().await?;
    let mut results = Vec::with_capacity(pack.configuration.len());
    let mut failed = false;
    for configuration in &pack.configuration {
        let name = configuration.name(&locale);
        let Some(package) = configuration.for_locale(&locale).filter(|_| !skip) else {
            results.push(ConfigurationResultResponse {
                folder: configuration.folder.clone(),
                name,
                status: SKIPPED,
                error: None,
            });
            continue;
        };
        let outcome = apply_one(&ctx, ip.clone(), package.clone()).await;
        results.push(ConfigurationResultResponse {
            folder: configuration.folder.clone(),
            name,
            status: if outcome.is_ok() { APPLIED } else { FAILED },
            error: outcome.as_ref().err().map(PackPluginError::from_error),
        });
        if let Err(error) = outcome {
            tracing::warn!(
                pack = pack.manifest.key,
                folder = configuration.folder,
                "pack configuration failed: {error}"
            );
            failed = true;
        }
    }
    Ok((results, failed))
}

async fn apply_one(
    ctx: &Ctx<'_>,
    ip: Option<String>,
    package: serde_json::Value,
) -> Result<(), AppError> {
    let service = configuration_packages(ctx)?;
    let source = PackageSource::Package(package);
    let plan = service.plan(ctx, source.clone()).await?;
    if !plan.valid {
        return Err(AppError::invalid_fields_code(
            PACK_CONFIGURATION_INVALID,
            "the configuration package of the pack is not valid here",
            plan.issues
                .iter()
                .map(|issue| FieldViolation::new(issue.path.clone(), issue.message.clone()))
                .collect(),
        ));
    }
    service
        .apply(
            ctx,
            ApplyCommand {
                source,
                decisions: HashMap::new(),
                fingerprint: plan.fingerprint,
                ip,
            },
        )
        .await?;
    Ok(())
}

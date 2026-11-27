use std::path::PathBuf;
use std::sync::OnceLock;

use aphel_kernel::errors::AppError;
use aphel_sdk::platform::api::state::AppState;
use aphel_sdk::platform::domain::access::AccessScope;
use aphel_sdk::platform::modules::runtime_catalog::BundledInstall;

use crate::http::{InstallOutcome, InstallParams, install_package};
use crate::package::read_package;
use crate::store;

const BUNDLE_DIR_VAR: &str = "PLUGIN_BUNDLE_DIR";
const DEFAULT_DIR: &str = "plugin-bundle";
const EXTENSION: &str = "aphelplugin";
const MISSING: &str = "plugin_bundle_missing";

pub fn bundle_dir() -> &'static Option<PathBuf> {
    static DIR: OnceLock<Option<PathBuf>> = OnceLock::new();
    DIR.get_or_init(|| {
        std::env::var(BUNDLE_DIR_VAR)
            .ok()
            .map(|value| value.trim().to_owned())
            .filter(|value| !value.is_empty())
            .map(PathBuf::from)
            .or_else(|| {
                std::env::current_exe()
                    .ok()
                    .and_then(|exe| exe.parent().map(|dir| dir.join(DEFAULT_DIR)))
                    .filter(|dir| dir.is_dir())
            })
            .or_else(|| {
                std::env::current_dir().ok().and_then(|current| {
                    current
                        .ancestors()
                        .map(|dir| dir.join(DEFAULT_DIR))
                        .find(|dir| dir.is_dir())
                })
            })
    })
}

fn missing(key: &str) -> AppError {
    AppError::not_found_code(
        MISSING,
        format!(
            "no package of the plugin {key} in the plugin bundle folder ({}); put {key}-<version>.{EXTENSION} there and apply the blueprint again",
            bundle_dir().as_ref().map_or_else(
                || BUNDLE_DIR_VAR.to_owned(),
                |dir| dir.display().to_string()
            )
        ),
    )
}

async fn package_bytes(key: &str) -> Result<Vec<u8>, AppError> {
    let Some(dir) = bundle_dir() else {
        return Err(missing(key));
    };
    let prefix = format!("{key}-");
    let mut entries = match tokio::fs::read_dir(dir).await {
        Ok(entries) => entries,
        Err(_) => return Err(missing(key)),
    };
    let mut best: Option<(semver::Version, Vec<u8>)> = None;
    while let Ok(Some(entry)) = entries.next_entry().await {
        let path = entry.path();
        let named = path
            .file_name()
            .and_then(|name| name.to_str())
            .is_some_and(|name| name.starts_with(&prefix));
        if !named || path.extension().and_then(|ext| ext.to_str()) != Some(EXTENSION) {
            continue;
        }
        let Ok(bytes) = tokio::fs::read(&path).await else {
            continue;
        };
        let Ok(package) = read_package(&bytes) else {
            tracing::warn!(path = %path.display(), "ignoring an unreadable bundled plugin package");
            continue;
        };
        if package.manifest.key != key {
            continue;
        }
        let Ok(version) = semver::Version::parse(&package.manifest.version) else {
            continue;
        };
        if best.as_ref().is_none_or(|(current, _)| &version > current) {
            best = Some((version, bytes));
        }
    }
    best.map(|(_, bytes)| bytes).ok_or_else(|| missing(key))
}

pub async fn install(
    state: &AppState,
    scope: &AccessScope,
    key: &str,
) -> Result<BundledInstall, AppError> {
    if store::find(&state.db()?, key).await?.is_some() {
        return Ok(BundledInstall::AlreadyInstalled);
    }
    let bytes = package_bytes(key).await?;
    let version = read_package(&bytes)?.manifest.version;
    let params = InstallParams {
        dry_run: false,
        acknowledge_conflicts: false,
        acknowledge_web_version: Some(version),
    };
    match install_package(state, scope, None, &bytes, &[], &params).await? {
        InstallOutcome::Installed(_) => Ok(BundledInstall::Installed),
        InstallOutcome::Consent(_) => Err(AppError::conflict_code(
            "plugin_bundle_needs_review",
            format!(
                "the plugin {key} needs a review before installing; install it from the plugins screen"
            ),
        )),
    }
}

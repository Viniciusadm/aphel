use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

use anyhow::{Context, Result, bail};
use serde::Deserialize;

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Config {
    pub url: String,
    pub token: String,
    #[serde(default)]
    pub state_dir: Option<PathBuf>,
    #[serde(default)]
    pub upload: UploadConfig,
    #[serde(default)]
    pub sources: BTreeMap<String, SourceConfig>,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct UploadConfig {
    #[serde(default = "default_files_per_minute")]
    pub files_per_minute: u32,
    #[serde(default = "default_scan_minutes")]
    pub scan_minutes: u32,
    #[serde(default = "default_settle_seconds")]
    pub settle_seconds: u32,
}

impl Default for UploadConfig {
    fn default() -> Self {
        Self {
            files_per_minute: default_files_per_minute(),
            scan_minutes: default_scan_minutes(),
            settle_seconds: default_settle_seconds(),
        }
    }
}

fn default_files_per_minute() -> u32 {
    120
}

fn default_scan_minutes() -> u32 {
    10
}

fn default_settle_seconds() -> u32 {
    60
}

#[derive(Debug, Clone, Deserialize)]
#[serde(tag = "kind", rename_all = "lowercase", deny_unknown_fields)]
pub enum SourceConfig {
    Firebird(FirebirdConfig),
}

impl SourceConfig {
    pub fn kind(&self) -> &'static str {
        match self {
            Self::Firebird(_) => "firebird",
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct FirebirdConfig {
    #[serde(default = "default_host")]
    pub host: String,
    #[serde(default = "default_firebird_port")]
    pub port: u16,
    pub database: String,
    pub user: String,
    pub password: String,
    #[serde(default = "default_charset")]
    pub charset: String,
}

fn default_host() -> String {
    "127.0.0.1".to_owned()
}

fn default_firebird_port() -> u16 {
    3050
}

fn default_charset() -> String {
    "UTF8".to_owned()
}

impl Config {
    pub fn load(path: &Path) -> Result<Self> {
        let text = std::fs::read_to_string(path)
            .with_context(|| format!("cannot read the configuration file {}", path.display()))?;
        let mut config: Config = toml::from_str(&text)
            .with_context(|| format!("invalid configuration in {}", path.display()))?;
        config.url = config.url.trim().trim_end_matches('/').to_owned();
        if !(config.url.starts_with("http://") || config.url.starts_with("https://")) {
            bail!("url must start with http:// or https://, for example http://doc01:3000");
        }
        if !config.token.trim().starts_with("apc_") {
            bail!("token must be the connector token shown in Aphel (it starts with apc_)");
        }
        config.token = config.token.trim().to_owned();
        if config.upload.files_per_minute == 0 || config.upload.scan_minutes == 0 {
            bail!("upload.files_per_minute and upload.scan_minutes must be greater than zero");
        }
        if config.state_dir.is_none() {
            config.state_dir = Some(state_dir_for(path));
        }
        Ok(config)
    }

    pub fn state_dir(&self) -> &Path {
        self.state_dir.as_deref().unwrap_or(Path::new("state"))
    }
}

pub const LEGACY_FILE: &str = "aphel-connector.toml";

pub fn legacy_path() -> Option<PathBuf> {
    std::env::current_exe()
        .ok()
        .and_then(|exe| exe.parent().map(|dir| dir.join(LEGACY_FILE)))
}

pub fn standard_path() -> PathBuf {
    #[cfg(windows)]
    if let Some(root) = std::env::var_os("PROGRAMDATA") {
        return PathBuf::from(root)
            .join("Aphel")
            .join("Connector")
            .join("config.toml");
    }
    #[cfg(not(windows))]
    if let Some(root) = std::env::var_os("XDG_CONFIG_HOME") {
        return PathBuf::from(root)
            .join("aphel-connector")
            .join("config.toml");
    }
    #[cfg(not(windows))]
    if let Some(root) = std::env::var_os("HOME") {
        return PathBuf::from(root)
            .join(".config")
            .join("aphel-connector")
            .join("config.toml");
    }
    PathBuf::from(LEGACY_FILE)
}

pub fn default_path() -> PathBuf {
    legacy_path()
        .filter(|path| path.exists())
        .unwrap_or_else(standard_path)
}

pub fn state_dir_for(path: &Path) -> PathBuf {
    path.parent().unwrap_or(Path::new(".")).join("state")
}

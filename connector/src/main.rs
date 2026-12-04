mod api;
mod config;
mod firebird;
mod folders;
mod index;
mod logging;
#[cfg(windows)]
mod service;
mod setup;

use std::future::Future;
use std::io::IsTerminal;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use anyhow::{Result, anyhow};
use clap::{Parser, Subcommand};
use serde_json::{Map, Value};
use tokio::sync::{Notify, RwLock, Semaphore, watch};

use crate::api::{AgentConfig, Api};
use crate::config::{Config, SourceConfig};
use crate::index::Index;

const CONFIG_REFRESH: Duration = Duration::from_secs(60);
const RETRY_DELAY: Duration = Duration::from_secs(15);
const QUERY_TIMEOUT: Duration = Duration::from_secs(60);
const PARALLEL_QUERIES: usize = 4;

#[derive(Parser)]
#[command(name = "aphel-connector", version, about = "Aphel local connector")]
struct Cli {
    #[arg(
        long,
        global = true,
        help = "Configuration file (default: aphel-connector.toml next to the program)"
    )]
    config: Option<PathBuf>,
    #[command(subcommand)]
    command: Option<Command>,
}

#[derive(Subcommand)]
enum Command {
    #[command(about = "Run the connector (the default; use this as the Windows service command)")]
    Run,
    #[command(
        about = "Check the configuration, the connection to Aphel, the folders and the local sources, without sending anything"
    )]
    Check,
    #[command(
        about = "Ask for Aphel's address and the connector token and write the configuration file"
    )]
    Setup,
    #[command(
        about = "Install the connector as a Windows service that starts with the computer, and start it (as administrator)"
    )]
    Install,
    #[command(about = "Stop and remove the Windows service (as administrator)")]
    Uninstall,
    #[command(hide = true)]
    Service,
}

fn main() {
    let cli = Cli::parse();
    let path = cli.config.clone().unwrap_or_else(config::default_path);
    logging::init(&path.with_file_name("connector.log"));
    let interactive = cli.command.is_none() && std::io::stdin().is_terminal();
    let outcome = match cli.command {
        Some(Command::Service) => service(path),
        Some(Command::Install) => install(&path),
        Some(Command::Uninstall) => uninstall(),
        Some(Command::Setup) => setup::write(&path),
        command => match tokio::runtime::Runtime::new() {
            Ok(runtime) => runtime.block_on(async {
                if interactive {
                    return wizard(&path).await;
                }
                let config = Config::load(&path)?;
                match command {
                    Some(Command::Check) => check(config).await,
                    _ => run(config, shutdown()).await,
                }
            }),
            Err(error) => Err(error.into()),
        },
    };
    if let Err(error) = &outcome {
        eprintln!("error: {error:#}");
    }
    if interactive {
        setup::pause();
    }
    if outcome.is_err() {
        std::process::exit(1);
    }
}

async fn shutdown() {
    let _ = tokio::signal::ctrl_c().await;
}

async fn wizard(path: &Path) -> Result<()> {
    println!("Aphel connector {}\n", env!("CARGO_PKG_VERSION"));
    if !path.exists() {
        setup::write(path)?;
    }
    check(Config::load(path)?).await?;
    println!();
    if cfg!(windows) {
        if setup::confirm("Install it as a Windows service that starts with the computer? [y/N] ")?
        {
            install(path)?;
        } else {
            println!(
                "Not installed. Run `aphel-connector.exe install` as administrator to install it later."
            );
        }
    } else {
        println!("Run `aphel-connector run` to start it.");
    }
    Ok(())
}

#[cfg(windows)]
fn service(path: PathBuf) -> Result<()> {
    service::start(path)
}

#[cfg(not(windows))]
fn service(_path: PathBuf) -> Result<()> {
    Err(anyhow!(
        "the service command only exists on Windows; use run"
    ))
}

#[cfg(windows)]
fn install(path: &Path) -> Result<()> {
    Config::load(path)?;
    service::install(path)
}

#[cfg(not(windows))]
fn install(_path: &Path) -> Result<()> {
    Err(anyhow!(
        "install only exists on Windows; run the connector with your system's service manager"
    ))
}

#[cfg(windows)]
fn uninstall() -> Result<()> {
    service::uninstall()
}

#[cfg(not(windows))]
fn uninstall() -> Result<()> {
    Err(anyhow!("uninstall only exists on Windows"))
}

fn host_name() -> String {
    std::env::var("COMPUTERNAME")
        .or_else(|_| std::env::var("HOSTNAME"))
        .ok()
        .or_else(|| std::fs::read_to_string("/etc/hostname").ok())
        .map(|name| name.trim().to_owned())
        .filter(|name| !name.is_empty())
        .unwrap_or_else(|| "unknown".to_owned())
}

pub(crate) async fn run(config: Config, stop_signal: impl Future<Output = ()>) -> Result<()> {
    let api = Api::new(&config.url, &config.token)?;
    let index = Arc::new(Index::open(config.state_dir())?);
    let config = Arc::new(config);
    let remote: Arc<RwLock<Option<AgentConfig>>> = Arc::new(RwLock::new(None));
    let reload = Arc::new(Notify::new());
    let folders_changed = Arc::new(Notify::new());
    let (stop, stopped) = watch::channel(false);
    tracing::info!(version = env!("CARGO_PKG_VERSION"), url = %config.url, sources = ?config.sources.keys().collect::<Vec<_>>(), "connector starting");

    let refresher = tokio::spawn(refresh_loop(
        api.clone(),
        Arc::clone(&config),
        Arc::clone(&remote),
        Arc::clone(&reload),
        Arc::clone(&folders_changed),
        stopped.clone(),
    ));
    let queries = tokio::spawn(query_loop(
        api.clone(),
        Arc::clone(&config),
        stopped.clone(),
    ));
    let scanner = tokio::spawn(scan_loop(
        api,
        Arc::clone(&config),
        index,
        Arc::clone(&remote),
        reload,
        folders_changed,
        stopped,
    ));

    stop_signal.await;
    tracing::info!("stopping");
    let _ = stop.send(true);
    let _ = tokio::time::timeout(Duration::from_secs(20), async {
        let _ = refresher.await;
        let _ = queries.await;
        let _ = scanner.await;
    })
    .await;
    Ok(())
}

async fn refresh_loop(
    api: Api,
    config: Arc<Config>,
    remote: Arc<RwLock<Option<AgentConfig>>>,
    reload: Arc<Notify>,
    folders_changed: Arc<Notify>,
    mut stopped: watch::Receiver<bool>,
) {
    let host = host_name();
    let local: Vec<String> = config.sources.keys().cloned().collect();
    loop {
        match api.config().await {
            Ok(fresh) => {
                let changed = remote
                    .read()
                    .await
                    .as_ref()
                    .is_none_or(|current| current.folders != fresh.folders);
                for source in &fresh.sources {
                    match config.sources.get(&source.key) {
                        None => {
                            tracing::debug!(source = %source.key, "source declared in Aphel is not configured here")
                        }
                        Some(local) if local.kind() != source.kind => tracing::warn!(
                            source = %source.key,
                            "source is declared as {} in Aphel but configured as {} here",
                            source.kind,
                            local.kind()
                        ),
                        Some(_) => {}
                    }
                }
                if changed {
                    tracing::info!(connector = %fresh.name, folders = fresh.folders.len(), "configuration loaded");
                }
                *remote.write().await = Some(fresh);
                if changed {
                    folders_changed.notify_one();
                }
                if let Err(error) = api.heartbeat(&host, &local).await {
                    tracing::warn!("heartbeat failed: {error:#}");
                }
            }
            Err(error) => tracing::warn!("cannot load the configuration from Aphel: {error:#}"),
        }
        tokio::select! {
            _ = tokio::time::sleep(CONFIG_REFRESH) => {}
            _ = reload.notified() => {}
            _ = stopped.changed() => return,
        }
    }
}

async fn query_loop(api: Api, config: Arc<Config>, mut stopped: watch::Receiver<bool>) {
    if config.sources.is_empty() {
        let _ = stopped.changed().await;
        return;
    }
    let slots = Arc::new(Semaphore::new(PARALLEL_QUERIES));
    loop {
        let Ok(permit) = Arc::clone(&slots).acquire_owned().await else {
            return;
        };
        let next = tokio::select! {
            next = api.next_request(25) => next,
            _ = stopped.changed() => return,
        };
        match next {
            Ok(None) => drop(permit),
            Ok(Some(request)) => {
                let api = api.clone();
                let config = Arc::clone(&config);
                tokio::spawn(async move {
                    let started = std::time::Instant::now();
                    let result =
                        execute(&config, &request.source, &request.statement, request.params).await;
                    match &result {
                        Ok(rows) => {
                            tracing::info!(source = %request.source, query = %request.query, rows = rows.len(), ms = started.elapsed().as_millis() as u64, "query answered")
                        }
                        Err(error) => {
                            tracing::warn!(source = %request.source, query = %request.query, "query failed: {error}")
                        }
                    }
                    if let Err(error) = api.answer(&request.id, result).await {
                        tracing::warn!("cannot send the query answer: {error:#}");
                    }
                    drop(permit);
                });
            }
            Err(error) => {
                drop(permit);
                tracing::warn!("cannot ask Aphel for queries: {error:#}");
                tokio::select! {
                    _ = tokio::time::sleep(RETRY_DELAY) => {}
                    _ = stopped.changed() => return,
                }
            }
        }
    }
}

async fn execute(
    config: &Config,
    source: &str,
    statement: &str,
    params: Value,
) -> Result<Vec<Map<String, Value>>, String> {
    let Some(source_config) = config.sources.get(source).cloned() else {
        return Err(format!(
            "source {source} is not configured on this connector"
        ));
    };
    let statement = statement.to_owned();
    let work = tokio::task::spawn_blocking(move || match source_config {
        SourceConfig::Firebird(firebird) => firebird::run(&firebird, &statement, &params),
    });
    match tokio::time::timeout(QUERY_TIMEOUT, work).await {
        Ok(Ok(Ok(rows))) => Ok(rows),
        Ok(Ok(Err(error))) => Err(format!("{error:#}")),
        Ok(Err(error)) => Err(format!("query stopped: {error}")),
        Err(_) => Err(format!(
            "the local source did not answer in {} seconds",
            QUERY_TIMEOUT.as_secs()
        )),
    }
}

async fn scan_loop(
    api: Api,
    config: Arc<Config>,
    index: Arc<Index>,
    remote: Arc<RwLock<Option<AgentConfig>>>,
    reload: Arc<Notify>,
    folders_changed: Arc<Notify>,
    mut stopped: watch::Receiver<bool>,
) {
    let interval = Duration::from_secs(u64::from(config.upload.scan_minutes) * 60);
    loop {
        let folders = remote
            .read()
            .await
            .as_ref()
            .map(|current| current.folders.clone())
            .unwrap_or_default();
        for folder in &folders {
            if *stopped.borrow() {
                return;
            }
            let report = folders::scan_folder(
                &api,
                Arc::clone(&index),
                folder,
                &config.upload,
                stopped.clone(),
            )
            .await;
            if report.sent > 0 || report.too_large > 0 || report.failed {
                tracing::info!(
                    folder = %folder.path,
                    sent = report.sent,
                    unchanged = report.unchanged,
                    too_large = report.too_large,
                    complete = !report.failed && !report.unknown_folder,
                    "folder scanned"
                );
            }
            if report.unknown_folder {
                reload.notify_one();
                break;
            }
        }
        tokio::select! {
            _ = tokio::time::sleep(interval) => {}
            _ = folders_changed.notified() => {}
            _ = stopped.changed() => return,
        }
    }
}

async fn check(config: Config) -> Result<()> {
    println!("Aphel: {}", config.url);
    let api = Api::new(&config.url, &config.token)?;
    let remote = api.config().await.map_err(|error| anyhow!("{error:#}"))?;
    println!(
        "  connected as \"{}\" ({})",
        remote.name, remote.connector_id
    );
    let index = Index::open(config.state_dir())?;
    println!(
        "  local index: {} files already sent ({})",
        index.count()?,
        config.state_dir().display()
    );
    println!("Folders ({}):", remote.folders.len());
    for folder in &remote.folders {
        let path = std::path::Path::new(&folder.path);
        if !path.is_dir() {
            println!("  {}: NOT FOUND or not reachable", folder.path);
            continue;
        }
        let mut pending = 0u64;
        let mut bytes = 0u64;
        let unchanged = folders::walk(folder, &index, config.upload.settle_seconds, |candidate| {
            pending += 1;
            bytes += candidate.size;
            true
        })?;
        let minutes = pending.div_ceil(u64::from(config.upload.files_per_minute));
        println!(
            "  {}: {pending} files to send ({:.1} MB, about {minutes} min), {unchanged} already sent; extensions {}; subfolders {}",
            folder.path,
            bytes as f64 / 1_048_576.0,
            if folder.extensions.is_empty() {
                "all".to_owned()
            } else {
                folder.extensions.join(", ")
            },
            if folder.include_subfolders {
                "yes"
            } else {
                "no"
            },
        );
    }
    println!("Sources:");
    for source in &remote.sources {
        match config.sources.get(&source.key) {
            None => println!(
                "  {} ({}): declared in Aphel, not configured here",
                source.key, source.kind
            ),
            Some(SourceConfig::Firebird(firebird)) => {
                let firebird = firebird.clone();
                match tokio::task::spawn_blocking(move || firebird::check(&firebird)).await? {
                    Ok(version) => {
                        println!("  {} (firebird): connected, server {version}", source.key)
                    }
                    Err(error) => println!("  {} (firebird): FAILED: {error:#}", source.key),
                }
            }
        }
    }
    for key in config.sources.keys() {
        if !remote.sources.iter().any(|source| &source.key == key) {
            println!("  {key}: configured here but no module or plugin in Aphel declares it");
        }
    }
    Ok(())
}

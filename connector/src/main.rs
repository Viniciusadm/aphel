mod api;
mod config;
mod filing;
mod firebird;
mod folders;
mod history;
mod index;
mod logging;
#[cfg(windows)]
mod panel;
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
use crate::history::History;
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
        help = "Configuration file (default: config.toml in ProgramData\\Aphel\\Connector, or aphel-connector.toml next to the program when it exists)"
    )]
    config: Option<PathBuf>,
    #[arg(long, global = true, hide = true)]
    wait: bool,
    #[command(subcommand)]
    command: Option<Command>,
}

#[derive(Subcommand)]
enum Command {
    #[command(about = "Run the connector in this window until Ctrl+C")]
    Run,
    #[command(
        about = "Check the configuration, the connection to Aphel, the folders and the local sources, without sending anything"
    )]
    Check,
    #[command(
        about = "Write Aphel's address and the connector token in the configuration file, asking for them when not given"
    )]
    Setup {
        #[arg(long)]
        url: Option<String>,
        #[arg(long)]
        token: Option<String>,
        #[arg(
            long,
            help = "Restart the Windows service afterwards when it is installed"
        )]
        restart: bool,
    },
    #[command(
        about = "Install or update the Windows service in Program Files and start it (as administrator)"
    )]
    Install,
    #[command(about = "Stop and remove the Windows service (as administrator)")]
    Uninstall,
    #[command(about = "Start the Windows service (as administrator)")]
    Start,
    #[command(about = "Stop the Windows service (as administrator)")]
    Stop,
    #[command(about = "Restart the Windows service (as administrator)")]
    Restart,
    #[command(about = "Show the configuration and the service state")]
    Status {
        #[arg(long)]
        json: bool,
    },
    #[command(about = "Show the last files sent and what Aphel did with each one")]
    History {
        #[arg(long)]
        json: bool,
        #[arg(long, default_value_t = 100)]
        limit: usize,
    },
    #[command(about = "Open the connector window", alias = "config")]
    Panel,
    #[command(hide = true)]
    Service,
}

fn main() {
    let cli = Cli::parse();
    let path = cli.config.clone().unwrap_or_else(config::default_path);
    logging::init(&path.with_file_name("connector.log"));
    let interactive = cli.command.is_none() && std::io::stdin().is_terminal();
    let outcome = match cli.command {
        Some(Command::Service) => dispatch(path.clone()),
        Some(Command::Install) => install(&path),
        Some(Command::Uninstall) => windows_only(platform::uninstall),
        Some(Command::Start) => windows_only(platform::start),
        Some(Command::Stop) => windows_only(platform::stop),
        Some(Command::Restart) => windows_only(platform::restart),
        Some(Command::Panel) => open_panel(&path),
        Some(Command::Status { json }) => status(&path, json),
        Some(Command::History { json, limit }) => show_history(&path, json, limit),
        Some(Command::Setup {
            url,
            token,
            restart,
        }) => setup_command(&path, url, token, restart),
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
                .map(Done::from)
            }),
            Err(error) => Err(error.into()),
        },
    };
    if let Err(error) = &outcome {
        eprintln!("\nerror: {error:#}");
    }
    if (interactive || cli.wait) && !matches!(outcome, Ok(Done::Detached)) {
        setup::pause();
    }
    if outcome.is_err() {
        std::process::exit(1);
    }
}

enum Done {
    Finished,
    Detached,
}

impl From<()> for Done {
    fn from((): ()) -> Self {
        Done::Finished
    }
}

fn windows_only(action: fn() -> Result<()>) -> Result<Done> {
    action().map(Done::from)
}

async fn shutdown() {
    let _ = tokio::signal::ctrl_c().await;
}

fn setup_command(
    path: &Path,
    url: Option<String>,
    token: Option<String>,
    restart: bool,
) -> Result<Done> {
    match (url, token) {
        (Some(url), Some(token)) => {
            setup::save(path, &url, &token)?;
            println!("Saved {}.", path.display());
        }
        (None, None) => setup::write(path)?,
        _ => {
            return Err(anyhow!(
                "give both --url and --token, or neither to be asked"
            ));
        }
    }
    if restart && platform::state().is_some() {
        platform::restart()?;
    }
    Ok(Done::Finished)
}

fn status(path: &Path, json: bool) -> Result<Done> {
    let config = Config::load(path);
    let state = platform::state();
    let token_hint = config
        .as_ref()
        .ok()
        .map(|config| format!("{}…", config.token.chars().take(10).collect::<String>()));
    if json {
        println!(
            "{}",
            serde_json::json!({
                "version": env!("CARGO_PKG_VERSION"),
                "config_path": path.display().to_string(),
                "configured": config.is_ok(),
                "config_error": config.as_ref().err().map(|error| format!("{error:#}")),
                "url": config.as_ref().ok().map(|config| config.url.clone()),
                "token": config.as_ref().ok().map(|config| config.token.clone()),
                "token_hint": token_hint,
                "sources": config.as_ref().ok().map(|config| config.sources.keys().cloned().collect::<Vec<_>>()),
                "service": state,
                "elevated": platform::elevated(),
                "log_path": path.with_file_name("connector.log").display().to_string(),
                "state_dir": config::state_dir_for(path).display().to_string(),
            })
        );
        return Ok(Done::Finished);
    }
    println!("Aphel connector {}", env!("CARGO_PKG_VERSION"));
    println!("  configuration  {}", path.display());
    match &config {
        Ok(config) => {
            println!("  Aphel          {}", config.url);
            println!("  token          {}", token_hint.unwrap_or_default());
        }
        Err(error) => println!("  NOT CONFIGURED {error:#}"),
    }
    println!(
        "  service        {}",
        state.unwrap_or(if cfg!(windows) { "not installed" } else { "-" })
    );
    println!(
        "  log            {}",
        path.with_file_name("connector.log").display()
    );
    Ok(Done::Finished)
}

fn show_history(path: &Path, json: bool, limit: usize) -> Result<Done> {
    let events = history::recent(&config::state_dir_for(path), limit)?;
    if json {
        println!("{}", serde_json::to_string(&events)?);
        return Ok(Done::Finished);
    }
    if events.is_empty() {
        println!("No file sent yet.");
    }
    for event in events {
        println!(
            "{}  {:<9}  {}{}",
            event.at,
            event.status,
            event.path,
            event
                .detail
                .map(|detail| format!("  ({detail})"))
                .unwrap_or_default()
        );
    }
    Ok(Done::Finished)
}

async fn wizard(path: &Path) -> Result<Done> {
    println!("Aphel connector {}\n", env!("CARGO_PKG_VERSION"));
    if cfg!(windows) && platform::state().is_some() {
        return open_panel(path);
    }
    if Config::load(path).is_err() {
        setup::write(path)?;
    }
    check(Config::load(path)?).await?;
    println!();
    if !cfg!(windows) {
        println!("Run `aphel-connector run` to start it.");
        return Ok(Done::Finished);
    }
    if !setup::confirm("Install it as a Windows service that starts with the computer? [y/N] ")? {
        println!("Not installed. Open the program again when you want to install it.");
        return Ok(Done::Finished);
    }
    install(path)?;
    open_panel(&config::standard_path())
}

fn install(path: &Path) -> Result<Done> {
    if !cfg!(windows) {
        return Err(anyhow!(
            "install only exists on Windows; run the connector with your system's service manager"
        ));
    }
    if !platform::elevated() {
        println!("Asking Windows for administrator rights to install the service...");
        return platform::elevate(&["--config", &path.display().to_string(), "--wait", "install"])
            .map(Done::from);
    }
    platform::install(path).map(Done::from)
}

fn open_panel(path: &Path) -> Result<Done> {
    if !cfg!(windows) {
        return status(path, false);
    }
    platform::panel(path)?;
    Ok(Done::Detached)
}

fn dispatch(path: PathBuf) -> Result<Done> {
    platform::dispatch(path).map(Done::from)
}

#[cfg(windows)]
mod platform {
    use std::path::{Path, PathBuf};

    use anyhow::{Context, Result, anyhow};

    use crate::config::{self, Config};
    use crate::{panel, service};

    pub use service::{dispatch, elevated, restart, start, state, stop, uninstall};

    pub fn panel(path: &Path) -> Result<()> {
        panel::open(path)
    }

    pub fn elevate(arguments: &[&str]) -> Result<()> {
        let quoted = |value: &str| format!("'{}'", value.replace('\'', "''"));
        let exe = std::env::current_exe()?;
        let list = arguments
            .iter()
            .map(|argument| quoted(&format!("\"{argument}\"")))
            .collect::<Vec<_>>()
            .join(",");
        let status = std::process::Command::new("powershell.exe")
            .args([
                "-NoProfile",
                "-Command",
                &format!(
                    "try {{ $p = Start-Process -FilePath {} -ArgumentList {list} -Verb RunAs -Wait -PassThru; exit $p.ExitCode }} catch {{ exit 1223 }}",
                    quoted(&exe.display().to_string())
                ),
            ])
            .status()?;
        match status.code() {
            Some(0) => Ok(()),
            Some(1223) => Err(anyhow!("Windows did not give administrator rights")),
            _ => Err(anyhow!(
                "the installation did not finish; see the other window or connector.log"
            )),
        }
    }

    fn copy_dir(from: &Path, to: &Path) -> Result<()> {
        std::fs::create_dir_all(to)?;
        for entry in std::fs::read_dir(from)? {
            let entry = entry?;
            let target = to.join(entry.file_name());
            if entry.file_type()?.is_dir() {
                copy_dir(&entry.path(), &target)?;
            } else {
                std::fs::copy(entry.path(), target)?;
            }
        }
        Ok(())
    }

    pub fn install(path: &Path) -> Result<()> {
        let target_config = config::standard_path();
        let program_files =
            std::env::var_os("ProgramFiles").ok_or_else(|| anyhow!("ProgramFiles is not set"))?;
        let install_dir = PathBuf::from(program_files).join("Aphel").join("Connector");
        if let Some(parent) = target_config.parent() {
            std::fs::create_dir_all(parent)
                .with_context(|| format!("cannot create {}", parent.display()))?;
        }
        std::fs::create_dir_all(&install_dir)
            .with_context(|| format!("cannot create {}", install_dir.display()))?;
        if !target_config.exists() {
            if path.exists() && path != target_config {
                std::fs::copy(path, &target_config)?;
                let legacy_state = config::state_dir_for(path);
                let state = config::state_dir_for(&target_config);
                if legacy_state.is_dir() && !state.exists() {
                    copy_dir(&legacy_state, &state)?;
                }
                println!("Moved the configuration to {}.", target_config.display());
            } else {
                crate::setup::write(&target_config)?;
            }
        }
        Config::load(&target_config)?;
        if state().is_some_and(|state| state != "stopped") {
            stop()?;
        }
        let source = std::env::current_exe()?;
        let target = install_dir.join("aphel-connector.exe");
        if !same_file(&source, &target) {
            std::fs::copy(&source, &target)
                .with_context(|| format!("cannot copy the program to {}", target.display()))?;
            println!("Copied the program to {}.", target.display());
        }
        service::install(&target, &target_config)
    }

    fn same_file(left: &Path, right: &Path) -> bool {
        match (std::fs::canonicalize(left), std::fs::canonicalize(right)) {
            (Ok(left), Ok(right)) => left == right,
            _ => false,
        }
    }
}

#[cfg(not(windows))]
mod platform {
    use std::path::{Path, PathBuf};

    use anyhow::{Result, anyhow};

    fn unavailable() -> Result<()> {
        Err(anyhow!("this command only exists on Windows"))
    }

    pub fn dispatch(_path: PathBuf) -> Result<()> {
        unavailable()
    }
    pub fn uninstall() -> Result<()> {
        unavailable()
    }
    pub fn start() -> Result<()> {
        unavailable()
    }
    pub fn stop() -> Result<()> {
        unavailable()
    }
    pub fn restart() -> Result<()> {
        unavailable()
    }
    pub fn install(_path: &Path) -> Result<()> {
        unavailable()
    }
    pub fn panel(_path: &Path) -> Result<()> {
        unavailable()
    }
    pub fn elevate(_arguments: &[&str]) -> Result<()> {
        unavailable()
    }
    pub fn state() -> Option<&'static str> {
        None
    }
    pub fn elevated() -> bool {
        false
    }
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
    let history = History::open(config.state_dir());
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
                &history,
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
    let scratch =
        std::env::temp_dir().join(format!("aphel-connector-check-{}", std::process::id()));
    let (index, in_use) = match Index::open(config.state_dir()) {
        Ok(index) => (index, false),
        Err(_) => (Index::open(&scratch)?, true),
    };
    if in_use {
        println!(
            "  local index: in use by the running service; the counts below include files already sent"
        );
    } else {
        println!(
            "  local index: {} files already sent ({})",
            index.count()?,
            config.state_dir().display()
        );
    }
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
    drop(index);
    if in_use {
        let _ = std::fs::remove_dir_all(&scratch);
    }
    Ok(())
}

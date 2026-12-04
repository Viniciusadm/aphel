use std::ffi::{OsStr, OsString};
use std::path::{Path, PathBuf};
use std::sync::OnceLock;
use std::time::Duration;

use anyhow::{Context, Result, anyhow};
use windows_service::service::{
    ServiceAccess, ServiceAction, ServiceActionType, ServiceControl, ServiceControlAccept,
    ServiceErrorControl, ServiceExitCode, ServiceFailureActions, ServiceFailureResetPeriod,
    ServiceInfo, ServiceStartType, ServiceState, ServiceStatus, ServiceType,
};
use windows_service::service_control_handler::{self, ServiceControlHandlerResult};
use windows_service::service_manager::{ServiceManager, ServiceManagerAccess};
use windows_service::{define_windows_service, service_dispatcher};

use crate::config::Config;

pub const NAME: &str = "AphelConnector";
const ADMIN: &str = "run aphel-connector.exe as administrator (right click › Run as administrator)";

static CONFIG_PATH: OnceLock<PathBuf> = OnceLock::new();

define_windows_service!(ffi_service_main, service_main);

pub fn dispatch(config: PathBuf) -> Result<()> {
    let _ = CONFIG_PATH.set(config);
    service_dispatcher::start(NAME, ffi_service_main)
        .context("this command is run by the Windows service manager; use install instead")
}

fn service_main(_arguments: Vec<OsString>) {
    if let Err(error) = serve() {
        tracing::error!("service stopped: {error:#}");
    }
}

fn status(state: ServiceState, accept: ServiceControlAccept, code: u32) -> ServiceStatus {
    ServiceStatus {
        service_type: ServiceType::OWN_PROCESS,
        current_state: state,
        controls_accepted: accept,
        exit_code: if code == 0 {
            ServiceExitCode::Win32(0)
        } else {
            ServiceExitCode::ServiceSpecific(code)
        },
        checkpoint: 0,
        wait_hint: Duration::from_secs(30),
        process_id: None,
    }
}

fn serve() -> Result<()> {
    let (stop, mut stopped) = tokio::sync::watch::channel(false);
    let handle = service_control_handler::register(NAME, move |control| match control {
        ServiceControl::Stop | ServiceControl::Shutdown => {
            let _ = stop.send(true);
            ServiceControlHandlerResult::NoError
        }
        ServiceControl::Interrogate => ServiceControlHandlerResult::NoError,
        _ => ServiceControlHandlerResult::NotImplemented,
    })?;
    handle.set_service_status(status(
        ServiceState::Running,
        ServiceControlAccept::STOP | ServiceControlAccept::SHUTDOWN,
        0,
    ))?;
    let outcome = (|| -> Result<()> {
        let path = CONFIG_PATH
            .get()
            .ok_or_else(|| anyhow!("no configuration path"))?;
        let config = Config::load(path)?;
        tokio::runtime::Runtime::new()?.block_on(crate::run(config, async move {
            let _ = stopped.wait_for(|stop| *stop).await;
        }))
    })();
    if let Err(error) = &outcome {
        tracing::error!("connector stopped: {error:#}");
    }
    handle.set_service_status(status(
        ServiceState::Stopped,
        ServiceControlAccept::empty(),
        u32::from(outcome.is_err()),
    ))?;
    outcome
}

pub fn install(executable: &Path, config: &Path) -> Result<()> {
    let manager = ServiceManager::local_computer(
        None::<&str>,
        ServiceManagerAccess::CONNECT | ServiceManagerAccess::CREATE_SERVICE,
    )
    .with_context(|| format!("cannot open the Windows service manager; {ADMIN}"))?;
    let info = ServiceInfo {
        name: OsString::from(NAME),
        display_name: OsString::from("Aphel connector"),
        service_type: ServiceType::OWN_PROCESS,
        start_type: ServiceStartType::AutoStart,
        error_control: ServiceErrorControl::Normal,
        executable_path: executable.to_path_buf(),
        launch_arguments: vec![
            OsString::from("--config"),
            std::path::absolute(config)?.into_os_string(),
            OsString::from("service"),
        ],
        dependencies: Vec::new(),
        account_name: None,
        account_password: None,
    };
    let access = ServiceAccess::QUERY_STATUS
        | ServiceAccess::START
        | ServiceAccess::STOP
        | ServiceAccess::CHANGE_CONFIG;
    let service = match manager.open_service(NAME, access) {
        Ok(service) => {
            service.change_config(&info)?;
            service
        }
        Err(_) => manager
            .create_service(&info, access)
            .with_context(|| format!("cannot create the service; {ADMIN}"))?,
    };
    service.set_description(
        "Sends the files of the watched folders to Aphel and answers its queries to local systems",
    )?;
    service.update_failure_actions(ServiceFailureActions {
        reset_period: ServiceFailureResetPeriod::After(Duration::from_secs(86_400)),
        reboot_msg: None,
        command: None,
        actions: Some(
            (0..3)
                .map(|_| ServiceAction {
                    action_type: ServiceActionType::Restart,
                    delay: Duration::from_secs(60),
                })
                .collect(),
        ),
    })?;
    service.set_failure_actions_on_non_crash_failures(true)?;
    if service.query_status()?.current_state == ServiceState::Running {
        service.stop()?;
        wait_for(&service, ServiceState::Stopped)?;
    }
    service.start(&[] as &[&OsStr])?;
    println!(
        "Installed and started the Windows service \"Aphel connector\" ({NAME}). It starts with the computer and restarts after a failure."
    );
    Ok(())
}

fn wait_for(service: &windows_service::service::Service, state: ServiceState) -> Result<()> {
    for _ in 0..60 {
        if service.query_status()?.current_state == state {
            return Ok(());
        }
        std::thread::sleep(Duration::from_millis(500));
    }
    Err(anyhow!(
        "the service did not reach the state {state:?} in 30 seconds"
    ))
}

pub fn uninstall() -> Result<()> {
    let manager = ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT)
        .with_context(|| format!("cannot open the Windows service manager; {ADMIN}"))?;
    let service = manager
        .open_service(
            NAME,
            ServiceAccess::QUERY_STATUS | ServiceAccess::STOP | ServiceAccess::DELETE,
        )
        .with_context(|| format!("the service is not installed, or {ADMIN}"))?;
    if service.query_status()?.current_state != ServiceState::Stopped {
        service.stop()?;
        wait_for(&service, ServiceState::Stopped)?;
    }
    service.delete()?;
    println!("Removed the Windows service {NAME}.");
    Ok(())
}

fn open(access: ServiceAccess) -> Result<windows_service::service::Service> {
    ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT)
        .with_context(|| format!("cannot open the Windows service manager; {ADMIN}"))?
        .open_service(NAME, access)
        .with_context(|| format!("the service is not installed, or {ADMIN}"))
}

pub fn elevated() -> bool {
    ServiceManager::local_computer(
        None::<&str>,
        ServiceManagerAccess::CONNECT | ServiceManagerAccess::CREATE_SERVICE,
    )
    .is_ok()
}

pub fn state() -> Option<&'static str> {
    let service = ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT)
        .ok()?
        .open_service(NAME, ServiceAccess::QUERY_STATUS)
        .ok()?;
    Some(match service.query_status().ok()?.current_state {
        ServiceState::Running => "running",
        ServiceState::Stopped => "stopped",
        ServiceState::StartPending | ServiceState::ContinuePending => "starting",
        ServiceState::StopPending | ServiceState::PausePending => "stopping",
        ServiceState::Paused => "paused",
    })
}

pub fn stop() -> Result<()> {
    let service = open(ServiceAccess::QUERY_STATUS | ServiceAccess::STOP)?;
    if service.query_status()?.current_state != ServiceState::Stopped {
        service.stop()?;
        wait_for(&service, ServiceState::Stopped)?;
    }
    println!("The Aphel connector service is stopped.");
    Ok(())
}

pub fn start() -> Result<()> {
    let service = open(ServiceAccess::QUERY_STATUS | ServiceAccess::START)?;
    if service.query_status()?.current_state != ServiceState::Running {
        service.start(&[] as &[&OsStr])?;
        wait_for(&service, ServiceState::Running)?;
    }
    println!("The Aphel connector service is running.");
    Ok(())
}

pub fn restart() -> Result<()> {
    if state().is_some_and(|state| state != "stopped") {
        stop()?;
    }
    start()
}

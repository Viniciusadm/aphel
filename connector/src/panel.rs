use std::os::windows::process::CommandExt;
use std::path::Path;

use anyhow::{Context, Result};

const SCRIPT: &str = include_str!("panel.ps1");
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

pub fn open(config: &Path) -> Result<()> {
    let script = std::env::temp_dir().join("aphel-connector-panel.ps1");
    let mut content = String::from("\u{feff}");
    content.push_str(SCRIPT);
    std::fs::write(&script, content)
        .with_context(|| format!("cannot write {}", script.display()))?;
    std::process::Command::new("powershell.exe")
        .args(["-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File"])
        .arg(&script)
        .env("APHEL_CONNECTOR_EXE", std::env::current_exe()?)
        .env("APHEL_CONNECTOR_CONFIG", std::path::absolute(config)?)
        .creation_flags(CREATE_NO_WINDOW)
        .spawn()
        .context("cannot open the connector window (powershell.exe)")?;
    println!("Opened the connector window.");
    Ok(())
}

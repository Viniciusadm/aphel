use std::collections::VecDeque;
use std::path::{Path, PathBuf};
use std::sync::Mutex;

use anyhow::{Context, Result};
use serde::{Deserialize, Serialize};

const KEEP: usize = 500;
const FILE: &str = "history.json";

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Event {
    pub at: String,
    pub path: String,
    pub status: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
}

pub struct History {
    path: PathBuf,
    events: Mutex<VecDeque<Event>>,
}

impl History {
    pub fn open(state_dir: &Path) -> Self {
        let path = state_dir.join(FILE);
        let events = read_file(&path).unwrap_or_default().into_iter().collect();
        Self {
            path,
            events: Mutex::new(events),
        }
    }

    pub fn record(&self, path: &Path, status: &str, detail: Option<&str>) {
        let Ok(mut events) = self.events.lock() else {
            return;
        };
        events.push_front(Event {
            at: chrono::Utc::now().to_rfc3339_opts(chrono::SecondsFormat::Secs, true),
            path: path.display().to_string(),
            status: status.to_owned(),
            detail: detail
                .map(str::trim)
                .filter(|detail| !detail.is_empty())
                .map(|detail| detail.chars().take(500).collect()),
        });
        events.truncate(KEEP);
        let snapshot: Vec<&Event> = events.iter().collect();
        if let Err(error) = write_file(&self.path, &snapshot) {
            tracing::warn!("could not save the upload history: {error:#}");
        }
    }
}

fn read_file(path: &Path) -> Result<Vec<Event>> {
    let text =
        std::fs::read_to_string(path).with_context(|| format!("cannot read {}", path.display()))?;
    serde_json::from_str(&text).with_context(|| format!("invalid history in {}", path.display()))
}

fn write_file(path: &Path, events: &[&Event]) -> Result<()> {
    let temporary = path.with_extension("json.tmp");
    std::fs::write(&temporary, serde_json::to_vec(events)?)?;
    std::fs::rename(&temporary, path)?;
    Ok(())
}

pub fn recent(state_dir: &Path, limit: usize) -> Result<Vec<Event>> {
    let path = state_dir.join(FILE);
    if !path.exists() {
        return Ok(Vec::new());
    }
    let mut events = read_file(&path)?;
    events.truncate(limit);
    Ok(events)
}

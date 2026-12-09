use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::Result;
use sha2::{Digest, Sha256};
use tokio::sync::{mpsc, watch};
use walkdir::WalkDir;

use crate::api::{Api, Folder, Received, UploadError};
use crate::config::UploadConfig;
use crate::filing::{self, Failure};
use crate::history::History;
use crate::index::{Entry, Index};

const LOCAL_MAX_BYTES: u64 = 2 * 1024 * 1024 * 1024;
const SKIPPED_DIRS: [&str; 3] = [
    "$recycle.bin",
    "system volume information",
    ".tmp.driveupload",
];
const SKIPPED_FILES: [&str; 2] = ["thumbs.db", "desktop.ini"];

pub struct Candidate {
    pub path: PathBuf,
    pub relative_path: String,
    pub size: u64,
    pub modified: i64,
}

#[derive(Debug, Default, Clone, Copy)]
pub struct ScanReport {
    pub sent: u64,
    pub unchanged: u64,
    pub too_large: u64,
    pub failed: bool,
    pub unknown_folder: bool,
}

pub fn modified_seconds(metadata: &std::fs::Metadata) -> i64 {
    metadata
        .modified()
        .ok()
        .and_then(|time| time.duration_since(UNIX_EPOCH).ok())
        .map(|elapsed| elapsed.as_secs() as i64)
        .unwrap_or(0)
}

fn now_seconds() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|elapsed| elapsed.as_secs() as i64)
        .unwrap_or(0)
}

pub fn relative_path(root: &Path, path: &Path) -> Option<String> {
    let relative = path.strip_prefix(root).ok()?;
    let parts: Vec<String> = relative
        .components()
        .map(|part| part.as_os_str().to_string_lossy().into_owned())
        .collect();
    (!parts.is_empty()).then(|| parts.join("/"))
}

pub fn wanted(name: &str, extensions: &[String]) -> bool {
    let lower = name.to_lowercase();
    if lower.starts_with("~$")
        || lower.starts_with('.')
        || lower.ends_with(".tmp")
        || SKIPPED_FILES.contains(&lower.as_str())
    {
        return false;
    }
    if extensions.is_empty() {
        return true;
    }
    match lower.rsplit_once('.') {
        Some((_, extension)) => extensions
            .iter()
            .any(|wanted| wanted.eq_ignore_ascii_case(extension)),
        None => false,
    }
}

fn skipped_dir(name: &str) -> bool {
    let lower = name.to_lowercase();
    SKIPPED_DIRS.contains(&lower.as_str())
}

pub fn walk(
    folder: &Folder,
    index: &Index,
    settle_seconds: u32,
    mut emit: impl FnMut(Candidate) -> bool,
) -> Result<u64> {
    let root = PathBuf::from(&folder.path);
    let mut walker = WalkDir::new(&root).follow_links(false);
    if !folder.include_subfolders {
        walker = walker.max_depth(1);
    }
    let settled_before = now_seconds() - i64::from(settle_seconds);
    let mut unchanged = 0;
    let entries = walker.into_iter().filter_entry(|entry| {
        entry.depth() == 0
            || !entry.file_type().is_dir()
            || !skipped_dir(&entry.file_name().to_string_lossy())
    });
    for entry in entries {
        let Ok(entry) = entry else { continue };
        if !entry.file_type().is_file()
            || !wanted(&entry.file_name().to_string_lossy(), &folder.extensions)
        {
            continue;
        }
        let Ok(metadata) = entry.metadata() else {
            continue;
        };
        let modified = modified_seconds(&metadata);
        if modified > settled_before {
            continue;
        }
        let Some(relative_path) = relative_path(&root, entry.path()) else {
            continue;
        };
        if let Some(known) = index.get(&folder.id, &relative_path)?
            && known.size == metadata.len()
            && known.modified == modified
        {
            unchanged += 1;
            continue;
        }
        let candidate = Candidate {
            path: entry.path().to_path_buf(),
            relative_path,
            size: metadata.len(),
            modified,
        };
        if !emit(candidate) {
            break;
        }
    }
    Ok(unchanged)
}

fn checksum(bytes: &[u8]) -> String {
    Sha256::digest(bytes)
        .iter()
        .map(|byte| format!("{byte:02x}"))
        .collect()
}

pub async fn scan_folder(
    api: &Api,
    index: Arc<Index>,
    history: &History,
    folder: &Folder,
    upload: &UploadConfig,
    mut shutdown: watch::Receiver<bool>,
) -> ScanReport {
    let mut report = ScanReport::default();
    if !Path::new(&folder.path).is_dir() {
        tracing::warn!(folder = %folder.path, "watched folder does not exist or is not reachable");
        report.failed = true;
        return report;
    }
    let (sender, mut receiver) = mpsc::channel::<Candidate>(64);
    let walker = {
        let folder = folder.clone();
        let index = Arc::clone(&index);
        let settle = upload.settle_seconds;
        tokio::task::spawn_blocking(move || {
            walk(&folder, &index, settle, |candidate| {
                sender.blocking_send(candidate).is_ok()
            })
        })
    };
    let pause = Duration::from_millis(60_000 / u64::from(upload.files_per_minute));
    while let Some(candidate) = receiver.recv().await {
        if *shutdown.borrow() {
            break;
        }
        match send_one(api, &index, history, folder, &candidate).await {
            Ok(Outcome::Sent) => report.sent += 1,
            Ok(Outcome::Same) => report.unchanged += 1,
            Ok(Outcome::TooLarge) => report.too_large += 1,
            Err(UploadError::UnknownFolder) => {
                report.unknown_folder = true;
                break;
            }
            Err(UploadError::TooLarge) => report.too_large += 1,
            Err(UploadError::Other(error)) => {
                tracing::warn!(file = %candidate.relative_path, "could not send the file, will retry on the next scan: {error:#}");
                report.failed = true;
                break;
            }
        }
        tokio::select! {
            _ = tokio::time::sleep(pause) => {}
            _ = shutdown.changed() => break,
        }
    }
    drop(receiver);
    match walker.await {
        Ok(Ok(unchanged)) => report.unchanged += unchanged,
        Ok(Err(error)) => {
            tracing::warn!(folder = %folder.path, "could not read the local index: {error:#}");
            report.failed = true;
        }
        Err(error) => tracing::warn!(folder = %folder.path, "folder scan stopped: {error}"),
    }
    report
}

enum Outcome {
    Sent,
    Same,
    TooLarge,
}

async fn send_one(
    api: &Api,
    index: &Index,
    history: &History,
    folder: &Folder,
    candidate: &Candidate,
) -> Result<Outcome, UploadError> {
    let record = |checksum: String, status: &str| {
        index
            .put(
                &folder.id,
                &candidate.relative_path,
                &Entry {
                    size: candidate.size,
                    modified: candidate.modified,
                    checksum,
                    status: status.to_owned(),
                },
            )
            .map_err(UploadError::Other)
    };
    if candidate.size > LOCAL_MAX_BYTES {
        record(String::new(), "too_large")?;
        history.record(
            &candidate.path,
            "too_large",
            Some("larger than the connector sends"),
        );
        return Ok(Outcome::TooLarge);
    }
    let bytes = tokio::fs::read(&candidate.path).await.map_err(|error| {
        UploadError::Other(anyhow::anyhow!(
            "cannot read {}: {error}",
            candidate.path.display()
        ))
    })?;
    let bytes = Arc::new(bytes);
    let digest = {
        let bytes = Arc::clone(&bytes);
        tokio::task::spawn_blocking(move || checksum(&bytes))
            .await
            .map_err(|error| UploadError::Other(error.into()))?
    };
    let previous = index
        .get(&folder.id, &candidate.relative_path)
        .map_err(UploadError::Other)?;
    if let Some(previous) = previous
        && previous.checksum == digest
    {
        record(digest, &previous.status)?;
        return Ok(Outcome::Same);
    }
    let name = candidate
        .path
        .file_name()
        .map(|name| name.to_string_lossy().into_owned())
        .unwrap_or_else(|| "file".to_owned());
    let bytes = Arc::try_unwrap(bytes).unwrap_or_else(|shared| (*shared).clone());
    match api
        .upload(&folder.id, &candidate.relative_path, &name, bytes)
        .await
    {
        Ok(received) => {
            tracing::info!(
                file = %candidate.relative_path,
                status = %received.status,
                message = received.message.as_deref().unwrap_or(""),
                "file sent"
            );
            history.record(
                &candidate.path,
                &received.status,
                received.message.as_deref(),
            );
            if !file_away(api, history, folder, candidate, &received).await {
                return Ok(Outcome::Sent);
            }
            record(digest, &received.status)?;
            Ok(Outcome::Sent)
        }
        Err(UploadError::TooLarge) => {
            tracing::warn!(file = %candidate.relative_path, "file is larger than Aphel accepts; skipped");
            record(digest, "too_large")?;
            history.record(
                &candidate.path,
                "too_large",
                Some("larger than Aphel accepts"),
            );
            Ok(Outcome::TooLarge)
        }
        Err(error) => {
            if let UploadError::Other(cause) = &error {
                history.record(&candidate.path, "failed", Some(&format!("{cause:#}")));
            }
            Err(error)
        }
    }
}

async fn file_away(
    api: &Api,
    history: &History,
    folder: &Folder,
    candidate: &Candidate,
    received: &Received,
) -> bool {
    let (Some(id), Some(instruction)) = (&received.id, &received.move_to) else {
        return true;
    };
    let moved = {
        let (source, folder, instruction) =
            (candidate.path.clone(), folder.clone(), instruction.clone());
        tokio::task::spawn_blocking(move || filing::move_file(&source, &folder, &instruction))
            .await
            .unwrap_or_else(|error| Err(Failure::Transient(error.into())))
    };
    let (report, keep) = match moved {
        Ok(target) => {
            let target = target.display().to_string();
            tracing::info!(file = %candidate.relative_path, to = %target, "file moved");
            history.record(&candidate.path, "moved", Some(&target));
            (Ok(target), true)
        }
        Err(Failure::Setup(error)) => {
            let error = format!("{error:#}");
            tracing::warn!(file = %candidate.relative_path, "could not move the file: {error}");
            history.record(&candidate.path, "move_failed", Some(&error));
            (Err(error), true)
        }
        Err(Failure::Transient(error)) => {
            let error = format!("{error:#}");
            tracing::warn!(file = %candidate.relative_path, "could not move the file, will retry on the next scan: {error}");
            history.record(&candidate.path, "move_failed", Some(&error));
            (Err(error), false)
        }
    };
    let sent = match &report {
        Ok(path) => api.report_filing(id, Ok(path)).await,
        Err(error) => api.report_filing(id, Err(error)).await,
    };
    if let Err(error) = sent {
        tracing::warn!(file = %candidate.relative_path, "could not report the move to Aphel: {error:#}");
    }
    keep
}

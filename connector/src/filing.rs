use std::fs::{File, OpenOptions};
use std::io::ErrorKind;
use std::path::{Component, Path, PathBuf};

use anyhow::{Result, anyhow, bail};

use crate::api::{Folder, MoveTo};

const MAX_ATTEMPTS: u32 = 1_000;

pub enum Failure {
    Setup(anyhow::Error),
    Transient(anyhow::Error),
}

fn plain(path: &Path) -> bool {
    path.components()
        .all(|part| !matches!(part, Component::ParentDir | Component::CurDir))
}

fn text(path: &Path) -> String {
    path.to_string_lossy()
        .replace('\\', "/")
        .trim_end_matches('/')
        .to_lowercase()
}

fn same(left: &Path, right: &Path) -> bool {
    text(left) == text(right)
}

fn under(path: &Path, root: &Path) -> bool {
    text(path).starts_with(&format!("{}/", text(root)))
}

fn checked(folder: &Folder, instruction: &MoveTo) -> Result<(PathBuf, PathBuf)> {
    let root = PathBuf::from(instruction.root.trim());
    let destination = PathBuf::from(instruction.path.trim());
    if !root.is_absolute() || !plain(&root) || !plain(&destination) {
        bail!(
            "the destination {} is not a plain absolute path",
            destination.display()
        );
    }
    if !under(&destination, &root) {
        bail!(
            "the destination {} is outside {}",
            destination.display(),
            root.display()
        );
    }
    let watched = Path::new(&folder.path);
    let parent = destination.parent().unwrap_or(&root);
    if same(parent, watched) || (folder.include_subfolders && under(&destination, watched)) {
        bail!(
            "the destination {} is inside the watched folder; the file would be read again",
            destination.display()
        );
    }
    Ok((root, destination))
}

fn candidate(destination: &Path, attempt: u32) -> PathBuf {
    if attempt == 0 {
        return destination.to_path_buf();
    }
    let stem = destination
        .file_stem()
        .map(|stem| stem.to_string_lossy().into_owned())
        .unwrap_or_default();
    let name = match destination.extension() {
        Some(extension) => format!("{stem} ({}).{}", attempt + 1, extension.to_string_lossy()),
        None => format!("{stem} ({})", attempt + 1),
    };
    destination.with_file_name(name)
}

fn copy_new(source: &Path, target: &Path) -> std::io::Result<()> {
    let mut output = OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(target)?;
    let mut input = File::open(source)?;
    let copied = std::io::copy(&mut input, &mut output).and_then(|_| output.sync_all());
    if let Err(error) = copied {
        drop(output);
        let _ = std::fs::remove_file(target);
        return Err(error);
    }
    Ok(())
}

fn place(source: &Path, target: &Path) -> std::io::Result<()> {
    match std::fs::hard_link(source, target) {
        Ok(()) => Ok(()),
        Err(error) if error.kind() == ErrorKind::AlreadyExists => Err(error),
        Err(_) => copy_new(source, target),
    }
}

pub fn move_file(source: &Path, folder: &Folder, instruction: &MoveTo) -> Result<PathBuf, Failure> {
    let (root, destination) = checked(folder, instruction).map_err(Failure::Setup)?;
    if !root.is_dir() {
        return Err(Failure::Setup(anyhow!(
            "the destination folder {} does not exist or is not reachable",
            root.display()
        )));
    }
    if let Some(parent) = destination.parent() {
        std::fs::create_dir_all(parent).map_err(|error| {
            Failure::Transient(anyhow!("cannot create {}: {error}", parent.display()))
        })?;
    }
    for attempt in 0..MAX_ATTEMPTS {
        let target = candidate(&destination, attempt);
        if target.exists() {
            continue;
        }
        match place(source, &target) {
            Ok(()) => {}
            Err(error) if error.kind() == ErrorKind::AlreadyExists => continue,
            Err(error) => {
                return Err(Failure::Transient(anyhow!(
                    "cannot write {}: {error}",
                    target.display()
                )));
            }
        }
        if let Err(error) = std::fs::remove_file(source) {
            let _ = std::fs::remove_file(&target);
            return Err(Failure::Transient(anyhow!(
                "cannot remove {} from the watched folder: {error}",
                source.display()
            )));
        }
        return Ok(target);
    }
    Err(Failure::Setup(anyhow!(
        "too many files named like {}",
        destination.display()
    )))
}

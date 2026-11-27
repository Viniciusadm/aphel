use std::collections::BTreeSet;
use std::fs;
use std::path::{Path, PathBuf};

use crate::{Failure, back_dir};

const BUNDLE_DIR: &str = "../plugin-bundle";
const DEFAULT_SOURCE: &str = "../../plugins";
const EXTENSION: &str = ".aphelplugin";

fn runtime_plugins() -> Result<BTreeSet<String>, Failure> {
    let catalog = aphel_blueprint::embedded().map_err(|error| error.to_string())?;
    Ok(catalog
        .resolve_all()
        .map_err(|error| error.to_string())?
        .into_iter()
        .flat_map(|blueprint| blueprint.runtime.into_iter().map(|plugin| plugin.key))
        .collect())
}

fn version_of(name: &str, key: &str) -> Option<Vec<u64>> {
    let version = name
        .strip_prefix(&format!("{key}-"))?
        .strip_suffix(EXTENSION)?;
    version
        .split(['.', '-', '+'])
        .take(3)
        .map(|part| part.parse().ok())
        .collect()
}

fn newest(directory: &Path, key: &str) -> Option<PathBuf> {
    fs::read_dir(directory)
        .ok()?
        .filter_map(Result::ok)
        .filter_map(|entry| {
            let name = entry.file_name().into_string().ok()?;
            Some((version_of(&name, key)?, entry.path()))
        })
        .max_by(|left, right| left.0.cmp(&right.0))
        .map(|(_, path)| path)
}

pub fn run(source: Option<&str>) -> Result<bool, Failure> {
    let back = back_dir();
    let source = source.map_or_else(|| back.join(DEFAULT_SOURCE), PathBuf::from);
    let target = back.join(BUNDLE_DIR);
    fs::create_dir_all(&target)?;
    let mut ok = true;
    for key in runtime_plugins()? {
        let Some(package) = newest(&source.join(&key), &key) else {
            eprintln!(
                "missing: no {key}-<version>{EXTENSION} in {}; build it with `aphel-plugin pack`",
                source.join(&key).display()
            );
            ok = false;
            continue;
        };
        for entry in fs::read_dir(&target)?.filter_map(Result::ok) {
            let name = entry.file_name().to_string_lossy().into_owned();
            if version_of(&name, &key).is_some() {
                fs::remove_file(entry.path())?;
            }
        }
        let name = package.file_name().ok_or("package without a file name")?;
        fs::copy(&package, target.join(name))?;
        println!("bundled {}", name.to_string_lossy());
    }
    Ok(ok)
}

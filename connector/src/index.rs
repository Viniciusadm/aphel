use std::path::Path;

use anyhow::{Context, Result};
use redb::{Database, ReadableDatabase, ReadableTable, TableDefinition};
use serde::{Deserialize, Serialize};

const FILES: TableDefinition<&str, &str> = TableDefinition::new("files");

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct Entry {
    pub size: u64,
    pub modified: i64,
    pub checksum: String,
    pub status: String,
}

pub struct Index {
    db: Database,
}

impl Index {
    pub fn open(state_dir: &Path) -> Result<Self> {
        std::fs::create_dir_all(state_dir)
            .with_context(|| format!("cannot create the state folder {}", state_dir.display()))?;
        let path = state_dir.join("sent-files.redb");
        let db =
            Database::create(&path).with_context(|| format!("cannot open {}", path.display()))?;
        let write = db.begin_write()?;
        write.open_table(FILES)?;
        write.commit()?;
        Ok(Self { db })
    }

    fn key(folder_id: &str, relative_path: &str) -> String {
        format!("{folder_id}\u{0}{relative_path}")
    }

    pub fn get(&self, folder_id: &str, relative_path: &str) -> Result<Option<Entry>> {
        let read = self.db.begin_read()?;
        let table = read.open_table(FILES)?;
        let Some(value) = table.get(Self::key(folder_id, relative_path).as_str())? else {
            return Ok(None);
        };
        Ok(serde_json::from_str(value.value()).ok())
    }

    pub fn put(&self, folder_id: &str, relative_path: &str, entry: &Entry) -> Result<()> {
        let value = serde_json::to_string(entry)?;
        let write = self.db.begin_write()?;
        {
            let mut table = write.open_table(FILES)?;
            table.insert(Self::key(folder_id, relative_path).as_str(), value.as_str())?;
        }
        write.commit()?;
        Ok(())
    }

    pub fn count(&self) -> Result<u64> {
        use redb::ReadableTableMetadata;
        let read = self.db.begin_read()?;
        Ok(read.open_table(FILES)?.len()?)
    }
}

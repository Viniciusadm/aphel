use bytes::Bytes;
use chrono::{DateTime, Utc};
use uuid::Uuid;

use aphel_kernel::application::files::{
    FileRepository, NewFile, StoredFile, sha256_hex, storage_key,
};
use aphel_kernel::application::shared::SharedFileStorage;
use aphel_kernel::database::Db;
use aphel_kernel::database::transaction::Tx;
use aphel_kernel::domain::UserId;
use aphel_kernel::infrastructure::storage::mysql_files::MySqlFileRepository;

use crate::AppError;

fn truncate(text: &str, max: usize) -> String {
    text.chars().take(max).collect()
}

pub async fn put_bytes(
    storage: &SharedFileStorage,
    owner: &UserId,
    name: &str,
    mime_type: &str,
    content: Vec<u8>,
    now: DateTime<Utc>,
) -> Result<NewFile, AppError> {
    let id = Uuid::now_v7();
    let key = storage_key(id, now);
    let checksum = sha256_hex(&content);
    let size = content.len() as u64;
    storage.put(&key, Bytes::from(content)).await?;
    Ok(NewFile {
        id,
        storage_key: key,
        original_name: truncate(name, 255),
        mime_type: truncate(mime_type, 127),
        size,
        checksum,
        uploaded_by: owner.clone(),
        created_at: now,
    })
}

pub async fn register(pool: &Db, tx: &mut Tx, file: &NewFile) -> Result<(), AppError> {
    MySqlFileRepository::new(pool.clone())
        .insert_file(tx, file)
        .await
}

pub async fn discard(storage: &SharedFileStorage, files: &[NewFile]) {
    for file in files {
        if let Err(error) = storage.delete(&file.storage_key).await {
            tracing::warn!(file_id = %file.id, "could not delete a discarded file: {error}");
        }
    }
}

pub async fn find(pool: &Db, file_id: Uuid) -> Result<Option<StoredFile>, AppError> {
    MySqlFileRepository::new(pool.clone())
        .find_file(file_id)
        .await
}

pub async fn public_url(
    ctx: &crate::Ctx<'_>,
    file_id: Uuid,
    ttl: std::time::Duration,
) -> Result<Option<String>, AppError> {
    let Some(file) = find(ctx.pool(), file_id).await? else {
        return Ok(None);
    };
    Ok(Some(
        crate::runtime()
            .unwrap_or_else(|_| ctx.runtime())
            .public_file_url(&file, ttl)
            .await?,
    ))
}

pub async fn read_all(storage: &SharedFileStorage, key: &str) -> Result<Vec<u8>, AppError> {
    use futures::StreamExt;
    let mut stream = storage.get_stream(key).await?;
    let mut content = Vec::new();
    while let Some(chunk) = stream.next().await {
        content.extend_from_slice(&chunk?);
    }
    Ok(content)
}

pub async fn release(tx: &mut Tx, candidates: &[Uuid]) -> Result<Vec<String>, AppError> {
    aphel_kernel::infrastructure::storage::references::delete_unreferenced_files(tx, candidates)
        .await
}

pub async fn delete_objects(storage: &SharedFileStorage, keys: &[String]) {
    for key in keys {
        if let Err(error) = storage.delete(key).await {
            tracing::warn!(key, "could not delete a released file: {error}");
        }
    }
}

use std::time::Duration;

use chrono::{DateTime, Utc};
use uuid::Uuid;

use crate::application::files::StoredFile;
use crate::application::shared::storage::SharedFileStorage;
use crate::errors::AppError;
use crate::infrastructure::secrets::EncryptionKeyring;

pub const PUBLIC_FILE_PATH: &str = "/api/v1/public/files";
const CONTEXT: &[u8] = b"aphel.public_file_link.v1";
pub const MAX_PUBLIC_LINK_TTL: Duration = Duration::from_secs(7 * 24 * 60 * 60);

pub fn seal_file_link(
    keyring: &EncryptionKeyring,
    file_id: Uuid,
    expires_at: DateTime<Utc>,
) -> Result<String, AppError> {
    let mut payload = Vec::with_capacity(24);
    payload.extend_from_slice(file_id.as_bytes());
    payload.extend_from_slice(&expires_at.timestamp().to_be_bytes());
    keyring.seal(&payload, CONTEXT)
}

pub fn open_file_link(
    keyring: &EncryptionKeyring,
    token: &str,
    now: DateTime<Utc>,
) -> Option<Uuid> {
    let payload = keyring.open(token, CONTEXT)?;
    let id = Uuid::from_slice(payload.get(..16)?).ok()?;
    let expires_at = i64::from_be_bytes(payload.get(16..24)?.try_into().ok()?);
    (now.timestamp() <= expires_at).then_some(id)
}

pub async fn public_file_url(
    storage: &SharedFileStorage,
    keyring: &EncryptionKeyring,
    public_base_url: &str,
    file: &StoredFile,
    ttl: Duration,
    now: DateTime<Utc>,
) -> Result<String, AppError> {
    let ttl = ttl.min(MAX_PUBLIC_LINK_TTL);
    if let Some(url) = storage.presigned_get(&file.storage_key, ttl).await? {
        return Ok(url);
    }
    let expires_at = now + chrono::Duration::from_std(ttl).unwrap_or_default();
    Ok(format!(
        "{}{PUBLIC_FILE_PATH}/{}",
        public_base_url.trim_end_matches('/'),
        seal_file_link(keyring, file.id, expires_at)?
    ))
}

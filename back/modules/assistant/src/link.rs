use async_trait::async_trait;
use sha2::{Digest, Sha256};
use uuid::Uuid;

use crate::{HANDLER, store};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{PeerClaim, PeerHandler, PeerRequest};

const CODE_ALPHABET: &[u8] = b"ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
pub(crate) const CODE_LENGTH: usize = 8;
pub(crate) const START_COMMANDS: &[&str] = &["/start", "/vincular", "/link"];

pub(crate) fn new_code() -> String {
    let bytes = Uuid::new_v4();
    bytes
        .as_bytes()
        .iter()
        .take(CODE_LENGTH)
        .map(|byte| CODE_ALPHABET[usize::from(*byte) % CODE_ALPHABET.len()] as char)
        .collect()
}

pub(crate) fn normalize_code(code: &str) -> Option<String> {
    let code: String = code
        .chars()
        .filter(|character| character.is_ascii_alphanumeric())
        .map(|character| character.to_ascii_uppercase())
        .collect();
    (code.len() == CODE_LENGTH && code.bytes().all(|byte| CODE_ALPHABET.contains(&byte)))
        .then_some(code)
}

pub(crate) fn hash_code(code: &str) -> String {
    Sha256::digest(code.as_bytes())
        .iter()
        .map(|byte| format!("{byte:02x}"))
        .collect()
}

pub(crate) fn start_code(body: &str) -> Option<String> {
    let mut words = body.split_whitespace();
    let command = words.next()?.split('@').next()?.to_lowercase();
    if !START_COMMANDS.contains(&command.as_str()) {
        return None;
    }
    normalize_code(words.next()?)
}

pub(crate) struct Claimer;

#[async_trait]
impl PeerHandler for Claimer {
    fn key(&self) -> &'static str {
        HANDLER
    }

    async fn claims(
        &self,
        ctx: &Ctx<'_>,
        request: &PeerRequest<'_>,
    ) -> Result<Option<PeerClaim>, AppError> {
        let pool = ctx.pool();
        if !store::channel_enabled(pool, request.channel_id).await? {
            return Ok(None);
        }
        if let Some(code) = start_code(request.body)
            && let Some(user_id) = store::code_owner(
                pool,
                &hash_code(&code),
                request.channel_id,
                chrono::Utc::now(),
            )
            .await?
        {
            return Ok(Some(PeerClaim { user_id }));
        }
        Ok(store::link_of_peer(pool, request.channel_id, request.peer)
            .await?
            .map(|link| PeerClaim {
                user_id: link.user_id,
            }))
    }
}

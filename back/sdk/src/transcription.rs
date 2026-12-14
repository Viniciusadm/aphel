use uuid::Uuid;

use crate::ai::{AiAudio, AiCallOptions, TRANSCRIBE_TASK};
use crate::{AppError, Ctx};

pub struct StoredAudio {
    pub bytes: Vec<u8>,
    pub mime_type: String,
    pub file_name: String,
    pub language: Option<String>,
}

pub fn language(locale: &str) -> Option<String> {
    let code = locale.split(['-', '_']).next()?.trim().to_ascii_lowercase();
    (code.len() == 2 && code.chars().all(|letter| letter.is_ascii_lowercase())).then_some(code)
}

pub fn options() -> AiCallOptions {
    AiCallOptions::task(TRANSCRIBE_TASK)
}

pub async fn read_file(ctx: &Ctx<'_>, file_id: Uuid) -> Result<StoredAudio, AppError> {
    let file = crate::files::find(ctx.pool(), file_id)
        .await?
        .ok_or_else(|| AppError::Validation("the audio file does not exist".to_owned()))?;
    let bytes = crate::files::read_all(&ctx.storage()?, &file.storage_key).await?;
    Ok(StoredAudio {
        bytes,
        mime_type: file.mime_type,
        file_name: file.original_name,
        language: None,
    })
}

pub async fn transcribe(
    ctx: &Ctx<'_>,
    options: AiCallOptions,
    audio: StoredAudio,
) -> Result<String, AppError> {
    let transcript = crate::ai::gateway(ctx)?
        .transcribe(
            ctx,
            options,
            AiAudio {
                bytes: audio.bytes,
                mime_type: audio.mime_type,
                file_name: audio.file_name,
                language: audio.language,
            },
        )
        .await?;
    Ok(transcript.text.trim().to_owned())
}

pub async fn transcribe_file(
    ctx: &Ctx<'_>,
    options: AiCallOptions,
    file_id: Uuid,
) -> Result<String, AppError> {
    let audio = read_file(ctx, file_id).await?;
    transcribe(ctx, options, audio).await
}

pub fn is_audio(mime_type: &str) -> bool {
    mime_type.trim().to_ascii_lowercase().starts_with("audio/")
}

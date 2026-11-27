use futures::TryStreamExt;
use uuid::Uuid;

use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::ai::{AI_FILE_TYPES, AiContent};
use aphel_sdk::platform::application::shared::RecordRef;

pub(crate) const FILE_NOT_ATTACHED: &str = "ai_fields_file_not_attached";
pub(crate) const FILE_UNSUPPORTED: &str = "ai_fields_file_unsupported";
pub(crate) const MAX_FILES: usize = 5;
const MAX_FILE_BYTES: usize = 10 * 1024 * 1024;

pub(crate) struct Attachment {
    pub(crate) name: String,
    pub(crate) content: AiContent,
}

fn not_attached() -> AppError {
    AppError::not_found_code(FILE_NOT_ATTACHED, "the file is not attached to this record")
}

pub(crate) async fn load(
    ctx: &Ctx<'_>,
    record_type: &str,
    record_id: Uuid,
    file_ids: &[Uuid],
) -> Result<Vec<Attachment>, AppError> {
    if file_ids.len() > MAX_FILES {
        return Err(AppError::validation_code(
            FILE_UNSUPPORTED,
            format!("send at most {MAX_FILES} files"),
        ));
    }
    if file_ids.is_empty() {
        return Ok(Vec::new());
    }
    let record = RecordRef::parse(record_type, &record_id.to_string())?;
    let state = ctx.runtime();
    let files = aphel_sdk::platform::api::routes::v1::files::file_use_cases(&state).await?;
    let mut out = Vec::new();
    for file_id in file_ids {
        let id = file_id.to_string();
        if !files
            .attached_records(ctx.scope, &id)
            .await
            .map_err(|_| not_attached())?
            .contains(&record)
        {
            return Err(not_attached());
        }
        let download = files.download(ctx.scope, &id).await?;
        let mime = download
            .file
            .mime_type
            .split(';')
            .next()
            .unwrap_or_default()
            .trim()
            .to_ascii_lowercase();
        if !AI_FILE_TYPES.contains(&mime.as_str()) {
            return Err(AppError::validation_code(
                FILE_UNSUPPORTED,
                format!(
                    "{} cannot be read by the AI; use PDF, PNG, JPEG, WebP or GIF",
                    download.file.original_name
                ),
            ));
        }
        if download.file.size as usize > MAX_FILE_BYTES {
            return Err(AppError::validation_code(
                FILE_UNSUPPORTED,
                format!("{} is larger than 10 MB", download.file.original_name),
            ));
        }
        let mut bytes = Vec::with_capacity(download.file.size as usize);
        let mut stream = download.content;
        while let Some(chunk) = stream.try_next().await? {
            if bytes.len() + chunk.len() > MAX_FILE_BYTES {
                return Err(AppError::validation_code(
                    FILE_UNSUPPORTED,
                    format!("{} is larger than 10 MB", download.file.original_name),
                ));
            }
            bytes.extend_from_slice(&chunk);
        }
        out.push(Attachment {
            name: download.file.original_name.clone(),
            content: AiContent::file(mime, Some(download.file.original_name), &bytes),
        });
    }
    Ok(out)
}

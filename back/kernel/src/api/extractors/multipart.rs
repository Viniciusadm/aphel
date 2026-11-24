use axum::extract::multipart::{Field, MultipartError};
use bytes::{Bytes, BytesMut};

use crate::application::files::file_too_large;
use crate::errors::AppError;

pub async fn read_multipart_bytes(mut field: Field<'_>, max_bytes: u64) -> Result<Bytes, AppError> {
    let mut buffer = BytesMut::new();
    while let Some(chunk) = field.chunk().await.map_err(invalid_multipart)? {
        if (buffer.len() + chunk.len()) as u64 > max_bytes {
            return Err(file_too_large(max_bytes));
        }
        buffer.extend_from_slice(&chunk);
    }
    Ok(buffer.freeze())
}

pub async fn read_multipart_text(field: Field<'_>, max_bytes: u64) -> Result<String, AppError> {
    let bytes = read_multipart_bytes(field, max_bytes)
        .await
        .map_err(|_| AppError::Validation("form field is too long".to_owned()))?;
    String::from_utf8(bytes.to_vec())
        .map(|value| value.trim().to_owned())
        .map_err(|_| AppError::Validation("form fields must be UTF-8 text".to_owned()))
}

pub fn invalid_multipart(error: MultipartError) -> AppError {
    AppError::Validation(format!("invalid multipart form: {}", error.body_text()))
}

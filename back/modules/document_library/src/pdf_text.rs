const MAX_PDF_BYTES: usize = 40 * 1024 * 1024;
const MAX_TEXT_CHARS: usize = 200_000;

pub(crate) fn is_pdf(name: &str, content: &[u8]) -> bool {
    content.starts_with(b"%PDF") || name.to_lowercase().ends_with(".pdf")
}

pub(crate) async fn extract(name: &str, content: Vec<u8>) -> Option<String> {
    if !is_pdf(name, &content) || content.len() > MAX_PDF_BYTES {
        return None;
    }
    tokio::task::spawn_blocking(move || {
        std::panic::catch_unwind(|| pdf_extract::extract_text_from_mem(&content).ok())
            .ok()
            .flatten()
            .map(|text| text.chars().take(MAX_TEXT_CHARS).collect::<String>())
    })
    .await
    .ok()
    .flatten()
}

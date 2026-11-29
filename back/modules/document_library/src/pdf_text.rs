use pdf_extract::content::{Content, Operation};
use pdf_extract::{Document, Object, PlainTextOutput};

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
        std::panic::catch_unwind(|| read(&content))
            .ok()
            .flatten()
            .map(|text| text.chars().take(MAX_TEXT_CHARS).collect::<String>())
    })
    .await
    .ok()
    .flatten()
}

fn read(content: &[u8]) -> Option<String> {
    let mut document = Document::load_mem(content).ok()?;
    if document.is_encrypted() {
        document.decrypt("").ok()?;
    }
    expand_line_operators(&mut document);
    let mut text = String::new();
    {
        let mut output = PlainTextOutput::new(&mut text);
        pdf_extract::output_doc(&document, &mut output).ok()?;
    }
    Some(text)
}

fn expanded(content: &[u8]) -> Option<Vec<u8>> {
    let decoded = Content::decode(content).ok()?;
    if !decoded
        .operations
        .iter()
        .any(|operation| matches!(operation.operator.as_str(), "'" | "\""))
    {
        return None;
    }
    let mut operations = Vec::with_capacity(decoded.operations.len());
    for operation in decoded.operations {
        let Operation { operator, operands } = operation;
        match operator.as_str() {
            "'" => {
                operations.push(Operation::new("T*", Vec::new()));
                operations.push(Operation::new("Tj", operands));
            }
            "\"" => {
                let [word, character, text] = <[Object; 3]>::try_from(operands).ok()?;
                operations.push(Operation::new("Tw", vec![word]));
                operations.push(Operation::new("Tc", vec![character]));
                operations.push(Operation::new("T*", Vec::new()));
                operations.push(Operation::new("Tj", vec![text]));
            }
            _ => operations.push(Operation { operator, operands }),
        }
    }
    Content { operations }.encode().ok()
}

fn expand_line_operators(document: &mut Document) {
    let pages: Vec<_> = document.get_pages().into_values().collect();
    for page in pages {
        let changed = document
            .get_page_content(page)
            .ok()
            .and_then(|content| expanded(&content));
        if let Some(content) = changed {
            let _ = document.change_page_content(page, content);
        }
    }
    for object in document.objects.values_mut() {
        let Object::Stream(stream) = object else {
            continue;
        };
        let form = stream
            .dict
            .get(b"Subtype")
            .and_then(Object::as_name)
            .is_ok_and(|subtype| subtype == b"Form");
        if !form {
            continue;
        }
        let plain = if stream.dict.has(b"Filter") {
            stream.decompressed_content().ok()
        } else {
            Some(stream.content.clone())
        };
        if let Some(content) = plain.and_then(|content| expanded(&content)) {
            stream.set_plain_content(content);
        }
    }
}

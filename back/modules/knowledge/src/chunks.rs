const TARGET_CHARS: usize = 1_200;

fn split_long(paragraph: &str, out: &mut Vec<String>) {
    let mut current = String::new();
    for word in paragraph.split_whitespace() {
        if !current.is_empty() && current.chars().count() + word.chars().count() + 1 > TARGET_CHARS
        {
            out.push(std::mem::take(&mut current));
        }
        if !current.is_empty() {
            current.push(' ');
        }
        current.push_str(word);
    }
    if !current.is_empty() {
        out.push(current);
    }
}

pub(crate) fn chunks(title: &str, summary: &str, body: &str) -> Vec<String> {
    let mut pieces = Vec::new();
    for paragraph in body
        .split("\n\n")
        .map(str::trim)
        .filter(|text| !text.is_empty())
    {
        if paragraph.chars().count() > TARGET_CHARS {
            split_long(paragraph, &mut pieces);
        } else {
            pieces.push(paragraph.to_owned());
        }
    }
    let mut groups: Vec<String> = Vec::new();
    let mut current = String::new();
    for piece in pieces {
        if !current.is_empty() && current.chars().count() + piece.chars().count() + 2 > TARGET_CHARS
        {
            groups.push(std::mem::take(&mut current));
        }
        if !current.is_empty() {
            current.push_str("\n\n");
        }
        current.push_str(&piece);
    }
    if !current.is_empty() {
        groups.push(current);
    }
    let title = title.trim();
    let summary = summary.trim();
    if groups.is_empty() && !summary.is_empty() {
        groups.push(String::new());
    }
    groups
        .into_iter()
        .enumerate()
        .map(|(index, text)| {
            let mut chunk = title.to_owned();
            if index == 0 && !summary.is_empty() {
                chunk.push_str("\n\n");
                chunk.push_str(summary);
            }
            if !text.is_empty() {
                chunk.push_str("\n\n");
                chunk.push_str(&text);
            }
            chunk
        })
        .collect()
}

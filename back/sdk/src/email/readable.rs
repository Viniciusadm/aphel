use std::sync::LazyLock;

use regex::{Captures, Regex};

use super::html::{decode_entities, html_to_text};
use crate::messaging::text::quote_line;

const FORWARD_MARKS: [&str; 3] = [
    "forwarded message",
    "mensagem encaminhada",
    "mensaje reenviado",
];
const LONG_URL_CHARS: usize = 100;
const MIN_HTML_TEXT_CHARS: usize = 20;

static IMAGE_MARKS: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r"(?i)\[(?:image|imagem|cid)\s*:[^\]\n]*\]|\[[^\]\n]*Description automatically generated[^\]\n]*\]")
        .expect("valid regex")
});
static MAILTO_MARKS: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"(?i)\s?<mailto:[^>\s]*>").expect("valid regex"));
static WRAPPED_URLS: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r"(?i)(\S*)([ \t\n]?)[<\[(][ \t]*(https?://[^\s>\])]+)[ \t]*[>\])]")
        .expect("valid regex")
});

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ReadableEmail {
    pub text: String,
    pub designed: bool,
}

fn looks_like_html(body: &str) -> bool {
    let lower = body.to_lowercase();
    ["</p>", "<br", "</div>", "</span>", "<html", "</td>", "</a>"]
        .iter()
        .filter(|tag| lower.contains(*tag))
        .count()
        >= 2
}

fn part_of_a_talk(text: &str) -> bool {
    let lower = text.to_lowercase();
    quote_line(text).is_some() || FORWARD_MARKS.iter().any(|mark| lower.contains(mark))
}

fn is_designed(html: &str, text: &str, bulk: bool) -> bool {
    let lower = html.to_lowercase();
    let tables = lower.matches("<table").count();
    if tables == 0 || part_of_a_talk(text) {
        return false;
    }
    bulk || (!lower.contains("msonormal") && (tables >= 2 || lower.contains("<style")))
}

fn invisible(character: char) -> bool {
    matches!(
        character,
        '\u{ad}'
            | '\u{34f}'
            | '\u{61c}'
            | '\u{180e}'
            | '\u{200b}'
            | '\u{200c}'
            | '\u{200e}'
            | '\u{200f}'
            | '\u{2060}'
            | '\u{feff}'
    )
}

fn plain_characters(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for character in text.chars() {
        match character {
            '\u{200d}' => {
                if out.chars().last().is_some_and(|last| last >= '\u{2190}') {
                    out.push(character);
                }
            }
            '\u{2028}' | '\u{2029}' => out.push('\n'),
            character if invisible(character) => {}
            character if character != '\n' && character.is_whitespace() => out.push(' '),
            character => out.push(character),
        }
    }
    out
}

fn same_address(label: &str, url: &str) -> bool {
    let bare = |value: &str| {
        value
            .to_lowercase()
            .trim_start_matches("https://")
            .trim_start_matches("http://")
            .trim_start_matches("www.")
            .trim_matches(|character: char| !character.is_alphanumeric())
            .to_owned()
    };
    let label = bare(label);
    label.contains('.') && label == bare(url)
}

fn without_link_marks(text: &str, designed: bool) -> String {
    WRAPPED_URLS
        .replace_all(text, |captures: &Captures| {
            let (label, url) = (&captures[1], &captures[3]);
            if same_address(label, url) || (designed && url.chars().count() >= LONG_URL_CHARS) {
                label.to_owned()
            } else {
                captures[0].to_owned()
            }
        })
        .into_owned()
}

fn squeezed(text: &str) -> String {
    let mut lines: Vec<String> = Vec::new();
    for line in text.lines() {
        let indent = line.len() - line.trim_start().len();
        let words = line.split_whitespace().collect::<Vec<_>>().join(" ");
        if words.is_empty() && lines.last().is_none_or(String::is_empty) {
            continue;
        }
        if words.is_empty() {
            lines.push(words);
        } else {
            lines.push(format!("{}{words}", " ".repeat(indent.min(6))));
        }
    }
    while lines.last().is_some_and(String::is_empty) {
        lines.pop();
    }
    lines.join("\n")
}

fn tidy(text: &str, designed: bool) -> String {
    let text = plain_characters(&decode_entities(text));
    let text = IMAGE_MARKS.replace_all(&text, "");
    let text = MAILTO_MARKS.replace_all(&text, "");
    squeezed(&without_link_marks(&text, designed))
}

pub fn readable_email(text: Option<&str>, html: Option<&str>, bulk: bool) -> ReadableEmail {
    let html = html.filter(|html| !html.trim().is_empty());
    let from_html = html.map(html_to_text).unwrap_or_default();
    let plain = match text.filter(|body| !body.trim().is_empty()) {
        Some(body) if !looks_like_html(body) => body.to_owned(),
        Some(body) if html.is_none() => html_to_text(body),
        _ => from_html.clone(),
    };
    let designed = html.is_some_and(|html| is_designed(html, &plain, bulk));
    let chosen = if designed && from_html.trim().chars().count() >= MIN_HTML_TEXT_CHARS {
        &from_html
    } else {
        &plain
    };
    ReadableEmail {
        text: tidy(chosen, designed),
        designed,
    }
}

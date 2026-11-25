use chrono::{Datelike, Duration, NaiveDate};
use regex::Regex;
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

use crate::model::{DocumentType, Rule, RuleScope, VALIDITY_DOCUMENT, VALIDITY_FIXED};

const HEADER_LINES: usize = 6;
const MIN_TEXT_CHARS: usize = 30;

const DEFAULT_ISSUED: [&str; 7] = [
    r"emitid[ao]\s+(?:gratuitamente\s+)?(?:pela\s+internet\s+)?(?:via\s+internet\s+)?em:?\s*(\d{2}/\d{2}/\d{4})",
    r"certid[aã]o\s+emitida\s+em\s+(\d{2}/\d{2}/\d{4})",
    r"expedi[cç][aã]o\s*:\s*(\d{2}/\d{2}/\d{4})",
    r"obtida\s+em\s+(\d{2}/\d{2}/\d{4})",
    r"nesta\s+data\s*\(?(\d{2}/\d{2}/\d{4})",
    r"gerado\s+em:?\s*(\d{2}/\d{2}/\d{4})",
    r"emitid[ao]\s+[aà]s\s+\d{1,2}:\d{2}(?::\d{2})?\s+do\s+dia\s+(\d{2}/\d{2}/\d{4})",
];
const ANY_DATE: &str = r"\b(\d{2}/\d{2}/\d{4})\b";

const MONTHS: [(&str, u32); 12] = [
    ("janeiro", 1),
    ("fevereiro", 2),
    ("marco", 3),
    ("abril", 4),
    ("maio", 5),
    ("junho", 6),
    ("julho", 7),
    ("agosto", 8),
    ("setembro", 9),
    ("outubro", 10),
    ("novembro", 11),
    ("dezembro", 12),
];

pub(crate) struct Text {
    raw: String,
    normalized: String,
    lines: Vec<String>,
    header: String,
}

impl Text {
    pub(crate) fn new(raw: &str) -> Option<Self> {
        if raw.trim().chars().count() < MIN_TEXT_CHARS {
            return None;
        }
        let lines: Vec<String> = raw
            .lines()
            .map(str::trim)
            .filter(|line| !line.is_empty())
            .map(normalize)
            .collect();
        let header = lines
            .iter()
            .take(HEADER_LINES)
            .cloned()
            .collect::<Vec<_>>()
            .join(" ");
        Some(Self {
            raw: raw.to_owned(),
            normalized: normalize(raw),
            lines,
            header,
        })
    }

    pub(crate) fn raw(&self) -> &str {
        &self.raw
    }

    pub(crate) fn excerpt(&self, chars: usize) -> String {
        self.raw.chars().take(chars).collect()
    }
}

pub(crate) fn normalize(text: &str) -> String {
    let folded = aphel_sdk::text::fold(text).replace('-', " ");
    folded
        .split_whitespace()
        .collect::<Vec<_>>()
        .join(" ")
        .to_uppercase()
}

fn rule_matches(rule: &Rule, text: &Text) -> bool {
    let wanted = normalize(&rule.text);
    if wanted.is_empty() {
        return false;
    }
    match rule.scope {
        RuleScope::Header => text.header.contains(&wanted),
        RuleScope::Line => {
            let line = rule.line.unwrap_or(1).max(1) as usize;
            text.lines
                .get(line - 1)
                .is_some_and(|value| value.contains(&wanted))
        }
        RuleScope::Anywhere => text.normalized.contains(&wanted),
    }
}

pub(crate) fn rules_match(rules: &[Rule], text: &Text) -> bool {
    let (required, optional): (Vec<&Rule>, Vec<&Rule>) =
        rules.iter().partition(|rule| rule.required);
    if required.is_empty() && optional.is_empty() {
        return false;
    }
    required.iter().all(|rule| rule_matches(rule, text))
        && (optional.is_empty() || optional.iter().any(|rule| rule_matches(rule, text)))
}

pub(crate) fn match_type<'a>(types: &'a [DocumentType], text: &Text) -> Option<&'a DocumentType> {
    types
        .iter()
        .filter(|kind| kind.is_active)
        .find(|kind| rules_match(&kind.rules, text))
}

pub(crate) fn compile(pattern: &str) -> Result<Regex, String> {
    Regex::new(&format!("(?i){pattern}")).map_err(|error| error.to_string())
}

fn first_capture(patterns: &[String], text: &Text) -> Option<String> {
    for pattern in patterns {
        let Ok(regex) = compile(pattern) else {
            continue;
        };
        for haystack in [text.raw.as_str(), text.normalized.as_str()] {
            if let Some(found) = regex.captures(haystack) {
                let value = found
                    .get(1)
                    .or_else(|| found.get(0))
                    .map(|matched| matched.as_str().trim().to_owned());
                if let Some(value) = value.filter(|value| !value.is_empty()) {
                    return Some(value);
                }
            }
        }
    }
    None
}

pub(crate) fn parse_date(value: &str) -> Option<NaiveDate> {
    let value = value.trim();
    for format in ["%d/%m/%Y", "%d.%m.%Y", "%d-%m-%Y", "%Y-%m-%d"] {
        if let Ok(date) = NaiveDate::parse_from_str(value, format) {
            return Some(date);
        }
    }
    let folded = aphel_sdk::text::fold(value);
    let regex = Regex::new(r"(\d{1,2})\s+de\s+([a-z]+)\s+de\s+(\d{4})").ok()?;
    let found = regex.captures(&folded)?;
    let month = MONTHS
        .iter()
        .find(|(name, _)| *name == &found[2])
        .map(|(_, month)| *month)?;
    NaiveDate::from_ymd_opt(found[3].parse().ok()?, month, found[1].parse().ok()?)
}

pub(crate) fn parse_period(value: &str) -> Option<NaiveDate> {
    let digits: String = value.chars().filter(char::is_ascii_digit).collect();
    let (month, year) = match digits.len() {
        6 => (digits[..2].parse().ok()?, digits[2..].parse().ok()?),
        8 => {
            return parse_date(value)
                .and_then(|date| NaiveDate::from_ymd_opt(date.year(), date.month(), 1));
        }
        _ => return None,
    };
    NaiveDate::from_ymd_opt(year, month, 1)
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize, ToSchema)]
#[schema(as = DocumentDetected)]
pub(crate) struct Detected {
    #[serde(default)]
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) issued_on: Option<NaiveDate>,
    #[serde(default)]
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) expires_on: Option<NaiveDate>,
    #[serde(default)]
    #[schema(value_type = Option<String>, format = Date)]
    pub(crate) period: Option<NaiveDate>,
    #[serde(default)]
    pub(crate) year: Option<i32>,
    #[serde(default)]
    pub(crate) identifier: Option<String>,
}

pub(crate) fn extract(kind: &DocumentType, text: &Text) -> Detected {
    let extraction = &kind.extraction;
    let issued = if extraction.issued.is_empty() {
        let defaults: Vec<String> = DEFAULT_ISSUED
            .iter()
            .map(|pattern| (*pattern).to_owned())
            .collect();
        first_capture(&defaults, text).or_else(|| first_capture(&[ANY_DATE.to_owned()], text))
    } else {
        first_capture(&extraction.issued, text)
    };
    let mut detected = Detected {
        issued_on: issued.as_deref().and_then(parse_date),
        expires_on: first_capture(&extraction.expires, text)
            .as_deref()
            .and_then(parse_date),
        period: first_capture(&extraction.period, text)
            .as_deref()
            .and_then(parse_period),
        year: first_capture(&extraction.year, text).and_then(|value| value.parse().ok()),
        identifier: first_capture(&extraction.identifier, text),
    };
    apply_validity(kind, &mut detected);
    detected
}

pub(crate) fn apply_validity(kind: &DocumentType, detected: &mut Detected) {
    if detected.expires_on.is_some() {
        return;
    }
    let days = match kind.validity.as_str() {
        VALIDITY_FIXED | VALIDITY_DOCUMENT => kind.validity_days,
        _ => None,
    };
    if let (Some(days), Some(issued)) = (days, detected.issued_on) {
        detected.expires_on = Some(issued + Duration::days(i64::from(days)));
    }
}

pub(crate) fn format_name(pattern: &str, detected: &Detected) -> Option<String> {
    let mut name = pattern.to_owned();
    if name.contains("{DDMMAA}") {
        let date = detected.expires_on.or(detected.issued_on)?;
        name = name.replace("{DDMMAA}", &date.format("%d%m%y").to_string());
    }
    if name.contains("{MMAAAA}") {
        name = name.replace("{MMAAAA}", &detected.period?.format("%m%Y").to_string());
    }
    if name.contains("{AAAA}") {
        let year = detected
            .year
            .or(detected.issued_on.map(|date| date.year()))
            .or(detected.period.map(|date| date.year()))?;
        name = name.replace("{AAAA}", &year.to_string());
    }
    if name.contains("{XX}") {
        let identifier = detected.identifier.as_deref()?;
        let value = identifier
            .parse::<u32>()
            .map(|number| format!("{number:02}"))
            .unwrap_or_else(|_| identifier.to_owned());
        name = name.replace("{XX}", &value);
    }
    if name.contains("{TAL}") {
        name = name.replace("{TAL}", detected.identifier.as_deref()?);
    }
    Some(name)
}

pub(crate) struct FileNameMatch<'a> {
    pub(crate) kind: &'a DocumentType,
    pub(crate) extra: Option<String>,
    pub(crate) identifier: Option<String>,
}

pub(crate) fn from_file_name<'a>(
    types: &'a [DocumentType],
    file_name: &str,
) -> Option<FileNameMatch<'a>> {
    let stem = file_name
        .rsplit_once('.')
        .map(|(stem, _)| stem)
        .unwrap_or(file_name)
        .trim()
        .to_lowercase();
    let trailing = Regex::new(r"[_\-. ]?([0-9a-z]{14}|\d{11})$").ok()?;
    let (rest, identifier) = match trailing.captures(&stem) {
        Some(found) if found[1].chars().filter(char::is_ascii_digit).count() >= 11 => {
            let start = found
                .get(0)
                .map(|matched| matched.start())
                .unwrap_or(stem.len());
            (stem[..start].to_owned(), Some(found[1].to_uppercase()))
        }
        _ => (stem.clone(), None),
    };
    let rest = rest.trim_end_matches(['_', '-', '.', ' ']);
    let mut candidates: Vec<&DocumentType> = types.iter().filter(|kind| kind.is_active).collect();
    candidates.sort_by_key(|kind| std::cmp::Reverse(kind.key.len()));
    for kind in candidates {
        let key = kind.key.to_lowercase();
        if rest == key {
            return Some(FileNameMatch {
                kind,
                extra: None,
                identifier,
            });
        }
        if let Some(extra) = rest
            .strip_prefix(&format!("{key}_"))
            .filter(|extra| !extra.is_empty())
        {
            return Some(FileNameMatch {
                kind,
                extra: Some(extra.to_owned()),
                identifier,
            });
        }
    }
    None
}

pub(crate) fn from_extra(kind: &DocumentType, extra: Option<&str>, today: NaiveDate) -> Detected {
    let mut detected = Detected {
        issued_on: Some(today),
        identifier: extra.map(str::to_owned),
        ..Detected::default()
    };
    if let Some(extra) = extra {
        if extra.len() == 6 && extra.chars().all(|character| character.is_ascii_digit()) {
            detected.period = parse_period(extra);
            detected.identifier = None;
        } else if extra.len() == 4 && extra.chars().all(|character| character.is_ascii_digit()) {
            detected.year = extra.parse().ok();
            detected.identifier = None;
        }
    }
    if kind.validity == VALIDITY_FIXED {
        apply_validity(kind, &mut detected);
    }
    detected
}

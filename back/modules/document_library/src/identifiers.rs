use regex::Regex;

use aphel_sdk::platform::domain::fields::{TextMask, complete_cnpj};

pub(crate) const CNPJ: &str = aphel_sdk::party::directory::CNPJ;
pub(crate) const CPF: &str = aphel_sdk::party::directory::CPF;
const LOOKAHEAD: usize = 50;

fn push(found: &mut Vec<String>, value: String) {
    if !found.contains(&value) {
        found.push(value);
    }
}

pub(crate) fn cnpjs(text: &str) -> Vec<String> {
    let mut found = Vec::new();
    let Ok(masked) =
        Regex::new(r"([0-9A-Za-z]{2})\.([0-9A-Za-z]{3})\.([0-9A-Za-z]{3})/([0-9A-Za-z]{4})-")
    else {
        return found;
    };
    for captures in masked.captures_iter(text) {
        let base: String = (1..=4).map(|index| captures[index].to_owned()).collect();
        let Some(complete) = complete_cnpj(&base) else {
            continue;
        };
        let end = captures.get(0).map(|matched| matched.end()).unwrap_or(0);
        let after: String = text[end..].chars().take(LOOKAHEAD).collect();
        let digits = &complete[12..];
        let Ok(check) = Regex::new(&format!(r"(?:^|\D){digits}(?:\D|$)")) else {
            continue;
        };
        if check.is_match(&after) {
            push(&mut found, complete);
        }
    }
    if let Ok(plain) = Regex::new(r"\b(\d{14})\b") {
        for captures in plain.captures_iter(text) {
            if let Ok(valid) = TextMask::Cnpj.normalize(&captures[1]) {
                push(&mut found, valid);
            }
        }
    }
    found
}

pub(crate) fn cnpj_roots(text: &str) -> Vec<String> {
    let mut found = Vec::new();
    let Ok(root) = Regex::new(r"(?i)raiz[^0-9]{0,40}(\d{2})\.?(\d{3})\.?(\d{3})") else {
        return found;
    };
    for captures in root.captures_iter(text) {
        let base = format!("{}{}{}0001", &captures[1], &captures[2], &captures[3]);
        if let Some(headquarters) = complete_cnpj(&base) {
            push(&mut found, headquarters);
        }
    }
    found
}

pub(crate) fn cpfs(text: &str) -> Vec<String> {
    let mut found = Vec::new();
    let Ok(masked) = Regex::new(r"\b(\d{3}\.\d{3}\.\d{3}-\d{2})\b") else {
        return found;
    };
    for captures in masked.captures_iter(text) {
        if let Ok(valid) = TextMask::Cpf.normalize(&captures[1]) {
            push(&mut found, valid);
        }
    }
    found
}

pub(crate) fn scheme_of(value: &str) -> &'static str {
    if value.len() == 11 { CPF } else { CNPJ }
}

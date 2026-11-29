use regex::Regex;

use aphel_sdk::platform::domain::fields::TextMask;

use crate::vocabulary::{IdentifierRule, Vocabulary};

fn push(found: &mut Vec<String>, value: String) {
    if !found.contains(&value) {
        found.push(value);
    }
}

fn apply(rule: &IdentifierRule, text: &str, found: &mut Vec<String>) {
    let (Ok(regex), Some(mask)) = (Regex::new(&rule.pattern), TextMask::parse(&rule.mask)) else {
        return;
    };
    for captures in regex.captures_iter(text) {
        let mut base: String = captures
            .iter()
            .skip(1)
            .flatten()
            .map(|group| group.as_str())
            .collect();
        base.push_str(&rule.append);
        let value = if rule.complete {
            mask.complete(&base)
        } else {
            mask.normalize(&base).ok()
        };
        let Some(value) = value else {
            continue;
        };
        if let Some(within) = rule.confirm_within {
            let end = captures.get(0).map_or(0, |matched| matched.end());
            let after: String = text[end..].chars().take(within).collect();
            let check = value.get(base.len()..).unwrap_or_default();
            let confirmed = Regex::new(&format!(r"(?:^|\D){check}(?:\D|$)"))
                .is_ok_and(|check| check.is_match(&after));
            if !confirmed {
                continue;
            }
        }
        push(found, value);
    }
}

pub(crate) fn find(vocabulary: &Vocabulary, text: &str, by_root: bool) -> Vec<String> {
    let mut found = Vec::new();
    for rule in &vocabulary.identifiers {
        if by_root || !rule.by_root {
            apply(rule, text, &mut found);
        }
    }
    found
}

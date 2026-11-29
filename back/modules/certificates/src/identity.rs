use chrono::NaiveDate;
use serde::Deserialize;

use aphel_sdk::Ctx;

pub(crate) const IDENTITY_POINT: &str = "certificates.identity";
const DEFAULT_PRIORITY: i64 = 100;

#[derive(Debug, Clone, Deserialize)]
pub(crate) struct Field {
    pub(crate) oid: String,
    #[serde(default)]
    pub(crate) start: usize,
    #[serde(default)]
    pub(crate) length: Option<usize>,
    #[serde(default)]
    pub(crate) digits: Option<usize>,
    #[serde(default)]
    pub(crate) date_format: Option<String>,
}

#[derive(Debug, Clone, Deserialize)]
pub(crate) struct Profile {
    pub(crate) kind: String,
    #[serde(default = "default_priority")]
    pub(crate) priority: i64,
    pub(crate) identifier: String,
    pub(crate) document: String,
    pub(crate) holder: Field,
    #[serde(default)]
    pub(crate) responsible_name: Option<Field>,
    #[serde(default)]
    pub(crate) responsible_document: Option<Field>,
    #[serde(default)]
    pub(crate) responsible_birth: Option<Field>,
    #[serde(default)]
    pub(crate) strip_common_name_number: bool,
}

fn default_priority() -> i64 {
    DEFAULT_PRIORITY
}

pub(crate) fn profiles(ctx: &Ctx<'_>) -> Vec<Profile> {
    let mut profiles: Vec<Profile> = ctx
        .app()
        .runtime_contributions(IDENTITY_POINT)
        .into_iter()
        .filter_map(|contribution| serde_json::from_value(contribution.data.clone()).ok())
        .collect();
    profiles.sort_by(|left, right| {
        left.priority
            .cmp(&right.priority)
            .then_with(|| left.kind.cmp(&right.kind))
    });
    profiles
}

fn encode_oid(dotted: &str) -> Option<Vec<u8>> {
    let parts: Vec<u64> = dotted
        .split('.')
        .map(|part| part.parse().ok())
        .collect::<Option<_>>()?;
    let [first, second, rest @ ..] = parts.as_slice() else {
        return None;
    };
    let mut body = Vec::new();
    for value in std::iter::once(first * 40 + second).chain(rest.iter().copied()) {
        let mut chunk = vec![(value & 0x7F) as u8];
        let mut left = value >> 7;
        while left > 0 {
            chunk.push((left & 0x7F) as u8 | 0x80);
            left >>= 7;
        }
        body.extend(chunk.into_iter().rev());
    }
    let length = u8::try_from(body.len())
        .ok()
        .filter(|length| *length < 128)?;
    Some([vec![0x06, length], body].concat())
}

fn read_length(der: &[u8], at: usize) -> Option<(usize, usize)> {
    let first = *der.get(at)?;
    if first & 0x80 == 0 {
        return Some((usize::from(first), 1));
    }
    let count = usize::from(first & 0x7F);
    if count == 0 || count > 4 {
        return None;
    }
    let mut length = 0usize;
    for index in 0..count {
        length = (length << 8) | usize::from(*der.get(at + 1 + index)?);
    }
    Some((length, 1 + count))
}

fn other_name(der: &[u8], oid: &str) -> Option<String> {
    let oid = encode_oid(oid)?;
    let start = der.windows(oid.len()).position(|window| window == oid)? + oid.len();
    let mut at = start;
    if *der.get(at)? == 0xA0 {
        let (_, size) = read_length(der, at + 1)?;
        at += 1 + size;
    }
    let tag = *der.get(at)?;
    if !matches!(tag, 0x04 | 0x0C | 0x13 | 0x16) {
        return None;
    }
    let (length, size) = read_length(der, at + 1)?;
    let value = der.get(at + 1 + size..at + 1 + size + length)?;
    let text: String = value.iter().map(|byte| char::from(*byte)).collect();
    let text = text.trim().to_owned();
    (!text.is_empty()).then_some(text)
}

impl Field {
    pub(crate) fn text(&self, der: &[u8]) -> Option<String> {
        let value = other_name(der, &self.oid)?;
        let value = match self.length {
            Some(length) => value.get(self.start..self.start + length)?.to_owned(),
            None => value.get(self.start..)?.to_owned(),
        };
        match self.digits {
            Some(expected) => {
                let digits: String = value.chars().filter(char::is_ascii_digit).collect();
                (digits.len() == expected && digits.chars().any(|digit| digit != '0'))
                    .then_some(digits)
            }
            None => (!value.is_empty()).then_some(value),
        }
    }

    pub(crate) fn date(&self, der: &[u8]) -> Option<NaiveDate> {
        let value = self.text(der)?;
        if value.chars().all(|character| character == '0') {
            return None;
        }
        NaiveDate::parse_from_str(&value, self.date_format.as_deref()?).ok()
    }
}

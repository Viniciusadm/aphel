use serde::Deserialize;

use aphel_sdk::Ctx;

pub(crate) const RECOGNITION_POINT: &str = "document_library.recognition";

#[derive(Debug, Clone, Default, Deserialize)]
pub(crate) struct Scheme {
    pub(crate) scheme: String,
    pub(crate) length: usize,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub(crate) struct IdentifierRule {
    pub(crate) pattern: String,
    pub(crate) mask: String,
    #[serde(default)]
    pub(crate) append: String,
    #[serde(default)]
    pub(crate) complete: bool,
    #[serde(default)]
    pub(crate) confirm_within: Option<usize>,
    #[serde(default)]
    pub(crate) by_root: bool,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub(crate) struct FileNameRule {
    pub(crate) pattern: String,
    #[serde(default)]
    pub(crate) min_digits: usize,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub(crate) struct Vocabulary {
    pub(crate) months: Vec<String>,
    pub(crate) long_date: Option<String>,
    pub(crate) issued: Vec<String>,
    pub(crate) schemes: Vec<Scheme>,
    pub(crate) identifiers: Vec<IdentifierRule>,
    pub(crate) file_name: Option<FileNameRule>,
}

impl Vocabulary {
    fn merge(&mut self, other: Self) {
        if self.months.is_empty() {
            self.months = other.months;
            self.long_date = other.long_date;
        }
        self.issued.extend(other.issued);
        self.schemes.extend(other.schemes);
        self.identifiers.extend(other.identifiers);
        self.file_name = self.file_name.take().or(other.file_name);
    }

    pub(crate) fn scheme_of(&self, value: &str) -> Option<&str> {
        self.schemes
            .iter()
            .find(|scheme| scheme.length == value.len())
            .map(|scheme| scheme.scheme.as_str())
    }
}

pub(crate) fn load(ctx: &Ctx<'_>) -> Vocabulary {
    let mut contributions = ctx.app().runtime_contributions(RECOGNITION_POINT);
    contributions.sort_by(|left, right| left.name.cmp(right.name));
    let mut vocabulary = Vocabulary::default();
    for contribution in contributions {
        if let Ok(found) = serde_json::from_value(contribution.data.clone()) {
            vocabulary.merge(found);
        }
    }
    vocabulary
}

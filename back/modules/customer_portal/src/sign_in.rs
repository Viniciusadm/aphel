use std::collections::BTreeMap;

use async_trait::async_trait;
use regex::RegexBuilder;
use serde::Deserialize;
use serde_json::{Value, json};

use aphel_contract_site::{SignInIdentity, SiteSignInIdentifiers};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::customer_portal::KEY;
use aphel_sdk::platform::application::organization_admin::ListWindow;
use aphel_sdk::platform::application::query::{Filter, FilterOperator, RecordQuery};

use crate::store;

const POINT: &str = "customer_portal.login_identifier";
const MAX_INPUT_CHARS: usize = 100;
const MAX_PATTERN_BYTES: usize = 256 * 1024;
const MAX_COMPANIES: u64 = 5;

#[derive(Debug, Deserialize)]
struct Identifier {
    label: BTreeMap<String, String>,
    field: String,
    pattern: String,
    #[serde(default)]
    ignore: String,
    #[serde(default)]
    uppercase: bool,
}

impl Identifier {
    fn normalize(&self, input: &str) -> Option<String> {
        let mut value: String = input
            .trim()
            .chars()
            .filter(|character| !self.ignore.contains(*character))
            .collect();
        if self.uppercase {
            value = value.to_uppercase();
        }
        let pattern = RegexBuilder::new(&format!("^(?:{})$", self.pattern))
            .size_limit(MAX_PATTERN_BYTES)
            .build()
            .inspect_err(|error| tracing::warn!(%error, "invalid sign-in identifier pattern"))
            .ok()?;
        pattern.is_match(&value).then_some(value)
    }
}

fn identifiers() -> Vec<(&'static str, Identifier)> {
    let mut identifiers: Vec<(&'static str, Identifier)> = aphel_sdk::platform::modules::app()
        .runtime_contributions(POINT)
        .into_iter()
        .filter_map(|contribution| {
            serde_json::from_value(contribution.data.clone())
                .inspect_err(|error| {
                    tracing::warn!(name = contribution.name, %error, "ignoring an invalid sign-in identifier");
                })
                .ok()
                .map(|identifier| (contribution.name, identifier))
        })
        .collect();
    identifiers.sort_by_key(|(name, _)| *name);
    identifiers
}

async fn companies(ctx: &Ctx<'_>, field: &str, value: &str) -> Result<Vec<String>, AppError> {
    let query = RecordQuery {
        filter: Some(Filter::condition(field, FilterOperator::Eq, json!(value))),
        window: ListWindow {
            offset: 0,
            limit: MAX_COMPANIES,
        },
        ..RecordQuery::default()
    };
    Ok(
        aphel_sdk::record_context::list(ctx, aphel_sdk::organizations::RECORD_TYPE, query)
            .await?
            .items
            .iter()
            .filter_map(|record| record.get("id").and_then(Value::as_str))
            .map(str::to_owned)
            .collect(),
    )
}

pub(crate) struct PortalSignIn;

#[async_trait]
impl SiteSignInIdentifiers for PortalSignIn {
    fn labels(&self) -> Vec<BTreeMap<String, String>> {
        identifiers()
            .into_iter()
            .map(|(_, identifier)| identifier.label)
            .collect()
    }

    async fn identify(
        &self,
        ctx: &Ctx<'_>,
        input: &str,
    ) -> Result<Option<SignInIdentity>, AppError> {
        if input.chars().count() > MAX_INPUT_CHARS {
            return Ok(None);
        }
        let Some((name, identifier, value)) =
            identifiers().into_iter().find_map(|(name, identifier)| {
                let value = identifier.normalize(input)?;
                Some((name, identifier, value))
            })
        else {
            return Ok(None);
        };
        let companies = companies(ctx, &identifier.field, &value)
            .await
            .unwrap_or_else(|error| {
                tracing::warn!(%error, name, "could not look up a sign-in identifier");
                Vec::new()
            });
        Ok(Some(SignInIdentity {
            key: format!("{KEY}:{name}:{value}"),
            person_ids: store::persons_of_companies(ctx.pool(), &companies).await?,
        }))
    }
}

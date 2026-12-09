use std::sync::Arc;

use serde_json::{Value, json};

use crate::agents::model::{Agent, ToolInfo};
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{Effect, OperationEntry};
use aphel_sdk::ai::{AiTool, truncate};

const MAX_RESULT_CHARS: usize = 8_000;

pub(crate) fn label(ctx: &Ctx<'_>, key: &str, locale: &str) -> String {
    let entry = ctx.app().operation(key);
    entry
        .as_ref()
        .and_then(|entry| {
            entry
                .spec
                .labels
                .as_ref()
                .map(|labels| labels.get(locale).to_owned())
        })
        .filter(|label| !label.is_empty())
        .or_else(|| {
            entry
                .map(|entry| entry.spec.description.trim().to_owned())
                .filter(|description| !description.is_empty())
        })
        .unwrap_or_else(|| key.to_owned())
}

pub(crate) fn catalog(ctx: &Ctx<'_>, locale: &str) -> Vec<ToolInfo> {
    let mut tools: Vec<ToolInfo> = ctx
        .app()
        .ai_tools()
        .iter()
        .map(|entry| ToolInfo {
            key: entry.key.to_owned(),
            label: label(ctx, entry.key, locale),
            description: entry.spec.description.to_owned(),
            effect: entry.spec.effect.as_str().to_owned(),
            permission: entry.spec.permission.map(str::to_owned),
            runs_in_assisted_mode: entry.spec.effect == Effect::Read && !entry.spec.expose.party,
            for_customers: entry.spec.expose.party,
        })
        .collect();
    tools.sort_by(|left, right| left.label.cmp(&right.label));
    tools
}

fn name_of(key: &str) -> String {
    key.replace('.', "__")
}

pub(crate) struct Toolbox {
    entries: Vec<Arc<OperationEntry>>,
}

impl Toolbox {
    fn granted(ctx: &Ctx<'_>, agent: &Agent, allowed: impl Fn(&OperationEntry) -> bool) -> Self {
        Self {
            entries: ctx
                .app()
                .ai_tools()
                .into_iter()
                .filter(|entry| agent.tools.iter().any(|tool| tool == entry.key))
                .filter(|entry| !entry.spec.expose.party && allowed(entry))
                .collect(),
        }
    }

    pub(crate) fn assisted(ctx: &Ctx<'_>, agent: &Agent) -> Self {
        Self::granted(ctx, agent, |entry| entry.spec.effect == Effect::Read)
    }

    pub(crate) fn autonomous(ctx: &Ctx<'_>, agent: &Agent) -> Self {
        Self::granted(ctx, agent, |_| true)
    }

    pub(crate) fn conversation(ctx: &Ctx<'_>, agent: &Agent) -> Self {
        Self {
            entries: ctx
                .app()
                .party_tools()
                .into_iter()
                .filter(|entry| agent.tools.iter().any(|tool| tool == entry.key))
                .collect(),
        }
    }

    pub(crate) fn is_empty(&self) -> bool {
        self.entries.is_empty()
    }

    pub(crate) fn definitions(&self) -> Vec<AiTool> {
        self.entries
            .iter()
            .map(|entry| AiTool {
                name: name_of(entry.key),
                description: entry.spec.description.to_owned(),
                input_schema: entry
                    .spec
                    .input_schema
                    .clone()
                    .unwrap_or_else(|| json!({ "type": "object" })),
            })
            .collect()
    }

    pub(crate) fn find(&self, name: &str) -> Option<&Arc<OperationEntry>> {
        self.entries.iter().find(|entry| name_of(entry.key) == name)
    }

    pub(crate) fn find_key(&self, key: &str) -> Option<&Arc<OperationEntry>> {
        self.entries.iter().find(|entry| entry.key == key)
    }
}

pub(crate) async fn call(
    ctx: &Ctx<'_>,
    entry: &OperationEntry,
    input: Value,
) -> Result<Value, AppError> {
    entry.call(ctx, input).await
}

pub(crate) fn result_text(result: &Result<Value, AppError>) -> (String, bool) {
    match result {
        Ok(value) => (truncate(&value.to_string(), MAX_RESULT_CHARS), false),
        Err(error) => (
            truncate(
                &format!("The tool failed: {error}{}", error_details(error)),
                MAX_RESULT_CHARS,
            ),
            true,
        ),
    }
}

fn error_details(error: &AppError) -> String {
    match error {
        AppError::InvalidFields { fields, .. } | AppError::CodedFields { fields, .. }
            if !fields.is_empty() =>
        {
            let details: Vec<String> = fields
                .iter()
                .map(|violation| format!("{}: {}", violation.field, violation.message))
                .collect();
            format!(" ({})", details.join("; "))
        }
        AppError::CodedDetails { details, .. } if !details.is_null() => format!(" ({details})"),
        _ => String::new(),
    }
}

use std::sync::Arc;

use serde_json::Value;

use crate::Ctx;
use crate::modules::plugin_bridge::{OperationFuture, OperationHandler};

pub struct RuntimeContribution {
    pub owner: &'static str,
    pub point: &'static str,
    pub name: &'static str,
    pub title: Option<String>,
    pub data: Value,
    pub source: Option<String>,
    handler: Arc<dyn OperationHandler>,
}

impl RuntimeContribution {
    pub fn new(
        owner: &'static str,
        point: &'static str,
        name: &'static str,
        title: Option<String>,
        data: Value,
        handler: Arc<dyn OperationHandler>,
    ) -> Self {
        Self {
            owner,
            point,
            name,
            title,
            data,
            source: None,
            handler,
        }
    }

    pub fn from_source(mut self, source: impl Into<String>) -> Self {
        self.source = Some(source.into());
        self
    }

    pub fn call<'a>(&'a self, ctx: &'a Ctx<'_>, input: Value) -> OperationFuture<'a> {
        self.handler.call(ctx, input)
    }
}

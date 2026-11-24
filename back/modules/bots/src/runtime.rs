use std::sync::Arc;

use async_trait::async_trait;
use chrono::Utc;
use serde_json::Value;
use uuid::Uuid;

use crate::engine::{self, Inbound};
use crate::model::{SESSION_EXPIRED, SESSION_RELEASED};
use crate::{BOT_ACTOR, HANDLER, KEY, store};
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{CONVERSATION_RELEASED, HANDLER_KEY, MESSAGE_RECEIVED, MESSAGE_SENT};
use aphel_sdk::module::WorkerEnv;
use aphel_sdk::platform::application::jobs::ScheduledJobDefinition;
use aphel_sdk::platform::application::shared::{
    DomainEvent, EventConsumer, JobContext, JobHandler,
};
use aphel_sdk::platform::domain::access::AccessScope;

pub(crate) const EXPIRE_JOB: &str = "bots.expire";
const EXPIRE_CRON: &str = "0 * * * * *";
const EXPIRE_BATCH: u32 = 200;

fn bot_scope() -> AccessScope {
    AccessScope::system().acting_as(BOT_ACTOR, KEY)
}

fn uuid(payload: &Value, key: &str) -> Option<Uuid> {
    payload
        .get(key)
        .and_then(Value::as_str)
        .and_then(|value| Uuid::parse_str(value).ok())
}

fn first_link(payload: &Value) -> Option<Uuid> {
    payload
        .get("links")
        .and_then(Value::as_array)
        .and_then(|links| links.first())
        .and_then(|link| link.get("record_id"))
        .and_then(Value::as_str)
        .and_then(|id| Uuid::parse_str(id).ok())
}

pub(crate) struct Consumer {
    env: WorkerEnv,
}

impl Consumer {
    pub(crate) fn shared(env: WorkerEnv) -> Arc<dyn EventConsumer> {
        Arc::new(Self { env })
    }
}

#[async_trait]
impl EventConsumer for Consumer {
    fn name(&self) -> &str {
        "bots.conversations"
    }

    fn accepts(&self, event_type: &str) -> bool {
        matches!(
            event_type,
            MESSAGE_RECEIVED | MESSAGE_SENT | CONVERSATION_RELEASED
        )
    }

    async fn consume(&self, event: &DomainEvent) -> Result<(), AppError> {
        let payload = &event.payload;
        if event.record.as_ref().map(|record| record.record_id) != first_link(payload) {
            return Ok(());
        }
        let Some(conversation_id) = uuid(payload, "conversation_id") else {
            return Ok(());
        };
        let scope = bot_scope();
        let ctx = self.env.ctx(&scope).await?;
        match event.event_type.as_str() {
            MESSAGE_RECEIVED => {
                if payload.get(HANDLER_KEY).and_then(Value::as_str) != Some(HANDLER) {
                    return Ok(());
                }
                let Some(message_id) = uuid(payload, "message_id") else {
                    return Ok(());
                };
                engine::receive(
                    &ctx,
                    Inbound {
                        conversation_id,
                        message_id,
                        body: payload
                            .get("excerpt")
                            .and_then(Value::as_str)
                            .unwrap_or_default()
                            .to_owned(),
                        option_id: payload
                            .get("option_id")
                            .and_then(Value::as_str)
                            .map(str::to_owned),
                    },
                )
                .await
            }
            MESSAGE_SENT => {
                if payload.get("sent_by_user_id").is_none_or(Value::is_null) {
                    return Ok(());
                }
                engine::end_session(&ctx, conversation_id, SESSION_RELEASED, true)
                    .await
                    .map(|_| ())
            }
            _ => engine::end_session(&ctx, conversation_id, SESSION_RELEASED, false)
                .await
                .map(|_| ()),
        }
    }
}

pub(crate) fn expire_schedule() -> ScheduledJobDefinition {
    ScheduledJobDefinition::new(EXPIRE_JOB, EXPIRE_CRON)
        .expect("the bot expiry cron expression is valid")
        .with_max_attempts(1)
}

pub(crate) struct Expire {
    env: WorkerEnv,
}

impl Expire {
    pub(crate) fn new(env: WorkerEnv) -> Self {
        Self { env }
    }
}

#[async_trait]
impl JobHandler for Expire {
    fn kind(&self) -> &str {
        EXPIRE_JOB
    }

    async fn handle(&self, _context: &JobContext, _payload: Value) -> Result<(), AppError> {
        let scope = bot_scope();
        let ctx = self.env.ctx(&scope).await?;
        for session in store::expired_sessions(ctx.pool(), Utc::now(), EXPIRE_BATCH).await? {
            if let Err(error) =
                engine::end_session(&ctx, session.conversation_id, SESSION_EXPIRED, true).await
            {
                tracing::warn!(%error, session = %session.id, "bot session could not expire");
            }
        }
        Ok(())
    }
}

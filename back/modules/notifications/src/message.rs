use async_trait::async_trait;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::application::NotificationRepository;
use crate::infrastructure::{MySqlNotificationRepository, notification_phone};
use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::shared::{Job, JobContext, JobHandler};
use aphel_sdk::platform::domain::access::AccessScope;

pub const NOTIFICATION_MESSAGE_JOB: &str = "notification.message";

pub fn message_job(notification_id: Uuid) -> Job {
    Job::new(
        NOTIFICATION_MESSAGE_JOB,
        json!({ "notification_id": notification_id.to_string() }),
    )
    .with_unique_key(format!("{NOTIFICATION_MESSAGE_JOB}:{notification_id}"))
    .with_max_attempts(3)
}

pub struct NotificationMessageHandler {
    pub pool: aphel_sdk::platform::database::Db,
}

#[async_trait]
impl JobHandler for NotificationMessageHandler {
    fn kind(&self) -> &str {
        NOTIFICATION_MESSAGE_JOB
    }

    async fn handle(&self, _context: &JobContext, payload: Value) -> Result<(), AppError> {
        let Some(id) = payload
            .get("notification_id")
            .and_then(Value::as_str)
            .and_then(|id| Uuid::parse_str(id).ok())
        else {
            return Ok(());
        };
        let Some(notification) = MySqlNotificationRepository::new(self.pool.clone())
            .find_deliverable(id)
            .await?
        else {
            return Ok(());
        };
        let Some(phone) = notification_phone(&self.pool, notification.user_id.as_str()).await?
        else {
            return Ok(());
        };
        let runtime = aphel_sdk::runtime()?;
        let system = AccessScope::system();
        let ctx = runtime.ctx(&system).await?;
        let Some(messenger) = aphel_sdk::notifications::messenger(&ctx) else {
            return Ok(());
        };
        if !messenger.ready(&ctx).await? {
            return Ok(());
        }
        let link = notification.view.link.as_deref().map(|link| {
            if link.starts_with('/') {
                format!("{}{link}", ctx.app_root_url().trim_end_matches('/'))
            } else {
                link.to_owned()
            }
        });
        messenger
            .send(
                &ctx,
                &phone,
                &notification.view.title,
                notification.view.body.as_deref(),
                link.as_deref(),
            )
            .await
    }
}

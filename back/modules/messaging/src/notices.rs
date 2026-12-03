use async_trait::async_trait;

use crate::channels::{self, ChannelContext, OutgoingContent, OutgoingMessage};
use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::channel_provider;
use aphel_sdk::notifications::NotificationMessenger;
use aphel_sdk::party::ContactPointKind;

const NO_CHANNEL: &str = "messaging_no_notice_channel";

pub(crate) struct StaffNotices;

async fn channel(ctx: &Ctx<'_>) -> Result<Option<store::StoredChannel>, AppError> {
    for channel in store::notice_channels(ctx.pool()).await? {
        if channel_provider(channel.kind.as_str())
            .is_ok_and(|provider| provider.contact_kind() == ContactPointKind::Phone)
        {
            return Ok(Some(channel));
        }
    }
    Ok(None)
}

#[async_trait]
impl NotificationMessenger for StaffNotices {
    async fn ready(&self, ctx: &Ctx<'_>) -> Result<bool, AppError> {
        Ok(channel(ctx).await?.is_some())
    }

    async fn send(
        &self,
        ctx: &Ctx<'_>,
        to: &str,
        title: &str,
        body: Option<&str>,
        link: Option<&str>,
    ) -> Result<(), AppError> {
        let channel = channel(ctx).await?.ok_or_else(|| {
            AppError::unavailable_code(NO_CHANNEL, "no messaging channel sends staff notifications")
        })?;
        let provider = channel_provider(channel.kind.as_str())?;
        let credentials = channels::load_credentials(ctx, &channel).await?;
        let text: String = [Some(title), body, link]
            .into_iter()
            .flatten()
            .map(str::trim)
            .filter(|part| !part.is_empty())
            .collect::<Vec<_>>()
            .join("\n\n")
            .chars()
            .take(provider.max_body_chars())
            .collect();
        let content = match (
            channel.notices.template_name.as_deref(),
            channel.notices.template_language.as_deref(),
        ) {
            (Some(name), Some(language)) => OutgoingContent::Template {
                name: name.to_owned(),
                language: language.to_owned(),
                parameters: vec![
                    title.chars().take(200).collect(),
                    body.unwrap_or("-").chars().take(900).collect(),
                    link.unwrap_or("-").to_owned(),
                ],
                header: None,
            },
            _ => OutgoingContent::Text,
        };
        let message = OutgoingMessage {
            to: to.to_owned(),
            to_name: None,
            body: text,
            subject: None,
            message_id: uuid::Uuid::now_v7().to_string(),
            in_reply_to: None,
            references: Vec::new(),
            content,
            media: None,
        };
        provider
            .send(
                ctx,
                &ChannelContext {
                    channel_id: channel.id,
                    config: &channel.config,
                    credentials: &credentials,
                },
                &message,
            )
            .await
            .map(drop)
            .map_err(|error| AppError::unavailable_code(error.code, error.message))
    }
}

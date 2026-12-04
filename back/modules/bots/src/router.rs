use async_trait::async_trait;

use crate::{HANDLER, store};
use aphel_contract_crm::CrmRecordTypes;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::messaging::{ConversationRouter, RoutingRequest, channel_provider};
use aphel_sdk::party::ContactPointKind;
use aphel_sdk::platform::application::shared::RecordType;

pub(crate) struct Router;

fn is_email(kind: &str) -> bool {
    channel_provider(kind).is_ok_and(|provider| provider.contact_kind() == ContactPointKind::Email)
}

#[async_trait]
impl ConversationRouter for Router {
    fn key(&self) -> &'static str {
        HANDLER
    }

    async fn claims(&self, ctx: &Ctx<'_>, request: &RoutingRequest<'_>) -> Result<bool, AppError> {
        let only_parties = request.links.iter().all(|link| {
            link.record_type == RecordType::CONTACT || link.record_type == RecordType::COMPANY
        });
        if !only_parties || is_email(request.channel_kind) {
            return Ok(false);
        }
        Ok(store::flows(ctx.pool())
            .await?
            .iter()
            .any(|flow| flow.serves(request.channel_id)))
    }
}

use aphel_kernel::Ctx;
use aphel_kernel::errors::{AppError, CodedKind};
use aphel_kernel::modules::{AppBuilder, OperationSpec};
use aphel_sdk::people::PersonCompanies;
use aphel_sdk::platform::application::shared::RecordType;
use aphel_sdk::{OperationKey, operation};
use serde::Deserialize;
use serde_json::{Value, json};
use uuid::Uuid;

use crate::domain::{LinkCompanyCommand, contact_not_found};
use crate::service;
use aphel_contract_crm::CrmRecordTypes;

pub(crate) struct Companies;

#[async_trait::async_trait]
impl PersonCompanies for Companies {
    async fn link(&self, ctx: &Ctx<'_>, person: Uuid, company: Uuid) -> Result<bool, AppError> {
        if aphel_sdk::party::companies_of(ctx, person)
            .await?
            .contains(&company)
        {
            return Ok(false);
        }
        let contact = ctx
            .load_record(RecordType::CONTACT.as_str(), person)
            .await?
            .ok_or_else(contact_not_found)?;
        if contact.get("company_id").is_none_or(Value::is_null) {
            match ctx
                .update_record(
                    RecordType::CONTACT.as_str(),
                    person,
                    json!({ "company_id": company.to_string() }),
                )
                .await
            {
                Err(AppError::CodedDetails {
                    kind: CodedKind::Conflict,
                    ..
                }) => {}
                result => return result.map(|_| true),
            }
        }
        service::link_company(
            ctx,
            &person.to_string(),
            LinkCompanyCommand {
                company_id: company.to_string(),
                role: None,
                ip: None,
            },
        )
        .await?;
        Ok(true)
    }

    async fn unlink(&self, ctx: &Ctx<'_>, person: Uuid, company: Uuid) -> Result<bool, AppError> {
        if !crate::store::additional_link(ctx.pool(), person, company).await? {
            return Ok(false);
        }
        service::unlink_company(ctx, &person.to_string(), &company.to_string(), None).await?;
        Ok(true)
    }
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct PairInput {
    person_id: Uuid,
    organization_id: Uuid,
}

const OP_LINK: OperationKey<PairInput, Value> = operation!("people.link_organization");
const OP_UNLINK: OperationKey<PairInput, Value> = operation!("people.unlink_organization");

pub(crate) fn register(app: &mut AppBuilder) {
    app.operation(
        OP_LINK,
        OperationSpec::write("Link one more organization to a person: { person_id, organization_id } -> { changed }. Nothing happens when they are already linked; without a main organization, it becomes the main one")
            .durable()
            .idempotent(),
        |ctx, input| {
            Box::pin(async move {
                let changed = Companies
                    .link(ctx, input.person_id, input.organization_id)
                    .await?;
                Ok(json!({ "changed": changed }))
            })
        },
    );
    app.operation(
        OP_UNLINK,
        OperationSpec::write("Remove an additional organization from a person: { person_id, organization_id } -> { changed }. The main organization is never removed")
            .durable()
            .idempotent(),
        |ctx, input| {
            Box::pin(async move {
                let changed = Companies
                    .unlink(ctx, input.person_id, input.organization_id)
                    .await?;
                Ok(json!({ "changed": changed }))
            })
        },
    );
}

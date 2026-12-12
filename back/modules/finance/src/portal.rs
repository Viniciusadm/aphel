use std::collections::BTreeMap;

use async_trait::async_trait;
use chrono::Months;
use serde_json::{Value, json};

use crate::store;
use aphel_kernel::Ctx;
use aphel_kernel::errors::AppError;
use aphel_sdk::customer_portal::{
    PortalCall, PortalReply, PortalRoleDeclaration, PortalSection, PortalSectionInfo,
};

pub(crate) const ISLANDS: &[&str] = &["receivables"];

pub(crate) struct ReceivablesSection;

#[async_trait]
impl PortalSection for ReceivablesSection {
    fn info(&self) -> PortalSectionInfo {
        PortalSectionInfo {
            key: "finance".to_owned(),
            label: BTreeMap::from([
                ("pt-BR".to_owned(), "Financeiro".to_owned()),
                ("en".to_owned(), "Billing".to_owned()),
            ]),
            roles: vec![PortalRoleDeclaration {
                key: "billing".to_owned(),
                label: BTreeMap::from([
                    ("pt-BR".to_owned(), "Financeiro".to_owned()),
                    ("en".to_owned(), "Billing".to_owned()),
                ]),
            }],
            island: format!("{}:receivables", crate::KEY),
            order: 30,
            icon: Some("wallet".to_owned()),
        }
    }

    async fn handle(&self, ctx: &Ctx<'_>, call: PortalCall) -> Result<PortalReply, AppError> {
        if call.method != "GET" || !call.path.is_empty() {
            return Err(AppError::not_found_code(
                "customer_portal_section_not_found",
                "route not found",
            ));
        }
        let since = ctx
            .now()
            .date_naive()
            .checked_sub_months(Months::new(12))
            .unwrap_or_else(|| ctx.now().date_naive());
        let items: Vec<Value> = store::customer_entries(ctx.pool(), &call.company_id.to_string(), since)
            .await?
            .into_iter()
            .map(|entry| json!({
                "id": entry.id, "name": entry.name, "amount": entry.amount, "paid_amount": entry.paid_amount,
                "due_on": entry.due_on.to_string(), "status": entry.status, "overdue": entry.overdue,
                "charge_url": entry.charge_url, "charge_code": entry.charge_code,
            }))
            .collect();
        Ok(PortalReply::Json(json!({ "items": items })))
    }
}

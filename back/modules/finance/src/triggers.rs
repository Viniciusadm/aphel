use std::sync::Arc;

use aphel_contract_automation::application::AutomationTrigger;
use aphel_contract_automation::application::triggers::{TriggerCandidate, event_context};
use aphel_sdk::platform::application::shared::DomainEvent;

struct FinanceTrigger {
    event_type: &'static str,
    label: &'static str,
    description: &'static str,
}

impl AutomationTrigger for FinanceTrigger {
    fn key(&self) -> &'static str {
        self.event_type
    }

    fn label(&self) -> &'static str {
        self.label
    }

    fn description(&self) -> &'static str {
        self.description
    }

    fn supports(&self, _record_type: &str) -> bool {
        true
    }

    fn listens_to(&self, event_type: &str) -> bool {
        event_type == self.event_type
    }

    fn candidates(&self, event: &DomainEvent) -> Vec<TriggerCandidate> {
        let parent = match (
            event
                .payload
                .get("record_type")
                .and_then(serde_json::Value::as_str),
            event
                .payload
                .get("record_id")
                .and_then(serde_json::Value::as_str),
        ) {
            (Some(record_type), Some(record_id)) => {
                aphel_sdk::platform::application::shared::RecordRef::parse(record_type, record_id)
                    .ok()
            }
            _ => None,
        };
        parent
            .into_iter()
            .chain(event.record.iter().cloned())
            .filter(|record| self.supports(record.record_type.as_str()))
            .take(1)
            .map(|record| TriggerCandidate {
                record,
                context: event_context(self.event_type, event),
            })
            .collect()
    }
}

fn trigger(
    event_type: &'static str,
    label: &'static str,
    description: &'static str,
) -> Arc<dyn AutomationTrigger> {
    Arc::new(FinanceTrigger {
        event_type,
        label,
        description,
    })
}

pub(crate) fn finance_triggers() -> Vec<Arc<dyn AutomationTrigger>> {
    vec![
        trigger(
            "finance_entry.overdue",
            "Lançamento financeiro atrasado",
            "Quando um lançamento a receber ou a pagar passa do vencimento sem ser pago",
        ),
        trigger(
            "finance_entry.paid",
            "Lançamento financeiro pago",
            "Quando um lançamento fica totalmente pago",
        ),
        trigger(
            "finance_entry.payment_received",
            "Pagamento registrado",
            "Quando um pagamento, total ou parcial, é registrado num lançamento",
        ),
    ]
}

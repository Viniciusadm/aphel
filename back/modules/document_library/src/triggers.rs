use std::sync::Arc;

use aphel_contract_automation::application::AutomationTrigger;
use aphel_contract_automation::application::triggers::{TriggerCandidate, event_context};
use aphel_sdk::platform::application::shared::DomainEvent;

struct DocumentTrigger {
    event_type: &'static str,
    label: &'static str,
    description: &'static str,
}

impl AutomationTrigger for DocumentTrigger {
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
        event
            .record
            .iter()
            .map(|record| TriggerCandidate {
                record: record.clone(),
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
    Arc::new(DocumentTrigger {
        event_type,
        label,
        description,
    })
}

pub(crate) fn document_triggers() -> Vec<Arc<dyn AutomationTrigger>> {
    vec![
        trigger(
            "document.expiring",
            "Documento perto de vencer",
            "Quando um documento entra na antecedência de aviso do seu tipo",
        ),
        trigger(
            "document.expired",
            "Documento vencido",
            "Quando a validade de um documento passa",
        ),
        trigger(
            "document.missing",
            "Documento esperado faltando",
            "Quando um registro não tem um documento de um tipo esperado",
        ),
    ]
}

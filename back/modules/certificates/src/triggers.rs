use std::sync::Arc;

use aphel_contract_automation::application::AutomationTrigger;
use aphel_contract_automation::application::triggers::{TriggerCandidate, event_context};
use aphel_sdk::platform::application::shared::DomainEvent;

struct EsignTrigger {
    event_type: &'static str,
    label: &'static str,
    description: &'static str,
}

impl AutomationTrigger for EsignTrigger {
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
            .filter(|record| self.supports(record.record_type.as_str()))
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
    Arc::new(EsignTrigger {
        event_type,
        label,
        description,
    })
}

pub(crate) fn certificate_triggers() -> Vec<Arc<dyn AutomationTrigger>> {
    vec![
        trigger(
            "certificate.expiring",
            "Certificado digital perto de vencer",
            "Quando faltam 30, 15, 7 ou 1 dia para o certificado A1 do registro vencer",
        ),
        trigger(
            "certificate.expired",
            "Certificado digital vencido",
            "Quando o certificado A1 do registro vence",
        ),
        trigger(
            "certificate.replaced",
            "Certificado digital trocado",
            "Quando um novo certificado A1 substitui o do registro",
        ),
    ]
}

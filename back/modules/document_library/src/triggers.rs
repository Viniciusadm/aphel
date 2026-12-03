use std::sync::Arc;

use aphel_contract_automation::application::AutomationTrigger;
use aphel_contract_automation::application::triggers::{TriggerCandidate, event_context};
use aphel_sdk::platform::application::shared::{DomainEvent, RecordRef, RecordType};
use serde_json::Value;
use uuid::Uuid;

fn owner_of(payload: &Value) -> Option<RecordRef> {
    let record_type = RecordType::parse(payload.get("record_type")?.as_str()?.to_owned()).ok()?;
    let record_id = Uuid::parse_str(payload.get("record_id")?.as_str()?).ok()?;
    Some(RecordRef::new(record_type, record_id))
}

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
        let mut records: Vec<RecordRef> = event.record.iter().cloned().collect();
        if let Some(owner) = owner_of(&event.payload)
            && !records.contains(&owner)
        {
            records.push(owner);
        }
        records
            .into_iter()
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

use std::sync::Arc;

use aphel_contract_automation::application::AutomationTrigger;
use aphel_contract_automation::application::triggers::record_event_trigger;
use aphel_sdk::tickets::{TICKET, TICKET_CANCELED, TICKET_REOPENED, TICKET_RESOLVED};

fn is_ticket(record_type: &str) -> bool {
    record_type == TICKET
}

pub(crate) fn ticket_triggers() -> Vec<Arc<dyn AutomationTrigger>> {
    vec![
        record_event_trigger(
            TICKET_RESOLVED,
            "Chamado resolvido",
            "The ticket entered a done stage",
            is_ticket,
        ),
        record_event_trigger(
            TICKET_CANCELED,
            "Chamado cancelado",
            "The ticket entered a canceled stage",
            is_ticket,
        ),
        record_event_trigger(
            TICKET_REOPENED,
            "Chamado reaberto",
            "A done or canceled ticket went back to an open stage, by hand or because the customer wrote again",
            is_ticket,
        ),
    ]
}

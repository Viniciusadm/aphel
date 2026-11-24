use std::sync::Arc;

use crate::{CONVERSATION_LINKED, MESSAGE_RECEIVED, MESSAGE_SENT};
use aphel_contract_automation::application::AutomationTrigger;
use aphel_contract_automation::application::triggers::{is_automatable, record_event_trigger};

pub(crate) fn messaging_triggers() -> Vec<Arc<dyn AutomationTrigger>> {
    vec![
        record_event_trigger(
            MESSAGE_RECEIVED,
            "Mensagem recebida",
            "A message arrived (WhatsApp, e-mail or another channel) in a conversation linked to the record",
            is_automatable,
        ),
        record_event_trigger(
            MESSAGE_SENT,
            "Mensagem enviada",
            "Someone replied in a conversation linked to the record",
            is_automatable,
        ),
        record_event_trigger(
            CONVERSATION_LINKED,
            "Conversa vinculada",
            "A conversation was linked to the record, by hand or when a message opened the record",
            is_automatable,
        ),
    ]
}

mod channel;
mod graph;
mod webhook;

use std::sync::Arc;

use aphel_kernel::errors::AppError;
use aphel_kernel::modules::{AppBuilder, Manifest, Module};

pub struct WhatsappModule;

impl Module for WhatsappModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(channel::KEY, "WhatsApp", env!("CARGO_PKG_VERSION"))
            .description(
                "WhatsApp channel for the inbox through Meta's official Cloud API: messages, files, buttons, lists, approved templates and delivery status",
            )
            .requires_aphel("0.1.0")
            .depends_on("messaging", "*")
    }

    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contract(aphel_sdk::messaging::DESCRIPTOR);
        app.contribute::<dyn aphel_sdk::messaging::MessagingChannel>(Arc::new(
            channel::WhatsappChannel,
        ));
        Ok(())
    }
}

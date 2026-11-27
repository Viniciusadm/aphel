use serde_json::{Value, json};

use aphel_kernel::Ctx;
use aphel_sdk::customer_portal::PortalSection;

pub(crate) fn native(ctx: &Ctx<'_>) -> Vec<std::sync::Arc<dyn PortalSection>> {
    ctx.app().contributions::<dyn PortalSection>()
}

pub(crate) fn native_roles(ctx: &Ctx<'_>) -> Vec<Value> {
    native(ctx)
        .iter()
        .flat_map(|section| section.info().roles)
        .map(|role| json!({ "key": role.key, "label": role.label }))
        .collect()
}

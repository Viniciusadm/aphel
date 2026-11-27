use serde::Serialize;
use serde_json::Value;
use utoipa::ToSchema;

use aphel_kernel::Ctx;
use aphel_sdk::customer_portal::{ADMIN_ROLE, SECTION_POINT};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, ToSchema)]
pub(crate) struct PortalRole {
    #[schema(example = "admin")]
    pub(crate) key: String,
    #[schema(value_type = Object, example = json!({ "pt-BR": "Administrador", "en": "Administrator" }))]
    pub(crate) label: std::collections::BTreeMap<String, String>,
}

fn admin() -> PortalRole {
    PortalRole {
        key: ADMIN_ROLE.to_owned(),
        label: [
            ("pt-BR".to_owned(), "Administrador (vê tudo)".to_owned()),
            (
                "en".to_owned(),
                "Administrator (sees everything)".to_owned(),
            ),
        ]
        .into(),
    }
}

fn valid_key(key: &str) -> bool {
    !key.is_empty()
        && key.len() <= 64
        && key
            .chars()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_')
}

pub(crate) fn catalog(ctx: &Ctx<'_>) -> Vec<PortalRole> {
    let mut roles = vec![admin()];
    let declared = ctx
        .app()
        .runtime_contributions(SECTION_POINT)
        .into_iter()
        .flat_map(|contribution| {
            contribution
                .data
                .get("roles")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default()
        })
        .chain(crate::sections::native_roles(ctx));
    for role in declared {
        let Some(key) = role
            .get("key")
            .and_then(Value::as_str)
            .filter(|key| valid_key(key))
        else {
            continue;
        };
        if roles.iter().any(|known| known.key == key) {
            continue;
        }
        let label = role
            .get("label")
            .and_then(|label| serde_json::from_value(label.clone()).ok())
            .unwrap_or_else(|| [("pt-BR".to_owned(), key.to_owned())].into());
        roles.push(PortalRole {
            key: key.to_owned(),
            label,
        });
    }
    roles
}

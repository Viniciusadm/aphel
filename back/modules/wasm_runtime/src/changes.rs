use aphel_kernel::errors::AppError;
use aphel_sdk::platform::application::shared::ChangeFilter;
pub(crate) use aphel_sdk::platform::application::shared::ChangesPage;
use aphel_sdk::platform::database::Db;
use aphel_sdk::platform::domain::access::AccessScope;

use crate::manifest::PLUGIN_EVENT_PREFIX;
use crate::registry;

pub(crate) use aphel_sdk::platform::application::shared::CHANGES_MAX_PAGE as MAX_PAGE;

pub(crate) async fn filter(pool: &Db, plugin: &str) -> Result<ChangeFilter, AppError> {
    let snapshot = registry::current(pool).await?;
    let record_types = snapshot
        .plugin(plugin)
        .map(|plugin| plugin.manifest.entity_record_types())
        .unwrap_or_default();
    Ok(ChangeFilter {
        record_types,
        event_prefixes: vec![format!("{PLUGIN_EVENT_PREFIX}{plugin}.")],
        audience: None,
    })
}

pub(crate) async fn page(
    scope: &AccessScope,
    plugin: &str,
    since: u64,
    limit: u32,
) -> Result<ChangesPage, AppError> {
    let state = aphel_sdk::runtime()?;
    let pool = state.db()?;
    let registry = state.registry().await?;
    let filter = filter(&pool, plugin).await?;
    aphel_sdk::platform::infrastructure::events::change_page(
        &pool, &registry, scope, &filter, since, limit,
    )
    .await
}

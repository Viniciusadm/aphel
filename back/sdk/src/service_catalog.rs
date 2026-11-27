use std::sync::Arc;

use async_trait::async_trait;
use uuid::Uuid;

use aphel_kernel::database::Db;

use crate::{AppError, Ctx};

pub const KEY: &str = "service_catalog";
pub const SERVICE: &str = "service_catalog.service";
pub const READ: &str = "service_catalog.read";
pub const MANAGE: &str = "service_catalog.manage";
pub const EXECUTION_MANUAL: &str = "manual";
pub const EXECUTION_ASSISTED: &str = "assisted";
pub const EXECUTION_AUTONOMOUS: &str = "autonomous";

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CatalogService {
    pub id: Uuid,
    pub name: String,
    pub description: Option<String>,
    pub team_id: Option<Uuid>,
    pub default_priority: String,
    pub execution_mode: String,
    pub required_info: Vec<String>,
    pub ai_instructions: Option<String>,
    pub customer_requestable: bool,
    pub archived: bool,
}

#[async_trait]
pub trait ServiceCatalog: Send + Sync {
    async fn find(&self, pool: &Db, id: Uuid) -> Result<Option<CatalogService>, AppError>;
    async fn active(&self, pool: &Db) -> Result<Vec<CatalogService>, AppError>;
}

pub fn catalog(ctx: &Ctx<'_>) -> Option<Arc<dyn ServiceCatalog>> {
    ctx.services().get::<dyn ServiceCatalog>()
}

pub fn catalog_in(services: &aphel_kernel::modules::Services) -> Option<Arc<dyn ServiceCatalog>> {
    services.get::<dyn ServiceCatalog>()
}

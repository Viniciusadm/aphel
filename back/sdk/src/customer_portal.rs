pub const KEY: &str = "customer_portal";
pub const SECTION_POINT: &str = "customer_portal.section";
pub const SLOT_POINT: &str = "customer_portal.slot";
pub const ADMIN_ROLE: &str = "admin";
pub const ACCESS_OPERATION: &str = "customer_portal.access";

use std::collections::BTreeMap;

use serde::Serialize;
use serde_json::Value;

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct PortalRoleDeclaration {
    pub key: String,
    pub label: BTreeMap<String, String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct PortalSectionInfo {
    pub key: String,
    pub label: BTreeMap<String, String>,
    pub roles: Vec<PortalRoleDeclaration>,
    pub island: String,
    pub order: i32,
    pub icon: Option<String>,
}

#[derive(Debug, Clone)]
pub struct PortalCall {
    pub customer_id: String,
    pub person_id: uuid::Uuid,
    pub company_id: uuid::Uuid,
    pub role: String,
    pub method: String,
    pub path: String,
    pub query: BTreeMap<String, String>,
    pub body: Value,
    pub ip: Option<String>,
}

pub enum PortalReply {
    Json(Value),
    File {
        content_type: String,
        file_name: String,
        bytes: Vec<u8>,
    },
}

#[async_trait::async_trait]
pub trait PortalSection: Send + Sync {
    fn info(&self) -> PortalSectionInfo;
    async fn handle(
        &self,
        ctx: &crate::Ctx<'_>,
        call: PortalCall,
    ) -> Result<PortalReply, crate::AppError>;
}

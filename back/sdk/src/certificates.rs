pub const KEY: &str = "certificates";
pub const USE_PERMISSION: &str = "certificates.use";
pub const RECORD_IDENTITY_PREFIX: &str = "record:";

pub use aphel_kernel::domain::Secret;

#[async_trait::async_trait]
pub trait RecordIdentityProvider: Send + Sync {
    async fn client_identity(
        &self,
        ctx: &crate::Ctx<'_>,
        record_type: &str,
        record_id: uuid::Uuid,
        purpose: &str,
    ) -> Result<Secret, crate::AppError>;

    /// The record's certificate as a PKCS#12 file protected by a fresh random password,
    /// for handing it over to a service that keeps its own copy. Every export is audited.
    async fn export_pkcs12(
        &self,
        ctx: &crate::Ctx<'_>,
        record_type: &str,
        record_id: uuid::Uuid,
        purpose: &str,
    ) -> Result<(Vec<u8>, Secret), crate::AppError>;
}

pub fn parse_record_identity(name: &str) -> Option<(&str, uuid::Uuid)> {
    let rest = name.strip_prefix(RECORD_IDENTITY_PREFIX)?;
    let (record_type, record_id) = rest.rsplit_once(':')?;
    let record_id = uuid::Uuid::parse_str(record_id).ok()?;
    (!record_type.is_empty()).then_some((record_type, record_id))
}

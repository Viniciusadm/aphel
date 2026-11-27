use crate::{
    AppError, Ctx,
    shared::{RecordRef, RecordType},
};
pub use aphel_contract_documents::*;
use async_trait::async_trait;
use uuid::Uuid;
pub const KEY: &str = "documents";
pub trait DocumentRenderer: Send + Sync {
    fn render(&self, document: &Document) -> Result<Vec<u8>, AppError>;
}
#[async_trait]
pub trait DocumentSource: Send + Sync {
    fn record_type(&self) -> RecordType;
    async fn document(&self, ctx: &Ctx<'_>, id: Uuid) -> Result<DocumentFile, AppError>;
}
pub fn render_pdf(document: &Document) -> Result<Vec<u8>, AppError> {
    aphel_kernel::modules::app()
        .services()
        .require::<dyn DocumentRenderer>()?
        .render(document)
}
pub async fn resolve(ctx: &Ctx<'_>, record: &RecordRef) -> Result<DocumentFile, AppError> {
    let source = aphel_kernel::modules::app()
        .contributions::<dyn DocumentSource>()
        .into_iter()
        .find(|source| source.record_type() == record.record_type)
        .ok_or_else(|| {
            AppError::not_found_code(
                "document_source_unavailable",
                "the document source is unavailable",
            )
        })?;
    source.document(ctx, record.record_id).await
}

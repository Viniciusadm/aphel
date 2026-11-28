mod pdf;
use aphel_kernel::modules::{
    AppBuilder, Manifest, Module, OperationFuture, OperationSpec, builder::APHEL_VERSION,
    operation_input, operation_output,
};
use aphel_sdk::{
    AppError,
    documents::{Document, DocumentRenderer},
};
pub struct DocumentsModule;

const OP_RENDER: aphel_sdk::OperationKey<serde_json::Value, serde_json::Value> =
    aphel_sdk::operation!("documents.render");

fn render_operation<'a>(
    _ctx: &'a aphel_kernel::Ctx<'_>,
    input: serde_json::Value,
) -> OperationFuture<'a> {
    Box::pin(async move {
        use base64::Engine;
        let document: Document = operation_input(input)?;
        let content = pdf::render(&document)?;
        operation_output(serde_json::json!({
            "content_base64": base64::engine::general_purpose::STANDARD.encode(&content),
            "bytes": content.len(),
        }))
    })
}
pub const KEY: &str = "documents";
struct PdfRenderer;
impl DocumentRenderer for PdfRenderer {
    fn render(&self, document: &Document) -> Result<Vec<u8>, AppError> {
        pdf::render(document)
    }
}
impl Module for DocumentsModule {
    fn manifest(&self) -> Manifest {
        Manifest::new(KEY, "Documents", APHEL_VERSION)
            .description("Shared document rendering, layout and owner-authorized sources")
    }
    fn register(&self, app: &mut AppBuilder) -> Result<(), AppError> {
        app.contract(aphel_sdk::documents::DESCRIPTOR);
        app.provide::<dyn DocumentRenderer>(std::sync::Arc::new(PdfRenderer));
        app.operation(
            OP_RENDER,
            OperationSpec::read(
                "Render a document as an A4 PDF; nothing is stored: { header: { issuer, title, subtitle, page_label, page_of_label }, blocks: [{ type: heading, level, spans: [{ text, bold }] } | { type: paragraph, lines: [[span]] } | { type: list, items: [[span]] } | { type: field, label, value } | { type: gap } | { type: rule } | { type: page_break } | { type: table, table: { columns: [{ label, weight, right_aligned }], rows: [[text]], summary: [{ label, value, bold }], empty_message? } }] } -> { content_base64, bytes }",
            ),
            render_operation,
        );
        Ok(())
    }
}

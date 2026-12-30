package documents

import (
	"context"

	"aphel/contracts/documents"
	"aphel/module"
)

type rendered struct {
	Content []byte `json:"content_base64"`
	Bytes   int    `json:"bytes"`
}

var render = module.Operation[documents.Document, *rendered]{Key: "documents.render"}

var Module = module.Module{
	Key:         documents.Key,
	Name:        "Documents",
	Description: "Shared document rendering, layout and owner-authorized sources",
	Contracts:   []module.Contract{documents.Contract},
	Extensions: []any{
		renderer{},
		module.Handle(render, module.Spec{
			Description: "Render a document as an A4 PDF; nothing is stored: { header: { issuer, title, subtitle, page_label, page_of_label }, blocks: [{ type: heading, level, spans: [{ text, bold }] } | { type: paragraph, lines: [[span]] } | { type: list, items: [[span]] } | { type: field, label, value } | { type: gap } | { type: rule } | { type: page_break } | { type: table, table: { columns: [{ label, weight, right_aligned }], rows: [[text]], summary: [{ label, value, bold }], empty_message? } }] } -> { content_base64, bytes }",
			Effect:      module.Reads,
		}, func(ctx context.Context, document documents.Document) (*rendered, error) {
			content, err := renderer{}.Render(ctx, &document)
			return &rendered{content, len(content)}, err
		}),
	},
}

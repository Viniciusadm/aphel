package documents

import (
	"context"

	"aphel/change"
	"aphel/fault"
	"aphel/module"
)

const Key = "documents"

var Contract = module.Contract{Name: "documents", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "documents.source", Kind: module.ExtensionPointKey, Description: "Owner-authorized documents"},
	{Key: "documents.renderer", Kind: module.ExtensionPointKey, Description: "Document layout and output rendering"},
	{Key: "documents.signature_provider", Kind: module.ExtensionPointKey, Description: "Electronic signature providers contributed by plugins: send, cancel and signed_document, with notices back through esign.notice"},
}}

type Header struct {
	Issuer      string `json:"issuer"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	PageLabel   string `json:"page_label"`
	PageOfLabel string `json:"page_of_label"`
}

type Span struct {
	Text string `json:"text"`
	Bold bool   `json:"bold"`
}

type Column struct {
	Label        string  `json:"label"`
	Weight       float32 `json:"weight"`
	RightAligned bool    `json:"right_aligned"`
}

type Summary struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bold  bool   `json:"bold"`
}

type Table struct {
	Columns []Column   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Summary []Summary  `json:"summary"`
	Empty   *string    `json:"empty_message"`
}

type BlockKind string

const (
	Heading   BlockKind = "heading"
	Paragraph BlockKind = "paragraph"
	List      BlockKind = "list"
	Field     BlockKind = "field"
	Gap       BlockKind = "gap"
	TableKind BlockKind = "table"
	PageBreak BlockKind = "page_break"
	Rule      BlockKind = "rule"
)

func (BlockKind) Choices() []string {
	return []string{"heading", "paragraph", "list", "field", "gap", "table", "page_break", "rule"}
}

type Block struct {
	Kind  BlockKind `json:"type"`
	Level int       `json:"level,default"`
	Spans []Span    `json:"spans,default"`
	Lines [][]Span  `json:"lines,default"`
	Items [][]Span  `json:"items,default"`
	Label string    `json:"label,default"`
	Value string    `json:"value,default"`
	Table *Table    `json:"table"`
}

type Document struct {
	Header Header  `json:"header"`
	Blocks []Block `json:"blocks"`
}

type File struct {
	Name    string
	Type    string
	Content []byte
}

type Renderer interface {
	Render(ctx context.Context, document *Document) ([]byte, error)
}

type Source struct {
	Type string
	Load func(ctx context.Context, id string) (*File, error)
}

func Render(ctx context.Context, document *Document) ([]byte, error) {
	renderer, err := module.Require[Renderer](ctx, "document_renderer_unavailable", "document rendering is not enabled")
	if err != nil {
		return nil, err
	}
	return renderer.Render(ctx, document)
}

func Resolve(ctx context.Context, record change.Ref) (*File, error) {
	sources, err := module.Extensions[*Source](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		if source.Type == record.Type {
			return source.Load(ctx, record.ID)
		}
	}
	return nil, fault.New(fault.NotFound, "document_source_unavailable", "the document source is unavailable")
}

type Signer struct {
	Name  string `json:"name"`
	Email string `json:"email,default"`
}

type Envelope struct {
	ID         string   `json:"envelope_id"`
	DocumentID string   `json:"document_id"`
	SignerIDs  []string `json:"signer_ids"`
	Completed  bool     `json:"completed,default"`
	Signed     *string  `json:"signed_content_base64"`
}

type NoticeKind string

const (
	SignerSigned  NoticeKind = "signer_signed"
	SignerRefused NoticeKind = "signer_refused"
	Completed     NoticeKind = "completed"
	Cancelled     NoticeKind = "cancelled"
	Expired       NoticeKind = "expired"
)

func (NoticeKind) Choices() []string {
	return []string{"signer_signed", "signer_refused", "completed", "cancelled", "expired"}
}

type Notice struct {
	Event       string      `json:"event_name"`
	Kind        *NoticeKind `json:"kind"`
	References  []string    `json:"references"`
	SignerEmail *string     `json:"signer_email"`
}

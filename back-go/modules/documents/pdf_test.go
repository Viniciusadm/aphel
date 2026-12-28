package documents

import (
	"bytes"
	"strings"
	"testing"

	"aphel/contracts/documents"
)

func sample(blocks ...documents.Block) *documents.Document {
	return &documents.Document{Header: documents.Header{Issuer: "Aço & Cia", Title: "Proposta", Subtitle: "Nº 1", PageLabel: "Página", PageOfLabel: "de"}, Blocks: blocks}
}

func TestPagesBreakAndRepeatTheTableHeader(t *testing.T) {
	table := &documents.Table{Columns: []documents.Column{{Label: "Item", Weight: 3}, {Label: "Total", Weight: 1, RightAligned: true}}}
	for range 80 {
		table.Rows = append(table.Rows, []string{"Serviço mensal", "R$ 10,00"})
	}
	pages, err := layout(sample(documents.Block{Kind: documents.TableKind, Table: table}))
	if err != nil || len(pages) != 3 {
		t.Fatal(len(pages), err)
	}
	header := hexadecimal(encode("Item"))
	for index, page := range pages {
		if !strings.Contains(page, header) || !strings.Contains(page, hexadecimal(encode("de 3"))) {
			t.Errorf("page %d without its header or number", index+1)
		}
	}
	content := assemble(pages, "título", "Aphel")
	if !bytes.HasPrefix(content, []byte("%PDF-1.4")) || !bytes.HasSuffix(content, []byte("%%EOF\n")) {
		t.Error("not a complete file")
	}
}

func TestLongWordsAreSplit(t *testing.T) {
	lines := wrap(wordsOf([]documents.Span{{Text: strings.Repeat("a", 300)}}, bodySize), contentWidth, bodySize)
	if len(lines) != 4 {
		t.Error(len(lines))
	}
}

func TestInvalidLayouts(t *testing.T) {
	column := func(label string, weight float32) documents.Column {
		return documents.Column{Label: label, Weight: weight}
	}
	for name, block := range map[string]documents.Block{
		"no table":        {Kind: documents.TableKind},
		"narrow column":   {Kind: documents.TableKind, Table: &documents.Table{Columns: []documents.Column{column("a", 1), column("b", 100)}}},
		"negative weight": {Kind: documents.TableKind, Table: &documents.Table{Columns: []documents.Column{column("a", -1)}}},
		"uneven row":      {Kind: documents.TableKind, Table: &documents.Table{Columns: []documents.Column{column("a", 1)}, Rows: [][]string{{"1", "2"}}}},
		"long text":       {Kind: documents.Field, Value: strings.Repeat("a", longestText+1)},
	} {
		if _, err := layout(sample(block)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

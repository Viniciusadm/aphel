package documents

import (
	"math"

	"aphel/contracts/documents"
	"aphel/fault"
)

const (
	mostBlocks      = 10_000
	mostNodes       = 100_000
	mostLetters     = 1_000_000
	mostColumns     = 12
	longestLabel    = 4096
	longestText     = 100_000
	longestCell     = 16_000
	longestColumn   = 128
	narrowestColumn = 24
)

type tally struct {
	letters, nodes int
	refused        bool
}

func (t *tally) add(text string, longest int) {
	t.letters += len(text)
	t.refused = t.refused || len(text) > longest
}

func (t *tally) spans(spans []documents.Span) {
	t.nodes += len(spans)
	for _, span := range spans {
		t.add(span.Text, longestText)
	}
}

func (t *tally) table(table *documents.Table) {
	if table == nil || len(table.Columns) == 0 || len(table.Columns) > mostColumns {
		t.refused = true
		return
	}
	t.nodes += len(table.Columns) + len(table.Rows) + len(table.Summary)
	for index, column := range columnsOf(table) {
		declared := table.Columns[index]
		t.add(declared.Label, longestColumn)
		finite := !math.IsInf(float64(column.width), 0) && column.width == column.width && !math.IsInf(float64(declared.Weight), 0)
		if !finite || declared.Weight <= 0 || column.width < narrowestColumn || bold.measure(encode(declared.Label), tableSize) > column.width-2*cellPadding {
			t.refused = true
		}
	}
	if table.Empty != nil {
		t.add(*table.Empty, longestText)
	}
	for _, row := range table.Rows {
		t.nodes += len(row)
		t.refused = t.refused || len(row) != len(table.Columns)
		for _, cell := range row {
			t.add(cell, longestCell)
		}
	}
	for _, line := range table.Summary {
		t.add(line.Label, longestLabel)
		t.add(line.Value, longestLabel)
	}
}

func check(document *documents.Document) error {
	count := &tally{nodes: len(document.Blocks), refused: len(document.Blocks) > mostBlocks}
	header := &document.Header
	for _, text := range []string{header.Issuer, header.Title, header.Subtitle, header.PageLabel, header.PageOfLabel} {
		count.add(text, longestLabel)
	}
	for index := range document.Blocks {
		switch block := &document.Blocks[index]; block.Kind {
		case documents.Heading:
			count.spans(block.Spans)
		case documents.Paragraph, documents.List:
			lines := block.Lines
			if block.Kind == documents.List {
				lines = block.Items
			}
			count.nodes += len(lines)
			for _, line := range lines {
				count.spans(line)
			}
		case documents.Field:
			count.add(block.Label, longestLabel)
			count.add(block.Value, longestText)
		case documents.TableKind:
			count.table(block.Table)
		}
		if count.refused || count.letters > mostLetters || count.nodes > mostNodes {
			break
		}
	}
	if count.refused || count.letters > mostLetters || count.nodes > mostNodes {
		return fault.New(fault.Validation, "", "invalid or oversized document layout")
	}
	return nil
}

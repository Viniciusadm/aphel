package proposals

import (
	"context"

	"aphel/contracts/documents"
)

type span struct {
	Text     string  `json:"text"`
	Bold     bool    `json:"bold"`
	Variable *string `json:"variable"`
}

type tableRow struct {
	Name      string `json:"name"`
	Quantity  string `json:"quantity"`
	UnitPrice string `json:"unit_price"`
	Discount  string `json:"discount"`
	Total     string `json:"total"`
}

type offerTable struct {
	Currency  string     `json:"currency"`
	Available bool       `json:"available"`
	Rows      []tableRow `json:"rows"`
	Subtotal  string     `json:"subtotal"`
	Discount  string     `json:"discount_total"`
	Tax       string     `json:"tax_total"`
	Total     string     `json:"total"`
}

type rendered struct {
	Kind  documents.BlockKind `json:"type"`
	Level int                 `json:"level,omitzero"`
	Spans []span              `json:"spans,omitzero"`
	Lines [][]span            `json:"lines,omitzero"`
	Items [][]span            `json:"items,omitzero"`
	Table *offerTable         `json:"table,omitzero"`
}

func (f *facts) render(template *markup, known *catalog) []rendered {
	shown := make([]rendered, len(template.blocks))
	for index, part := range template.blocks {
		filled := make([][]span, len(part.lines))
		for place, line := range part.lines {
			filled[place] = f.fill(line, known)
		}
		shown[index] = rendered{Kind: part.kind, Level: part.level}
		switch part.kind {
		case documents.Heading:
			shown[index].Spans = filled[0]
		case documents.Paragraph:
			shown[index].Lines = filled
		case documents.List:
			shown[index].Items = filled
		case itemsTable:
			shown[index].Table = f.table()
		}
	}
	return shown
}

func (f *facts) fill(line []run, known *catalog) []span {
	spans := make([]span, len(line))
	for index := range line {
		piece := &line[index]
		spans[index] = span{Text: piece.text, Bold: piece.bold}
		if piece.variable != "" {
			spans[index].Text, spans[index].Variable = f.resolve(piece.variable, known), &piece.variable
		}
	}
	return spans
}

func (f *facts) table() *offerTable {
	currency := f.charged()
	source, available := f.offer, f.offer != nil
	if !available {
		source = &offer{subtotal: "0", discount: "0", total: "0"}
	}
	shown := &offerTable{
		Currency: currency, Available: available, Rows: make([]tableRow, len(source.rows)),
		Subtotal: f.money(source.subtotal, currency), Discount: f.money(source.discount, currency),
		Tax: f.money(source.taxes(), currency), Total: f.money(source.total, currency),
	}
	for index, row := range source.rows {
		name, discount := row.name, "—"
		if row.unit != "" {
			name += " (" + row.unit + ")"
		}
		switch row.discountKind {
		case "percent":
			discount = f.decimal(row.percent, 0, 2) + "%"
		case "amount":
			discount = f.money(row.discount, currency)
		}
		shown.Rows[index] = tableRow{name, f.number(row.quantity), f.money(row.unitPrice, currency), discount, f.money(row.total, currency)}
	}
	return shown
}

func printedSpans(spans []span) []documents.Span {
	printed := make([]documents.Span, len(spans))
	for index := range spans {
		printed[index] = documents.Span{Text: spans[index].Text, Bold: spans[index].Bold}
	}
	return printed
}

func printedLines(lines [][]span) [][]documents.Span {
	printed := make([][]documents.Span, len(lines))
	for index := range lines {
		printed[index] = printedSpans(lines[index])
	}
	return printed
}

func (f *facts) print(ctx context.Context, shown []rendered) ([]byte, error) {
	document := &documents.Document{
		Header: documents.Header{
			Issuer: f.issuer, Title: f.title + " " + numbered(f.serial), Subtitle: f.today.Format(f.date), PageLabel: f.page, PageOfLabel: f.pageOf,
		},
		Blocks: make([]documents.Block, len(shown)),
	}
	for index := range shown {
		part := &shown[index]
		document.Blocks[index] = documents.Block{Kind: part.Kind, Level: part.Level, Spans: printedSpans(part.Spans), Lines: printedLines(part.Lines), Items: printedLines(part.Items)}
		if part.Table != nil {
			document.Blocks[index].Kind, document.Blocks[index].Table = documents.TableKind, f.printedTable(part.Table)
		}
	}
	return documents.Render(ctx, document)
}

func (f *facts) printedTable(shown *offerTable) *documents.Table {
	table := &documents.Table{Empty: &f.noItems, Rows: make([][]string, len(shown.Rows))}
	if !shown.Available {
		table.Empty = &f.unavailable
	}
	labels := []string{f.item, f.quantity, f.unitPrice, f.discount, "Total"}
	for index, weight := range []float32{203.28, 44, 82, 68, 86} {
		table.Columns = append(table.Columns, documents.Column{Label: labels[index], Weight: weight, RightAligned: index > 0})
	}
	for index, row := range shown.Rows {
		table.Rows[index] = []string{row.Name, row.Quantity, row.UnitPrice, row.Discount, row.Total}
	}
	table.Summary = []documents.Summary{
		{Label: "Subtotal", Value: shown.Subtotal}, {Label: f.discounts, Value: shown.Discount},
		{Label: f.taxes, Value: shown.Tax}, {Label: "Total", Value: shown.Total, Bold: true},
	}
	return table
}

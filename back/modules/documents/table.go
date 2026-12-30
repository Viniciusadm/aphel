package documents

import (
	"math"

	"aphel/contracts/documents"
)

type span struct{ start, width float32 }

func columnsOf(table *documents.Table) []span {
	var total float32
	for _, column := range table.Columns {
		total += column.Weight
	}
	columns, start := make([]span, len(table.Columns)), margin
	for index, column := range table.Columns {
		width := contentWidth * (column.Weight / total)
		columns[index] = span{start, width}
		start += width
	}
	return columns
}

func (s span) place(right bool, measured float32) float32 {
	if right {
		return s.start + s.width - cellPadding - measured
	}
	return s.start + cellPadding
}

func (w *writer) tableHeader(table *documents.Table) {
	if w.failed {
		return
	}
	height := tableLeading + 2*cellPadding
	w.fill(margin, w.y-height, contentWidth, height, 0.93)
	baseline := w.y - cellPadding - tableSize
	for index, column := range columnsOf(table) {
		label := encode(table.Columns[index].Label)
		w.text(column.place(table.Columns[index].RightAligned, bold.measure(label, tableSize)), baseline, bold, tableSize, inked, label)
	}
	w.y -= height
	w.started = true
}

func (w *writer) table(table *documents.Table) {
	if w.failed {
		return
	}
	w.y -= 4
	w.ensure(tableLeading*4 + 4*cellPadding)
	w.tableHeader(table)
	if len(table.Rows) == 0 && table.Empty != nil {
		w.flow(margin+cellPadding, contentWidth-2*cellPadding, []documents.Span{{Text: *table.Empty}}, tableSize, tableLeading)
	}
	columns := columnsOf(table)
	for _, row := range table.Rows {
		if w.failed {
			break
		}
		w.row(table, columns, row)
	}
	w.y -= 6
	w.summary(table.Summary)
	w.y -= 8
	w.started = true
}

func (w *writer) row(table *documents.Table, columns []span, row []string) {
	cells, lines := make([][][]word, len(row)), 1
	for index, text := range row {
		cells[index] = wrap(wordsOf([]documents.Span{{Text: text}}, tableSize), columns[index].width-2*cellPadding, tableSize)
		lines = max(lines, len(cells[index]))
	}
	if w.ensure(min(float32(lines)*tableLeading+2*cellPadding, contentTop-contentBottom-tableLeading-2*cellPadding)) {
		w.tableHeader(table)
	}
	for offset := 0; offset < lines && !w.failed; {
		available := int(max(float32(math.Floor(float64((w.y-contentBottom-2*cellPadding)/tableLeading))), 0))
		if available == 0 {
			w.startPage()
			w.tableHeader(table)
			continue
		}
		count := min(lines-offset, available)
		for index, cell := range cells {
			shown := cell[min(offset, len(cell)):min(offset+count, len(cell))]
			w.cell(columns[index], shown, table.Columns[index].RightAligned)
		}
		w.y -= float32(count)*tableLeading + 2*cellPadding
		w.line(margin, w.y, pageWidth-margin, 0.85, 0.5)
		if offset += count; offset < lines {
			w.startPage()
			w.tableHeader(table)
		}
	}
}

func (w *writer) cell(column span, lines [][]word, right bool) {
	for index, line := range lines {
		var measured float32
		for _, one := range line {
			measured += one.width
		}
		measured += regular.advance(' ', tableSize) * float32(max(len(line)-1, 0))
		w.words(column.place(right, measured), w.y-cellPadding-tableSize-float32(index)*tableLeading, line, tableSize)
	}
}

func (w *writer) summary(lines []documents.Summary) {
	right := pageWidth - margin - cellPadding
	for _, line := range lines {
		w.ensure(18)
		size, chosen := tableSize, font(line.Bold)
		if line.Bold {
			size = 11
		}
		value, label := encode(line.Value), encode(line.Label)
		w.text(right-chosen.measure(value, size), w.y-size, chosen, size, inked, value)
		w.text(right-120-chosen.measure(label, size), w.y-size, chosen, size, muted, label)
		w.y -= size + 6
	}
}

package imports

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"aphel/contracts/imports"
	"aphel/fault"
	"aphel/sheet"
	"aphel/text"
)

const (
	mostRows     = 50_000
	mostColumns  = 200
	longestCell  = 10_000
	previewRows  = 20
	sampledLines = 50

	csvType  = "text/csv"
	xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	xlsType  = "application/vnd.ms-excel"

	codeEmpty              = "empty_import"
	codeTooManyRows        = "too_many_rows"
	codeTooManyColumns     = "too_many_columns"
	codeInvalidSpreadsheet = "invalid_spreadsheet"
)

var (
	byteOrder = []byte("\xEF\xBB\xBF")
	zipped    = []byte("PK\x03\x04")
	compound  = []byte("\xD0\xCF\x11\xE0")
)

type csvReader struct {
	text      string
	delimiter byte
	at, line  int
}

func (r *csvReader) consumed() byte {
	letter := r.text[r.at]
	if r.at++; letter == '\n' {
		r.line++
	}
	return letter
}

func (r *csvReader) next() (cells []string, line int, more bool) {
	line = r.line
	for r.at < len(r.text) && (r.text[r.at] == '\r' || r.text[r.at] == '\n') {
		r.consumed()
	}
	if r.at >= len(r.text) {
		return nil, 0, false
	}
	for {
		cell, last := r.cell()
		if cells = append(cells, cell); last {
			return cells, line, true
		}
	}
}

func (r *csvReader) cell() (cell string, last bool) {
	var kept strings.Builder
	quoted := r.at < len(r.text) && r.text[r.at] == '"'
	if quoted {
		r.consumed()
	}
	for r.at < len(r.text) {
		letter := r.consumed()
		switch {
		case quoted && letter == '"' && r.at < len(r.text) && r.text[r.at] == '"':
			kept.WriteByte(r.consumed())
		case quoted && letter == '"':
			quoted = false
		case quoted:
			kept.WriteByte(letter)
		case letter == r.delimiter:
			return kept.String(), false
		case letter == '\r' || letter == '\n':
			return kept.String(), true
		default:
			kept.WriteByte(letter)
		}
	}
	return kept.String(), true
}

func decoded(content []byte) (string, imports.Encoding) {
	content = bytes.TrimPrefix(content, byteOrder)
	if utf8.Valid(content) {
		return string(content), imports.UTF8
	}
	converted, err := charmap.Windows1252.NewDecoder().Bytes(content)
	if err != nil {
		return strings.ToValidUTF8(string(content), "\uFFFD"), imports.Windows1252
	}
	return string(converted), imports.Windows1252
}

func delimiterOf(written string) byte {
	var sample []string
	for line := range strings.Lines(written) {
		if strings.TrimSpace(line) != "" {
			if sample = append(sample, strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")); len(sample) == sampledLines {
				break
			}
		}
	}
	best, highest := byte(','), 0
	for _, candidate := range []byte(",;\t|") {
		if score := scoreOf(strings.Join(sample, "\n"), candidate); score > highest {
			best, highest = candidate, score
		}
	}
	return best
}

func scoreOf(sample string, delimiter byte) int {
	reader := &csvReader{text: sample, delimiter: delimiter}
	first, consistent, total := 0, 0, 0
	for cells, _, more := reader.next(); more; cells, _, more = reader.next() {
		if total++; total == 1 {
			first = len(cells)
		}
		if len(cells) == first {
			consistent++
		}
	}
	if first < 2 {
		return 0
	}
	return consistent * 1000 / total * first
}

func typeOf(content []byte) string {
	switch {
	case bytes.HasPrefix(content, zipped):
		return xlsxType
	case bytes.HasPrefix(content, compound):
		return xlsType
	}
	return csvType
}

func parse(content []byte) (*imports.Source, error) {
	source := &imports.Source{Encoding: imports.UTF8, Delimiter: ','}
	if typeOf(content) != csvType {
		rows, err := sheet.Read(content)
		if typeOf(content) == xlsType {
			err = errors.New("old .xls workbooks cannot be read; save the file as .xlsx or .csv")
		}
		if err != nil {
			return nil, fault.New(fault.Validation, codeInvalidSpreadsheet, "the file is not a valid spreadsheet: "+err.Error())
		}
		for _, row := range rows {
			if err := collect(source, row.Number, row.Cells); err != nil {
				return nil, err
			}
		}
		return complete(source)
	}
	written, encoding := decoded(content)
	source.Encoding, source.Delimiter = encoding, delimiterOf(written)
	reader := &csvReader{text: written, delimiter: source.Delimiter, line: 1}
	for cells, line, more := reader.next(); more; cells, line, more = reader.next() {
		if err := collect(source, line, cells); err != nil {
			return nil, err
		}
	}
	return complete(source)
}

func clean(cell string) string { return text.Cut(sheet.Restore(strings.TrimSpace(cell)), longestCell) }

func collect(source *imports.Source, line int, cells []string) error {
	filled := 0
	for index, cell := range cells {
		if cells[index] = clean(cell); cells[index] != "" {
			filled = index + 1
		}
	}
	switch {
	case filled == 0:
		return nil
	case source.Headers == nil && len(cells) > mostColumns:
		return fault.Newf(fault.Validation, codeTooManyColumns, "the file has more than %d columns", mostColumns)
	case source.Headers == nil:
		source.Headers = slices.Clone(cells[:filled])
		for index, header := range source.Headers {
			if header == "" {
				source.Headers[index] = fmt.Sprintf("Coluna %d", index+1)
			}
		}
		return nil
	case len(source.Rows) == mostRows:
		return fault.Newf(fault.Validation, codeTooManyRows, "the file has more than %d rows", mostRows)
	}
	source.Rows = append(source.Rows, imports.Row{Index: line, Cells: cells})
	return nil
}

func complete(source *imports.Source) (*imports.Source, error) {
	if len(source.Headers) == 0 || len(source.Rows) == 0 {
		return nil, fault.New(fault.Validation, codeEmpty, "the file must have a header line and at least one data row")
	}
	return source, nil
}

package sheet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	largestPart = 256 << 20
	mostColumns = 16_384
	cellDay     = "2006-01-02"
	cellMoment  = "2006-01-02 15:04:05"
)

var (
	usualEpoch  = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	errNoSheets = errors.New("the workbook has no sheets")
)

type Row struct {
	Number int
	Cells  []string
}

type placed struct {
	row, column int
	text        string
}

type book struct {
	parts   map[string]*zip.File
	strings []string
	dates   []bool
	epoch   time.Time
}

func Read(content []byte) ([]Row, error) {
	if bytes.HasPrefix(content, compoundMark) {
		return readOld(content)
	}
	packed, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, errors.New("Cannot detect file format")
	}
	b := &book{parts: map[string]*zip.File{}, epoch: usualEpoch}
	for _, part := range packed.File {
		b.parts[strings.TrimPrefix(part.Name, "/")] = part
	}
	if b.parts["content.xml"] != nil {
		return b.document()
	}
	return b.workbook()
}

func (b *book) decode(name string, target any) error {
	part := b.parts[name]
	if part == nil {
		return fmt.Errorf("the workbook has no %s", name)
	}
	opened, err := part.Open()
	if err != nil {
		return err
	}
	defer opened.Close()
	return xml.NewDecoder(io.LimitReader(opened, largestPart)).Decode(target)
}

type writtenText struct {
	Space string `xml:"http://www.w3.org/XML/1998/namespace space,attr"`
	Text  string `xml:",chardata"`
}

func (w *writtenText) kept() string {
	if w.Space == "preserve" {
		return w.Text
	}
	return strings.TrimSpace(w.Text)
}

type richText struct {
	Text writtenText `xml:"t"`
	Runs []struct {
		Text writtenText `xml:"t"`
	} `xml:"r"`
}

func (r *richText) whole() string {
	text := r.Text.kept()
	for index := range r.Runs {
		text += r.Runs[index].Text.kept()
	}
	return text
}

type xlsxCell struct {
	Place  string    `xml:"r,attr"`
	Type   string    `xml:"t,attr"`
	Style  int       `xml:"s,attr"`
	Value  *string   `xml:"v"`
	Inline *richText `xml:"is"`
}

func (b *book) workbook() ([]Row, error) {
	var known struct {
		Settings struct {
			From1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := b.decode("xl/workbook.xml", &known); err != nil {
		return nil, err
	}
	if len(known.Sheets) == 0 {
		return nil, errNoSheets
	}
	if known.Settings.From1904 == "1" || known.Settings.From1904 == "true" {
		b.epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	var links struct {
		Known []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := b.decode("xl/_rels/workbook.xml.rels", &links); err != nil {
		return nil, err
	}
	name := ""
	for _, link := range links.Known {
		if link.ID == known.Sheets[0].ID {
			if name = path.Join("xl", link.Target); strings.HasPrefix(link.Target, "/") {
				name = link.Target[1:]
			}
		}
	}
	if err := b.shared(); err != nil {
		return nil, err
	}
	if err := b.styles(); err != nil {
		return nil, err
	}
	var written struct {
		Rows []struct {
			Number int        `xml:"r,attr"`
			Cells  []xlsxCell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := b.decode(name, &written); err != nil {
		return nil, err
	}
	var found []placed
	row := 0
	for _, line := range written.Rows {
		if row++; line.Number > 0 {
			row = line.Number
		}
		column := -1
		for index := range line.Cells {
			cell := &line.Cells[index]
			if column++; cell.Place != "" {
				column = columnOf(cell.Place)
			}
			text, filled, err := b.text(cell)
			if err != nil {
				return nil, err
			}
			if filled && column < mostColumns {
				found = append(found, placed{row, column, text})
			}
		}
	}
	return rowsOf(found), nil
}

func columnOf(place string) int {
	column := 0
	for _, letter := range place {
		if letter < 'A' || letter > 'Z' {
			break
		}
		column = column*26 + int(letter-'A') + 1
	}
	return column - 1
}

func (b *book) shared() error {
	if b.parts["xl/sharedStrings.xml"] == nil {
		return nil
	}
	var known struct {
		Items []richText `xml:"si"`
	}
	if err := b.decode("xl/sharedStrings.xml", &known); err != nil {
		return err
	}
	for index := range known.Items {
		b.strings = append(b.strings, known.Items[index].whole())
	}
	return nil
}

func (b *book) styles() error {
	if b.parts["xl/styles.xml"] == nil {
		return nil
	}
	var known struct {
		Formats []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Styles []struct {
			Format int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	if err := b.decode("xl/styles.xml", &known); err != nil {
		return err
	}
	own := map[int]bool{}
	for _, format := range known.Formats {
		own[format.ID] = datedFormat(format.Code)
	}
	for _, style := range known.Styles {
		dated, declared := own[style.Format]
		b.dates = append(b.dates, dated || !declared && (style.Format >= 14 && style.Format <= 22 || style.Format == 45 || style.Format == 47))
	}
	return nil
}

func datedFormat(code string) bool {
	quoted, bracketed := false, false
	for index := 0; index < len(code); index++ {
		switch letter := code[index]; {
		case quoted:
			quoted = letter != '"'
		case bracketed:
			bracketed = letter != ']'
		case letter == '"':
			quoted = true
		case letter == '[':
			bracketed = true
		case letter == '\\' || letter == '_':
			index++
		case letter == ';':
			return false
		case strings.IndexByte("dDmMhHyYsS", letter) >= 0:
			return true
		}
	}
	return false
}

func (b *book) text(cell *xlsxCell) (text string, filled bool, err error) {
	if cell.Type == "inlineStr" && cell.Inline != nil {
		return cell.Inline.whole(), true, nil
	}
	if cell.Value == nil {
		return "", false, nil
	}
	value := *cell.Value
	switch cell.Type {
	case "s":
		position, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || position < 0 || position >= len(b.strings) {
			return "", false, errors.New("a cell points to an unknown text")
		}
		return b.strings[position], true, nil
	case "str", "d":
		return value, true, nil
	case "b":
		return strconv.FormatBool(value != "0"), true, nil
	case "e":
		return "", true, nil
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return value, value != "", nil
	}
	if cell.Style < len(b.dates) && b.dates[cell.Style] {
		return b.moment(number), true, nil
	}
	return shown(number), true, nil
}

func (b *book) moment(serial float64) string {
	days := math.Floor(serial)
	at := b.epoch.AddDate(0, 0, int(days)).Add(time.Duration(math.Round((serial-days)*86_400_000)) * time.Millisecond)
	if at.Equal(at.Truncate(24 * time.Hour)) {
		return at.Format(cellDay)
	}
	return at.Format(cellMoment)
}

func rowsOf(found []placed) []Row {
	if len(found) == 0 {
		return nil
	}
	left, right := found[0].column, found[0].column
	for _, cell := range found {
		left, right = min(left, cell.column), max(right, cell.column)
	}
	slices.SortStableFunc(found, func(a, b placed) int { return a.row - b.row })
	var rows []Row
	for _, cell := range found {
		if len(rows) == 0 || rows[len(rows)-1].Number != cell.row {
			rows = append(rows, Row{Number: cell.row, Cells: make([]string, right-left+1)})
		}
		rows[len(rows)-1].Cells[cell.column-left] = cell.text
	}
	return rows
}

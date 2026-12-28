package sheet

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"io"
	"strconv"

	"aphel/fault"
	"aphel/text"
)

const (
	longestCell = 32_767
	mostRows    = 1_048_575
	declaration = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	mainSpace   = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"`
	relations   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packaged    = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	content     = "application/vnd.openxmlformats-officedocument.spreadsheetml."
)

var parts = [][2]string{
	{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="` + content + `sheet.main+xml"/>` +
		`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="` + content + `worksheet+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="` + content + `styles+xml"/></Types>`},
	{"_rels/.rels", packaged + `<Relationship Id="rId1" Type="` + relations + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", `<workbook ` + mainSpace + ` xmlns:r="` + relations + `"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", packaged + `<Relationship Id="rId1" Type="` + relations + `/worksheet" Target="worksheets/sheet1.xml"/>` +
		`<Relationship Id="rId2" Type="` + relations + `/styles" Target="styles.xml"/></Relationships>`},
	{"xl/styles.xml", `<styleSheet ` + mainSpace + `><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
		`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		`<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs></styleSheet>`},
}

func XLSX(headers []string, rows [][]Cell) ([]byte, error) {
	if len(rows) > mostRows {
		return nil, fault.Newf(fault.Validation, "", "XLSX files hold at most %d rows", mostRows)
	}
	var packed bytes.Buffer
	archive := zip.NewWriter(&packed)
	for _, part := range parts {
		target, err := archive.Create(part[0])
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(target, declaration+part[1]); err != nil {
			return nil, err
		}
	}
	target, err := archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	if err := worksheet(target, headers, rows); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return packed.Bytes(), nil
}

func worksheet(target io.Writer, headers []string, rows [][]Cell) error {
	w := bufio.NewWriter(target)
	w.WriteString(declaration + `<worksheet ` + mainSpace + `><sheetViews><sheetView workbookViewId="0">` +
		`<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetData>`)
	titles := make([]Cell, len(headers))
	for index, header := range headers {
		titles[index] = header
	}
	writeRow(w, 1, titles, ` s="1"`)
	for index, row := range rows {
		writeRow(w, index+2, row, "")
	}
	w.WriteString(`</sheetData></worksheet>`)
	return w.Flush()
}

func writeRow(w *bufio.Writer, number int, cells []Cell, style string) {
	line := strconv.Itoa(number)
	w.WriteString(`<row r="` + line + `">`)
	for index, cell := range cells {
		opening := `<c r="` + columnName(index) + line + `"` + style
		switch cell := cell.(type) {
		case float64:
			w.WriteString(opening + `><v>` + strconv.FormatFloat(cell, 'g', -1, 64) + `</v></c>`)
		case string:
			w.WriteString(opening + ` t="inlineStr"><is><t xml:space="preserve">`)
			_ = xml.EscapeText(w, []byte(text.Cut(neutral(cell), longestCell)))
			w.WriteString(`</t></is></c>`)
		}
	}
	w.WriteString(`</row>`)
}

func columnName(index int) string {
	name := ""
	for index++; index > 0; index = (index - 1) / 26 {
		name = string(rune('A'+(index-1)%26)) + name
	}
	return name
}

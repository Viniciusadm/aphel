package sheet

import (
	"errors"
	"strconv"
	"strings"
)

type documentCell struct {
	Repeated  int      `xml:"number-columns-repeated,attr"`
	Kind      string   `xml:"value-type,attr"`
	Value     string   `xml:"value,attr"`
	Date      string   `xml:"date-value,attr"`
	Time      string   `xml:"time-value,attr"`
	Boolean   string   `xml:"boolean-value,attr"`
	Paragraph []markup `xml:"p"`
}

type markup struct {
	Text string `xml:",innerxml"`
}

func (b *book) document() ([]Row, error) {
	var written struct {
		Tables []struct {
			Rows []struct {
				Repeated int            `xml:"number-rows-repeated,attr"`
				Cells    []documentCell `xml:"table-cell"`
			} `xml:"table-row"`
		} `xml:"body>spreadsheet>table"`
	}
	if err := b.decode("content.xml", &written); err != nil {
		return nil, err
	}
	if len(written.Tables) == 0 {
		return nil, errors.New("the workbook has no sheets")
	}
	var found []placed
	number := 1
	for _, line := range written.Tables[0].Rows {
		times := max(line.Repeated, 1)
		var filled []placed
		column := 0
		for index := range line.Cells {
			cell := &line.Cells[index]
			width := max(cell.Repeated, 1)
			if text, known := cell.text(); known {
				for offset := range min(width, mostColumns-min(column, mostColumns)) {
					filled = append(filled, placed{0, column + offset, text})
				}
			}
			column += width
		}
		if len(filled) > 0 {
			for offset := range times {
				for _, cell := range filled {
					cell.row = number + offset
					found = append(found, cell)
				}
			}
		}
		number += times
	}
	return rowsOf(found), nil
}

func (c *documentCell) text() (string, bool) {
	switch c.Kind {
	case "":
		return "", false
	case "float", "percentage", "currency":
		if number, err := strconv.ParseFloat(c.Value, 64); err == nil {
			return shown(number), true
		}
		return c.Value, true
	case "boolean":
		return c.Boolean, true
	case "date":
		return c.Date, true
	case "time":
		return c.Time, true
	}
	lines := make([]string, len(c.Paragraph))
	for index, paragraph := range c.Paragraph {
		lines[index] = plainText(paragraph.Text)
	}
	return strings.Join(lines, "\n"), true
}

func plainText(written string) string {
	var plain strings.Builder
	for written != "" {
		text, rest, tagged := strings.Cut(written, "<")
		plain.WriteString(text)
		if !tagged {
			break
		}
		tag, after, _ := strings.Cut(rest, ">")
		if strings.HasPrefix(tag, "text:s") && !strings.HasPrefix(tag, "text:span") {
			plain.WriteByte(' ')
		}
		written = after
	}
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&#39;", "'", "&amp;", "&").Replace(plain.String())
}

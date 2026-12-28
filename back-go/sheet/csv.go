package sheet

import (
	"bytes"
	"strings"
)

const byteOrderMark = "\ufeff"

func CSV(headers []string, rows [][]Cell, delimiter byte) []byte {
	var content bytes.Buffer
	content.WriteString(byteOrderMark)
	special := string(delimiter) + "\"\r\n"
	line := func(size int, at func(index int) string) {
		for index := range size {
			if index > 0 {
				content.WriteByte(delimiter)
			}
			written := at(index)
			if strings.ContainsAny(written, special) || size == 1 && written == "" {
				written = `"` + strings.ReplaceAll(written, `"`, `""`) + `"`
			}
			content.WriteString(written)
		}
		content.WriteByte('\n')
	}
	line(len(headers), func(index int) string { return neutral(headers[index]) })
	for _, row := range rows {
		line(len(row), func(index int) string { return textOf(row[index]) })
	}
	return content.Bytes()
}

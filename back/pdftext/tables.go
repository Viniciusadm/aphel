package pdftext

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

const plainEncoding = "PDFDocEncoding"

type (
	encoding [256]uint16
	metric   struct {
		code  int
		width float64
		glyph uint16
	}
)

var (
	//go:embed tables/glyphs.txt
	glyphsFile string
	//go:embed tables/encodings.txt
	encodingsFile string
	//go:embed tables/widths.txt
	widthsFile string
	//go:embed tables/names.txt
	namesFile string

	glyphs = sync.OnceValue(func() map[string]uint16 {
		known := map[string]uint16{}
		for line := range strings.Lines(glyphsFile) {
			glyph, code, _ := strings.Cut(strings.TrimSpace(line), " ")
			known[glyph] = hexadecimal(code)
		}
		return known
	})
	encodings = sync.OnceValue(func() map[string]encoding {
		known := map[string]encoding{}
		for line := range strings.Lines(encodingsFile) {
			parts := strings.Fields(line)
			var table encoding
			for index, code := range parts[1:] {
				table[index] = hexadecimal(code)
			}
			known[parts[0]] = table
		}
		return known
	})
	metrics = sync.OnceValue(func() map[string][]metric {
		known := map[string][]metric{}
		for line := range strings.Lines(widthsFile) {
			parts := strings.Fields(line)
			measured := make([]metric, len(parts)-1)
			for index, written := range parts[1:] {
				values := strings.Split(written, ":")
				measured[index].code, _ = strconv.Atoi(values[0])
				measured[index].width, _ = strconv.ParseFloat(values[1], 64)
				measured[index].glyph = hexadecimal(values[2])
			}
			known[parts[0]] = measured
		}
		return known
	})
)

func glyphOf(name string) (code uint16, known bool) {
	if code, known = glyphs()[name]; known {
		return code, true
	}
	if written, found := strings.CutPrefix(name, "uni"); found && len(written) == 4 {
		value, err := strconv.ParseUint(written, 16, 16)
		return uint16(value), err == nil
	}
	return 0, false
}

func hexadecimal(written string) uint16 {
	code, _ := strconv.ParseUint(written, 16, 16)
	return uint16(code)
}

func decoded(code uint16) string {
	if code >= 0xd800 && code <= 0xdfff {
		return ""
	}
	return string(rune(code))
}

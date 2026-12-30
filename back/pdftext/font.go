package pdftext

import (
	"regexp"
	"strconv"
	"unicode/utf16"

	"github.com/ledongthuc/pdf"
)

const usualWidth = 1000

type font struct {
	composite bool
	widths    map[int]float64
	missing   float64
	unicode   map[int]string
	encoding  *encoding
}

func fontOf(dictionary pdf.Value) *font {
	made := &font{widths: map[int]float64{}, unicode: unicodeMap(dictionary.Key("ToUnicode"))}
	if dictionary.Key("Subtype").Name() == "Type0" {
		made.composite = true
		made.measureGlyphs(dictionary.Key("DescendantFonts").Index(0))
		return made
	}
	made.encoding = encodingOf(dictionary)
	made.fillFrom(dictionary)
	made.missing = dictionary.Key("MissingWidth").Float64()
	if widths := dictionary.Key("Widths"); widths.Len() > 0 {
		first := int(dictionary.Key("FirstChar").Int64())
		for index := range widths.Len() {
			made.widths[first+index] = widths.Index(index).Float64()
		}
		return made
	}
	made.measureCore(metrics()[dictionary.Key("BaseFont").Name()])
	return made
}

func (f *font) measureGlyphs(descendant pdf.Value) {
	f.missing = usualWidth
	if usual := descendant.Key("DW"); !usual.IsNull() {
		f.missing = usual.Float64()
	}
	widths := descendant.Key("W")
	for index := 0; index+1 < widths.Len(); {
		listed := widths.Index(index + 1)
		if listed.Kind() != pdf.Array {
			index += 3
			continue
		}
		first := int(widths.Index(index).Int64())
		for place := range listed.Len() {
			f.widths[first+place] = listed.Index(place).Float64()
		}
		index += 2
	}
}

func (f *font) measureCore(known []metric) {
	if f.encoding != nil {
		for _, measured := range known {
			for code, glyph := range f.encoding {
				if glyph == measured.glyph {
					f.widths[code] = measured.width
				}
			}
		}
		return
	}
	if len(known) == 0 {
		return
	}
	f.encoding = &encoding{}
	for _, measured := range known {
		if measured.code >= 0 {
			f.encoding[measured.code] = measured.glyph
			f.widths[measured.code] = measured.width
		}
	}
}

func encodingOf(dictionary pdf.Value) *encoding {
	written := dictionary.Key("Encoding")
	switch written.Kind() {
	case pdf.Name:
		return named(written.Name())
	case pdf.Dict:
		table := named(written.Key("BaseEncoding").Name())
		if own := embedded(dictionary); own != nil && written.Key("BaseEncoding").Kind() != pdf.Name {
			table = own
		}
		differences(written.Key("Differences"), func(code int, glyph string) {
			if known, found := glyphOf(glyph); found && code >= 0 && code < len(table) {
				table[code] = known
			}
		})
		return table
	}
	if dictionary.Key("Subtype").Name() == "TrueType" {
		return named("WinAnsiEncoding")
	}
	return embedded(dictionary)
}

func embedded(dictionary pdf.Value) *encoding {
	descriptor := dictionary.Key("FontDescriptor")
	if program := descriptor.Key("FontFile"); program.Kind() == pdf.Stream {
		return assignedIn(program)
	}
	program := descriptor.Key("FontFile3")
	if program.Key("Subtype").Name() != "Type1C" {
		return nil
	}
	codes := compactCodes(contentOf(program))
	if codes == nil {
		return nil
	}
	table := encodings()[plainEncoding]
	for code, glyph := range codes {
		if known, found := glyphOf(glyph); found {
			table[code] = known
		}
	}
	return &table
}

func named(written string) *encoding {
	table, known := encodings()[written]
	if !known {
		table = encodings()[plainEncoding]
	}
	return &table
}

func differences(written pdf.Value, change func(code int, glyph string)) {
	code := 0
	for index := range written.Len() {
		switch item := written.Index(index); item.Kind() {
		case pdf.Integer:
			code = int(item.Int64())
		case pdf.Name:
			change(code, item.Name())
			code++
		}
	}
}

func (f *font) fillFrom(dictionary pdf.Value) {
	if f.unicode == nil {
		return
	}
	differences(dictionary.Key("Encoding").Key("Differences"), func(code int, glyph string) {
		if known, found := glyphOf(glyph); found && f.unicode[code] == "" {
			f.unicode[code] = decoded(known)
		}
	})
}

var assigned = regexp.MustCompile(`dup\s+(\d{1,3})\s*/(\S+)\s+put`)

func assignedIn(program pdf.Value) *encoding {
	table := encodings()[plainEncoding]
	content := contentOf(program)
	content = content[:min(len(content), int(max(0, program.Key("Length1").Int64())))]
	for _, found := range assigned.FindAllSubmatch(content, -1) {
		code, _ := strconv.Atoi(string(found[1]))
		if known, exists := glyphOf(string(found[2])); exists && code < len(table) {
			table[code] = known
		}
	}
	return &table
}

func (f *font) codes(written string, show func(code int, single bool)) {
	if !f.composite {
		for index := range len(written) {
			show(int(written[index]), true)
		}
		return
	}
	for index := 0; index+1 < len(written); index += 2 {
		show(int(written[index])<<8|int(written[index+1]), false)
	}
}

func (f *font) width(code int) float64 {
	if width, known := f.widths[code]; known {
		return width
	}
	return f.missing
}

func (f *font) decode(code int) string {
	if text, known := f.unicode[code]; known || f.composite {
		return text
	}
	if f.encoding == nil {
		return decoded(encodings()[plainEncoding][code])
	}
	return decoded(f.encoding[code])
}

func unicodeMap(stream pdf.Value) map[int]string {
	if stream.Kind() != pdf.Stream {
		return nil
	}
	content := contentOf(stream)
	if content == nil {
		return nil
	}
	known := map[int]string{}
	operations(content, func(operator string, operands []any) {
		switch operator {
		case "endbfchar":
			for index := 0; index+1 < len(operands); index += 2 {
				from, _ := operands[index].(literal)
				to, _ := operands[index+1].(literal)
				known[number(from)] = utf16Text(to)
			}
		case "endbfrange":
			for index := 0; index+2 < len(operands); index += 3 {
				from, _ := operands[index].(literal)
				until, _ := operands[index+1].(literal)
				mapRange(known, number(from), number(until), operands[index+2])
			}
		}
	})
	return known
}

func mapRange(known map[int]string, from, until int, target any) {
	switch target := target.(type) {
	case []any:
		for index, item := range target {
			if text, valid := item.(literal); valid && from+index <= until {
				known[from+index] = utf16Text(text)
			}
		}
	case literal:
		if len(target) == 0 {
			return
		}
		for code := from; code <= min(until, from+0xffff); code++ {
			letters := []byte(target)
			carried := int(letters[len(letters)-1]) + code - from
			for place := len(letters) - 1; place >= 0; place-- {
				letters[place] = byte(carried)
				if carried >>= 8; place > 0 {
					carried += int(letters[place-1])
				}
			}
			known[code] = utf16Text(literal(letters))
		}
	}
}

func number(written literal) int {
	code := 0
	for index := range min(len(written), 4) {
		code = code<<8 | int(written[index])
	}
	return code
}

func utf16Text(written literal) string {
	units := make([]uint16, len(written)/2)
	for index := range units {
		units[index] = uint16(written[index*2])<<8 | uint16(written[index*2+1])
	}
	if len(units) == 1 {
		return decoded(units[0])
	}
	return string(utf16.Decode(units))
}

package sheet

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

const (
	recordFormula    = 0x0006
	recordEnd        = 0x000A
	recordDates      = 0x0022
	recordProtected  = 0x002F
	recordContinue   = 0x003C
	recordCodepage   = 0x0042
	recordSheet      = 0x0085
	recordNumbers    = 0x00BD
	recordRich       = 0x00D6
	recordStyle      = 0x00E0
	recordTexts      = 0x00FC
	recordSharedText = 0x00FD
	recordNumber     = 0x0203
	recordLabel      = 0x0204
	recordBoolean    = 0x0205
	recordResult     = 0x0207
	recordShort      = 0x027E
	recordFormat     = 0x041E
	recordBegin      = 0x0809

	unicodeBook = 0x0600
	oldColumns  = 256
	wideFlag    = 0x01
	extraFlag   = 0x04
	richFlag    = 0x08
)

var codepages = map[int]encoding.Encoding{
	437: charmap.CodePage437, 850: charmap.CodePage850, 852: charmap.CodePage852, 855: charmap.CodePage855, 858: charmap.CodePage858,
	860: charmap.CodePage860, 862: charmap.CodePage862, 863: charmap.CodePage863, 865: charmap.CodePage865, 866: charmap.CodePage866,
	874: charmap.Windows874, 932: japanese.ShiftJIS, 936: simplifiedchinese.GBK, 949: korean.EUCKR, 950: traditionalchinese.Big5,
	1250: charmap.Windows1250, 1251: charmap.Windows1251, 1252: charmap.Windows1252, 1253: charmap.Windows1253, 1254: charmap.Windows1254,
	1255: charmap.Windows1255, 1256: charmap.Windows1256, 1257: charmap.Windows1257, 1258: charmap.Windows1258,
	10000: charmap.Macintosh, 32768: charmap.Macintosh, 32769: charmap.Windows1252,
}

type oldBook struct {
	book
	unicode bool
	letters encoding.Encoding
	formats map[int]bool
	styles  []int
	sheet   int
}

func readOld(content []byte) (rows []Row, err error) {
	defer func() {
		if recover() != nil {
			rows, err = nil, errDamaged
		}
	}()
	source, err := openCompound(content)
	if err != nil {
		return nil, err
	}
	stream := source.stream("Workbook")
	if stream == nil {
		stream = source.stream("Book")
	}
	if stream == nil {
		return nil, errors.New("the file has no workbook")
	}
	b := &oldBook{letters: charmap.Windows1252, formats: map[int]bool{}, sheet: -1}
	b.epoch = usualEpoch
	if err := b.globals(stream); err != nil {
		return nil, err
	}
	if b.sheet < 0 {
		return nil, errNoSheets
	}
	for _, style := range b.styles {
		dated, declared := b.formats[style]
		b.dates = append(b.dates, dated || !declared && datedOld(style))
	}
	found := slices.DeleteFunc(b.cells(stream[b.sheet:]), func(cell placed) bool { return cell.column >= oldColumns })
	return rowsOf(found), nil
}

func datedOld(format int) bool {
	return format >= 14 && format <= 22 || format >= 27 && format <= 36 || format == 45 || format == 47 || format >= 50 && format <= 58
}

func records(stream []byte, visit func(kind int, data *oldData) (more bool)) {
	for len(stream) >= 4 {
		kind, size := int(little.Uint16(stream)), int(little.Uint16(stream[2:]))
		data := &oldData{part: stream[4 : 4+size]}
		stream = stream[4+size:]
		for len(stream) >= 4 && little.Uint16(stream) == recordContinue {
			size = int(little.Uint16(stream[2:]))
			data.rest = append(data.rest, stream[4:4+size])
			stream = stream[4+size:]
		}
		if !visit(kind, data) {
			return
		}
	}
}

func (b *oldBook) globals(stream []byte) error {
	var failure error
	records(stream, func(kind int, data *oldData) bool {
		switch kind {
		case recordBegin:
			b.unicode = data.short() == unicodeBook
		case recordProtected:
			failure = errors.New("the workbook is protected by a password")
		case recordCodepage:
			if known := codepages[data.short()]; known != nil {
				b.letters = known
			}
		case recordDates:
			if data.short() == 1 {
				b.epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
			}
		case recordFormat:
			format := data.short()
			size := 0
			if b.unicode {
				size = data.short()
			} else {
				size = int(data.byte())
			}
			b.formats[format] = datedFormat(b.written(data, size))
		case recordStyle:
			data.skip(2)
			b.styles = append(b.styles, data.short())
		case recordSheet:
			if b.sheet < 0 {
				b.sheet = data.long()
			}
		case recordTexts:
			data.skip(8)
			for !data.finished() {
				b.strings = append(b.strings, data.shared())
			}
		}
		return failure == nil && kind != recordEnd
	})
	return failure
}

func (b *oldBook) written(data *oldData, size int) string {
	if size == 0 {
		return ""
	}
	if b.unicode {
		return data.text(size, data.byte()&wideFlag != 0)
	}
	plain, err := b.letters.NewDecoder().Bytes(data.take(size))
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(string(plain), "\uFFFD")
}

func (b *oldBook) cells(stream []byte) []placed {
	var found []placed
	var formula placed
	depth := 0
	records(stream, func(kind int, data *oldData) bool {
		switch {
		case kind == recordBegin:
			depth++
			return true
		case kind == recordEnd:
			depth--
			return depth > 0
		case depth > 1:
			return true
		case kind == recordResult:
			formula.text = b.written(data, data.short())
			found = append(found, formula)
			return true
		}
		switch kind {
		case recordFormula, recordNumbers, recordRich, recordSharedText, recordNumber, recordLabel, recordBoolean, recordShort:
			cell := placed{row: data.short() + 1, column: data.short()}
			if kind == recordFormula {
				formula = cell
			}
			found = b.cell(kind, cell, data, found)
		}
		return true
	})
	return found
}

func (b *oldBook) cell(kind int, cell placed, data *oldData, found []placed) []placed {
	if kind == recordNumbers {
		for len(data.part) >= 8 {
			cell.text = b.shown(data.short(), data.packed())
			found = append(found, cell)
			cell.column++
		}
		return found
	}
	style := data.short()
	switch kind {
	case recordNumber:
		cell.text = b.shown(style, data.number())
	case recordShort:
		cell.text = b.shown(style, data.packed())
	case recordLabel, recordRich:
		cell.text = b.written(data, data.short())
	case recordSharedText:
		position := data.long()
		if position >= len(b.strings) {
			return found
		}
		cell.text = b.strings[position]
	case recordBoolean:
		if value := data.byte(); data.byte() == 0 {
			cell.text = strconv.FormatBool(value != 0)
		}
	case recordFormula:
		text, waits := b.result(style, data.take(8))
		if waits {
			return found
		}
		cell.text = text
	}
	return append(found, cell)
}

func (b *oldBook) result(style int, value []byte) (text string, waits bool) {
	if value[6] != 0xFF || value[7] != 0xFF {
		return b.shown(style, math.Float64frombits(little.Uint64(value))), false
	}
	if value[0] == 1 {
		return strconv.FormatBool(value[2] != 0), false
	}
	return "", value[0] == 0
}

func (b *oldBook) shown(style int, number float64) string {
	if style < len(b.dates) && b.dates[style] {
		return b.moment(number)
	}
	return shown(number)
}

type oldData struct {
	part []byte
	rest [][]byte
}

func (d *oldData) finished() bool {
	for len(d.part) == 0 && len(d.rest) > 0 {
		d.part, d.rest = d.rest[0], d.rest[1:]
	}
	return len(d.part) == 0
}

func (d *oldData) take(size int) []byte {
	if size <= len(d.part) {
		taken := d.part[:size]
		d.part = d.part[size:]
		return taken
	}
	var taken []byte
	for len(taken) < size {
		if d.finished() {
			panic(errDamaged)
		}
		part := min(size-len(taken), len(d.part))
		taken, d.part = append(taken, d.part[:part]...), d.part[part:]
	}
	return taken
}

func (d *oldData) skip(size int)   { d.take(size) }
func (d *oldData) byte() byte      { return d.take(1)[0] }
func (d *oldData) short() int      { return int(little.Uint16(d.take(2))) }
func (d *oldData) long() int       { return int(little.Uint32(d.take(4))) }
func (d *oldData) number() float64 { return math.Float64frombits(little.Uint64(d.take(8))) }

func (d *oldData) packed() float64 {
	written := little.Uint32(d.take(4))
	number := math.Float64frombits(uint64(written&^3) << 32)
	if written&2 != 0 {
		number = float64(int32(written) >> 2)
	}
	if written&1 != 0 {
		number /= 100
	}
	return number
}

func (d *oldData) text(size int, wide bool) string {
	var units []uint16
	for len(units) < size {
		if len(d.part) == 0 {
			if d.finished() {
				panic(errDamaged)
			}
			wide = d.byte()&wideFlag != 0
		}
		if !wide {
			part := min(size-len(units), len(d.part))
			for _, letter := range d.take(part) {
				units = append(units, uint16(letter))
			}
			continue
		}
		units = append(units, uint16(d.short()))
	}
	return string(utf16.Decode(units))
}

func (d *oldData) shared() string {
	size, flags := d.short(), d.byte()
	runs, extra := 0, 0
	if flags&richFlag != 0 {
		runs = d.short()
	}
	if flags&extraFlag != 0 {
		extra = d.long()
	}
	written := d.text(size, flags&wideFlag != 0)
	d.skip(runs * 4)
	d.skip(extra)
	return written
}

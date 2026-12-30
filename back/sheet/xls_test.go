package sheet

import (
	"bytes"
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func record(kind int, parts ...any) []byte {
	var data []byte
	for _, part := range parts {
		switch part := part.(type) {
		case int:
			data = little.AppendUint16(data, uint16(part))
		case byte:
			data = append(data, part)
		case uint32:
			data = little.AppendUint32(data, part)
		case float64:
			data = little.AppendUint64(data, math.Float64bits(part))
		case string:
			data = append(data, part...)
		}
	}
	return append(little.AppendUint16(little.AppendUint16(nil, uint16(kind)), uint16(len(data))), data...)
}

func oldFile(stream string, globals [][]byte, cells ...[]byte) []byte {
	end := record(recordEnd)
	begin := bytes.Join(globals, nil)
	name := "\x01\x00A"
	if stream == "Book" {
		name = "\x01A"
	}
	listed := record(recordSheet, uint32(0), 0, name)
	sheet := len(begin) + len(listed) + len(end)
	content := append(append(begin, record(recordSheet, uint32(sheet), 0, name)...), end...)
	content = append(append(append(content, record(recordBegin, int(little.Uint16(globals[0][4:])), 16)...), bytes.Join(cells, nil)...), end...)
	content = append(content, make([]byte, max(4096-len(content), 0))...)
	sectors := (len(content) + 511) / 512
	header := make([]byte, 512)
	copy(header, compoundMark)
	little.PutUint16(header[30:], 9)
	little.PutUint16(header[32:], 6)
	little.PutUint32(header[48:], 1)
	little.PutUint32(header[56:], 4096)
	little.PutUint32(header[60:], 0xFFFFFFFE)
	little.PutUint32(header[68:], 0xFFFFFFFE)
	for at := 80; at < 512; at += 4 {
		little.PutUint32(header[at:], 0xFFFFFFFF)
	}
	table := bytes.Repeat([]byte{0xFF}, 512)
	little.PutUint32(table[0:], 0xFFFFFFFD)
	little.PutUint32(table[4:], 0xFFFFFFFE)
	for sector := range sectors {
		next := uint32(sector + 3)
		if sector == sectors-1 {
			next = 0xFFFFFFFE
		}
		little.PutUint32(table[(sector+2)*4:], next)
	}
	entries := make([]byte, 512)
	place := func(at int, name string, kind byte, start uint32) {
		for index, unit := range utf16.Encode([]rune(name)) {
			little.PutUint16(entries[at+index*2:], unit)
		}
		entries[at+66] = kind
		little.PutUint32(entries[at+116:], start)
	}
	place(0, "Root Entry", rootEntry, 0xFFFFFFFE)
	place(entrySize, stream, wholeStream, 2)
	little.PutUint32(entries[entrySize+120:], uint32(len(content)))
	return append(append(append(header, table...), entries...), append(content, make([]byte, sectors*512-len(content))...)...)
}

func TestOldWorkbooks(t *testing.T) {
	wide := "\x01\xE7\x00\xE3\x00"
	texts := append(record(recordTexts, uint32(2), uint32(2), 4, byte(0), "ab"), record(recordContinue, wide, 1, byte(richFlag), 1, "Z", uint32(0))...)
	content := oldFile("Workbook", [][]byte{
		record(recordBegin, unicodeBook, 5), record(recordDates, 1), record(recordFormat, 164, 10, byte(0), "dd/mm/yyyy"),
		record(recordStyle, 0, 0), record(recordStyle, 0, 164), record(recordStyle, 0, 14), texts,
	},
		record(recordSharedText, 1, 2, 0, uint32(0)), record(recordSharedText, 1, 3, 0, uint32(1)),
		record(recordNumbers, 2, 2, 0, uint32(12<<2|2), 0, uint32(1250<<2|3), 3),
		record(recordNumber, 3, 2, 1, 1.0), record(recordNumber, 3, 3, 2, 1.5),
		record(recordBegin, unicodeBook, 32), record(recordNumber, 3, 4, 0, 9.0), record(recordEnd),
		record(recordBoolean, 4, 2, 0, byte(1), byte(0)), record(recordBoolean, 4, 3, 0, byte(7), byte(1)),
		record(recordFormula, 5, 2, 0, "\x00\x00\x00\x00\x00\x00\xFF\xFF"), record(recordResult, 2, byte(0), "ok"),
		record(recordFormula, 5, 3, 0, -2.5), record(recordNumber, 6, 65535, 0, 1.0),
	)
	expected := []Row{{2, []string{"abçã", "Z"}}, {3, []string{"12", "12.5"}}, {4, []string{"1904-01-02", "1904-01-02 12:00:00"}}, {5, []string{"true", ""}}, {6, []string{"ok", "-2.5"}}}
	if found, err := Read(content); err != nil || !reflect.DeepEqual(found, expected) {
		t.Errorf("%v %v", found, err)
	}
}

func TestOlderWorkbooksUseTheirCodepage(t *testing.T) {
	content := oldFile("Book", [][]byte{record(recordBegin, 0x0500, 5), record(recordCodepage, 1252), record(recordFormat, 164, byte(4), "yyyy"), record(recordStyle, 0, 164)},
		record(recordLabel, 0, 0, 0, 4, "a\xE7\xE3o"), record(recordNumber, 0, 1, 0, 45000.0))
	if found, err := Read(content); err != nil || !reflect.DeepEqual(found, []Row{{1, []string{"ação", "2023-03-15"}}}) {
		t.Errorf("%v %v", found, err)
	}
}

func TestUnreadableOldWorkbooks(t *testing.T) {
	protected := oldFile("Workbook", [][]byte{record(recordBegin, unicodeBook, 5), record(recordProtected, 1)})
	if _, err := Read(protected); err == nil || !strings.Contains(err.Error(), "password") {
		t.Error(err)
	}
	for size := range len(protected) {
		if _, err := Read(protected[:size]); err == nil {
			t.Fatalf("%d bytes were accepted", size)
		}
	}
	if _, err := Read(oldFile("WordDocument", [][]byte{record(recordBegin, unicodeBook, 5)})); err == nil {
		t.Error("another document was accepted")
	}
}

package pdftext

import (
	"bytes"
	"compress/lzw"
	"compress/zlib"
	"fmt"
	"io"
	"testing"
)

const shownText = "BT /F1 10 Tf 50 700 Td (fim) Tj ET"

func packed(t *testing.T, content string, open func(target io.Writer) io.WriteCloser) string {
	t.Helper()
	var target bytes.Buffer
	writer := open(&target)
	if _, err := io.WriteString(writer, content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return target.String()
}

func TestCompressedContents(t *testing.T) {
	late := packed(t, shownText, func(target io.Writer) io.WriteCloser { return lzw.NewWriter(target, lzw.MSB, 8) })
	rows := "\x00" + shownText[:17] + "\x02"
	for index := range 17 {
		rows += string([]byte{shownText[17+index] - shownText[index]})
	}
	for name, sample := range map[string]string{
		"lzw":        stream("/Filter/LZWDecode", late),
		"lzw late":   stream("/Filter/LZWDecode/DecodeParms<</EarlyChange 0>>", late),
		"hex":        stream("/Filter/ASCIIHexDecode", fmt.Sprintf("%x>", shownText)),
		"run length": stream("/Filter/RunLengthDecode", string([]byte{byte(len(shownText) - 1)})+shownText+"\x80"),
		"png rows":   stream("/Filter/FlateDecode/DecodeParms<</Predictor 15/Columns 17>>", packed(t, rows, func(target io.Writer) io.WriteCloser { return zlib.NewWriter(target) })),
	} {
		if text, found := Extract("a.pdf", document(sample, helvetica)); !found || text != "\n\nfim" {
			t.Errorf("%s: %v %q", name, found, text)
		}
	}
}

func TestOneBrokenStreamKeepsTheOthers(t *testing.T) {
	content := written(shownText+" /X Do", helvetica, "<</Type/XObject/Subtype/Form/Filter/Strange/Length 3>>stream\nabc\nendstream")
	if text, found := Extract("a.pdf", content); !found || text != "\n\nfim" {
		t.Errorf("%v %q", found, text)
	}
}

func compactFont() string {
	index := func(items ...string) string {
		packed := string([]byte{0, byte(len(items)), 1, 1})
		at := 1
		for _, item := range items {
			at += len(item)
			packed += string([]byte{byte(at)})
		}
		for _, item := range items {
			packed += item
		}
		return packed
	}
	number := func(value int) string { return string([]byte{28, byte(value >> 8), byte(value)}) }
	front := "\x01\x00\x04\x01" + index("A")
	names := index("uni00E7", "g9") + "\x00\x00"
	top := func(charset, codes, glyphs int) string {
		return index(number(charset) + "\x0f" + number(codes) + "\x10" + number(glyphs) + "\x11")
	}
	at := len(front) + len(top(0, 0, 0)) + len(names)
	charset, codes := "\x00\x01\x87\x00\x22\x01\x88", "\x00\x03\x01\x02\x03"
	return front + top(at, at+len(charset), at+len(charset)+len(codes)) + names + charset + codes + index("x", "x", "x", "x")
}

func TestCompactFontsNameTheirCodes(t *testing.T) {
	if codes := compactCodes([]byte(compactFont())); len(codes) != 3 || codes[1] != "uni00E7" || codes[2] != "A" || codes[3] != "g9" {
		t.Errorf("%v", codes)
	}
	font := "<</Type/Font/Subtype/Type1/BaseFont/X/FontDescriptor<</FontFile3 7 0 R>>>>"
	content := written("BT /F1 10 Tf 50 700 Td (\\001\\002) Tj ET", font, stream("", ""), stream("/Subtype/Type1C", compactFont()))
	if text, found := Extract("a.pdf", content); !found || text != "\n\nçA" {
		t.Errorf("%v %q", found, text)
	}
	if codes := compactCodes([]byte(compactFont())[:20]); codes != nil {
		t.Errorf("%v", codes)
	}
}

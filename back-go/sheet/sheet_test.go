package sheet

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestCSVQuotesAndNeutralizes(t *testing.T) {
	found := string(CSV([]string{"Nome", "=soma"}, [][]Cell{
		{"a;b", 1.0}, {`diz "oi"`, 0.25}, {"-10,5", nil}, {"-abc", 1e20}, {"+55 (11) 9", "@x"},
	}, ';'))
	expected := "\ufeffNome;'=soma\n\"a;b\";1\n\"diz \"\"oi\"\"\";0.25\n-10,5;\n'-abc;100000000000000000000\n+55 (11) 9;'@x\n"
	if found != expected {
		t.Errorf("found %q", found)
	}
	if found := string(CSV([]string{"a"}, [][]Cell{{nil}}, ',')); found != "\ufeffa\n\"\"\n" {
		t.Errorf("a blank line was written as %q", found)
	}
}

func TestRestoreUndoesTheNeutralization(t *testing.T) {
	for written, expected := range map[string]string{"'=1+1": "=1+1", "'abc": "'abc", "'": "'", "": ""} {
		if found := Restore(written); found != expected {
			t.Errorf("%q became %q", written, found)
		}
	}
}

func TestXLSXIsAValidPackage(t *testing.T) {
	packed, err := XLSX([]string{"Nome", "Valor"}, [][]Cell{{"a < b", 1.5}, {nil, 3.0}, {strings.Repeat("x", 40_000), "=1"}})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, part := range archive.File {
		opened, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		read, _ := io.ReadAll(opened)
		for decoder := xml.NewDecoder(bytes.NewReader(read)); ; {
			if _, err := decoder.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", part.Name, err)
			}
		}
		if part.Name == "xl/worksheets/sheet1.xml" {
			sheet = string(read)
		}
	}
	for _, expected := range []string{`<c r="A1" s="1" t="inlineStr">`, "a &lt; b", `<c r="B3"><v>3</v></c>`, "&#39;=1", ">" + strings.Repeat("x", longestCell) + "<"} {
		if !strings.Contains(sheet, expected) {
			t.Errorf("the sheet lacks %.40q", expected)
		}
	}
	if columnName(0) != "A" || columnName(25) != "Z" || columnName(26) != "AA" || columnName(702) != "AAA" {
		t.Error("wrong column names")
	}
}

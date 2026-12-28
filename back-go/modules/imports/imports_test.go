package imports

import (
	"aphel/payload"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"aphel/contracts/imports"
	"aphel/fault"
	"aphel/field"
)

func TestFilesAreReadWithAnyDelimiterAndEncoding(t *testing.T) {
	for _, known := range []struct {
		written   string
		delimiter byte
		encoding  imports.Encoding
		headers   []string
		cells     []string
	}{
		{"a,b\n1,2\n", ',', imports.UTF8, []string{"a", "b"}, []string{"1", "2"}},
		{"\xEF\xBB\xBFa;\"b;c\"\n1;\"2 \"\"x\"\"\"\n", ';', imports.UTF8, []string{"a", "b;c"}, []string{"1", `2 "x"`}},
		{"a\t\n\t2\n", '\t', imports.UTF8, []string{"a"}, []string{"", "2"}},
		{"a||c\n1|\xE7|3", '|', imports.Windows1252, []string{"a", "Coluna 2", "c"}, []string{"1", "ç", "3"}},
	} {
		found, err := parse([]byte(known.written))
		if err != nil {
			t.Fatal(known.written, err)
		}
		if found.Delimiter != known.delimiter || found.Encoding != known.encoding || !reflect.DeepEqual(found.Headers, known.headers) || !reflect.DeepEqual(found.Rows[0].Cells, known.cells) {
			t.Errorf("%q: %+v", known.written, found)
		}
	}
	for _, wrong := range []string{"", "a\n", "\n;;\n", "PK\x03\x04", "\xD0\xCF\x11\xE0"} {
		if _, err := parse([]byte(wrong)); err == nil {
			t.Errorf("%q was accepted", wrong)
		}
	}
}

func TestValuesAreReadAsPeopleWriteThem(t *testing.T) {
	level := &field.Definition{Type: field.Select, Options: []field.Option{{Value: "high", Label: "Avançado", Active: true}, {Value: "old", Label: "Velho"}}}
	many := &field.Definition{Type: field.MultiSelect, Options: level.Options}
	of := func(kind field.Type) *field.Definition { return &field.Definition{Type: kind} }
	for _, known := range []struct {
		definition *field.Definition
		written    string
		expected   any
	}{
		{of(field.Number), "R$ 1.234,56", "1234.56"}, {of(field.Number), "1,234.5", "1234.5"}, {of(field.Number), "1.234.567", "1234567"}, {of(field.Number), "12,5", "12.5"},
		{of(field.Date), "31/12/2025", "2025-12-31"}, {of(field.Date), "2025-1-2", "2025-01-02"}, {of(field.Date), "1.2.2025 10:00", "2025-02-01"},
		{of(field.Checkbox), "Não", false}, {of(field.Checkbox), "X", true}, {level, "avancado", "high"}, {many, "Avançado; high", []any{"high", "high"}},
	} {
		found, err := coerce(known.definition, known.written, time.UTC)
		if err != nil || !reflect.DeepEqual(found.value, known.expected) {
			t.Errorf("%s: %+v %v", known.written, found, err)
		}
	}
	for _, wrong := range []struct {
		definition *field.Definition
		written    string
	}{
		{of(field.Number), "abc"}, {of(field.Date), "32/01/2025"}, {of(field.Date), "2025/13/01"}, {of(field.DateTime), "01/01/2025 25:00"},
		{of(field.Checkbox), "talvez"}, {level, "Velho"}, {of(field.User), "ana"}, {of(field.Record), "Loja"}, {of(field.File), "a.png"},
	} {
		if _, err := coerce(wrong.definition, wrong.written, time.UTC); err == nil {
			t.Error(wrong.written, "was accepted")
		}
	}
	if found, err := coerce(of(field.Team), "Fiscal", time.UTC); err != nil || found.lookup != byTeamName || found.text != "Fiscal" {
		t.Error(found, err)
	}
}

func TestColumnsAreSuggestedByLabelKeyAndAlias(t *testing.T) {
	targets := []target{
		{imports.Target{Key: "first_name", Label: "Nome"}, []string{"contato"}}, {imports.Target{Key: "email", Label: "E-mail"}, nil}, {imports.Target{Key: "last_name", Label: "Sobrenome"}, nil},
	}
	found := suggest([]string{"Contato", "E mail", "last name", "Nome", "zz"}, targets)
	expected := []string{"", "email", "last_name", "first_name", ""}
	for index, key := range found {
		if key == nil && expected[index] != "" || key != nil && *key != expected[index] {
			t.Error(index, key)
		}
	}
}

func TestRowErrorsKeepTheColumn(t *testing.T) {
	key := "email"
	e := &evaluator{job: &job{Headers: []string{"Nome", "E-mail"}, Mapping: []*string{nil, &key}}}
	found := e.errorsFrom(fault.Fields("invalid", fault.Violation{Field: "custom_fields.email", Message: "is wrong"}))
	if len(found) != 1 || found[0].describe() != "E-mail: is wrong" {
		t.Error(found)
	}
	if found := e.errorsFrom(fault.New(fault.Conflict, "taken", "already used")); found[0].describe() != "already used" {
		t.Error(found)
	}
}

func TestPreviewRowsSurviveStorage(t *testing.T) {
	written, err := json.Marshal([]previewRow{{Index: 2, Cells: []string{"Ana", ""}}})
	if err != nil {
		t.Fatal(err)
	}
	var read []previewRow
	if err := payload.Decode(written, &read); err != nil || len(read) != 1 || read[0].Index != 2 || len(read[0].Cells) != 2 {
		t.Error(string(written), read, err)
	}
}

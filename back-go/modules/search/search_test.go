package search

import (
	"slices"
	"testing"

	"aphel/field"
)

func TestWords(t *testing.T) {
	for query, expected := range map[string][]string{
		"João da Silva da": {"joao", "da", "silva"},
		"11 99999-8888":    {"11999998888"},
		"a b":              nil,
		"12345":            {"12345"},
	} {
		if got, err := wordsOf(query); err != nil || !slices.Equal(got, expected) {
			t.Errorf("%q: %v %v", query, got, err)
		}
	}
	if _, err := wordsOf("a"); err == nil {
		t.Error("one letter was accepted")
	}
}

func TestSearchableAddsDigitsOfPhones(t *testing.T) {
	if got := searchable("+55 (11) 99999-8888"); got != "55 11 99999 8888 5511999998888" {
		t.Error(got)
	}
	if got := searchable("Ação 2"); got != "acao 2" {
		t.Error(got)
	}
}

func TestDocument(t *testing.T) {
	known := []indexed{
		{key: "email", kind: field.Email, position: 1},
		{key: "name", kind: field.Text, position: 3, title: true},
		{key: "code", id: "x", kind: field.Text, position: 9, code: true},
		{key: "phone", kind: field.Phone, position: 2},
	}
	row := &sourceRow{id: "1", values: map[string]string{"email": "bia@x.test", "name": "Bia", "code": "C-1", "phone": "+55 11 9999-0000"}}
	made := describe(row, known, []written{{"tags", "vip"}})
	if made.shown.Title != "C-1 · Bia" || *made.shown.Subtitle != "bia@x.test" {
		t.Errorf("%+v", made.shown)
	}
	keys := []string{}
	for _, one := range made.entries {
		keys = append(keys, one.field)
	}
	if !slices.Equal(keys, []string{"email", "phone", "name", "code", "@tags"}) || made.entries[1].content != "551199990000" || made.entries[3].weight != titleWeight {
		t.Errorf("%+v", made.entries)
	}
}

func TestDisplayWithoutTitle(t *testing.T) {
	if got := compose([]entry{{field: "@notes", value: "x"}}, ""); got.TitleField != nil || got.Title != "" {
		t.Errorf("%+v", got)
	}
}

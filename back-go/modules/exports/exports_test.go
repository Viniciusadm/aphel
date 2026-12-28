package exports

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aphel/field"
	"aphel/fields"
	"aphel/record"
)

func setOf(keys ...string) *fields.Set {
	set := &fields.Set{Entity: &record.Entity{Type: "custom.contract"}}
	for _, key := range keys {
		set.Fields = append(set.Fields, fields.Resolved{Definition: &field.Definition{Key: key, Label: strings.ToUpper(key), Type: field.Text, Active: true}, Access: fields.Editable})
	}
	set.Fields[len(keys)-1].Access = fields.Hidden
	return set
}

func TestColumnsAreCheckedAndNotRepeated(t *testing.T) {
	set := setOf("name", "secret")
	found, err := columnsOf(set, []string{"id", " name ", "name"})
	if err != nil || len(found) != 2 || found[0].label != "ID" || found[1].label != "NAME" {
		t.Error(found, err)
	}
	if every, err := columnsOf(set, nil); err != nil || len(every) != 1 {
		t.Error("hidden fields are not exported", every, err)
	}
	for _, wrong := range []string{"secret", "nope"} {
		if _, err := columnsOf(set, []string{wrong}); err == nil {
			t.Error(wrong, "was accepted")
		}
	}
	if left, err := remaining(set, []string{"secret", "id"}); err != nil || len(left) != 1 {
		t.Error(left, err)
	}
}

func TestCellsFollowTheFieldType(t *testing.T) {
	zone, _ := time.LoadLocation("America/Sao_Paulo")
	named := &labels{known: map[string]map[string]string{userLabels: {"1": "ana@example.com"}, "custom.visit": {"2": "Visita"}}}
	stage := field.Definition{Type: field.Select, Options: []field.Option{{Value: "new", Label: "Novo"}}}
	for _, known := range []struct {
		field    field.Definition
		value    any
		expected any
	}{
		{field.Definition{Type: field.Number}, "12.50", 12.5},
		{field.Definition{Type: field.Currency}, json.Number("3"), 3.0},
		{field.Definition{Type: field.Checkbox}, "0", "Não"},
		{field.Definition{Type: field.Checkbox}, true, "Sim"},
		{field.Definition{Type: field.DateTime}, "2026-03-01 12:30:00.000000", "2026-03-01 09:30"},
		{field.Definition{Type: field.DateTime}, "2026-03-01T12:30:00Z", "2026-03-01 09:30"},
		{stage, "new", "Novo"}, {stage, "old", "old"},
		{field.Definition{Type: field.MultiSelect, Options: stage.Options}, []any{"new", "b"}, "Novo; b"},
		{field.Definition{Type: field.User}, "1", "ana@example.com"},
		{field.Definition{Type: field.Record, Config: field.Config{Target: "custom.visit"}}, "2", "Visita"},
		{field.Definition{Type: field.Text}, "", nil}, {field.Definition{Type: field.Text}, nil, nil},
	} {
		chosen := column{key: "x", field: &known.field}
		if got := chosen.cell("9", record.Values{"x": known.value}, named, zone); got != known.expected {
			t.Errorf("%s %v: %v", known.field.Type, known.value, got)
		}
	}
	if id := (&column{key: "id"}).cell("9", nil, named, zone); id != "9" {
		t.Error(id)
	}
}

func TestRequestsAreChecked(t *testing.T) {
	archived, blank := "later", " "
	wrong := request{Filter: json.RawMessage(`3`), Archived: &archived}
	if _, err := wrong.wanted(); err == nil {
		t.Error("an invalid filter was accepted")
	}
	good := request{RecordType: " custom.contract ", Archived: &blank, Search: &blank, Filter: json.RawMessage(`null`)}
	if wanted, err := good.wanted(); err != nil || wanted.RecordType != "custom.contract" || wanted.Query.Search != nil || wanted.Query.Filter != nil {
		t.Error(wanted, err)
	}
}

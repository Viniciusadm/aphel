package record_layouts

import (
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/access"
	"aphel/conditions"
	"aphel/contracts/configuration"
	"aphel/field"
	"aphel/fields"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
)

func setOf() *fields.Set {
	entity := &record.Entity{Type: "custom.thing"}
	return fields.SetOf(entity, []field.Definition{
		{Key: "name", Type: field.Text, Active: true, Required: true},
		{Key: "size", Type: field.Number, Active: true},
		{Key: "note", Type: field.Text, Active: true},
		{Key: "old", Type: field.Text},
	})
}

func layoutOf(t *testing.T, placed string) *FormLayout {
	t.Helper()
	var layout FormLayout
	if err := payload.Decode([]byte(`{"tabs":[{"id":"main","sections":[{"id":"main","columns":[{"fields":[`+placed+`]}]}]}]}`), &layout); err != nil {
		t.Fatal(err)
	}
	return &layout
}

func TestRequiredFieldsAreAppended(t *testing.T) {
	layout := layoutOf(t, `{"key":"size"}`)
	layout.complete(setOf())
	layout.complete(setOf())
	var keys []string
	for placed := range layout.fields() {
		keys = append(keys, placed.Key)
	}
	if !slices.Equal(keys, []string{"size", "name"}) {
		t.Error(keys)
	}
	(&FormLayout{}).complete(setOf())
}

func TestStructure(t *testing.T) {
	layout := layoutOf(t, `{"key":"size"},{"key":"size"},{"key":"old"},{"key":"zz"}`)
	layout.Tabs = append(layout.Tabs, Tab{ID: "main", Label: strings.Repeat("ç", 81)}, Tab{ID: "a b", Sections: []Section{{ID: "main"}}})
	problems, err := layout.check(t.Context(), setOf(), editing)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, problem := range problems {
		paths = append(paths, strings.TrimPrefix(problem.Field, "layout.tabs."))
	}
	first := "0.sections.0.columns.0.fields."
	wanted := []string{first + "1.key", first + "2.key", first + "3.key", "1.id", "1.label", "1.sections", "2.id", "2.sections.0.id", "2.sections.0.columns"}
	if !slices.Equal(paths, wanted) {
		t.Error(paths)
	}
}

func TestMissingValues(t *testing.T) {
	big := `{"field":"size","operator":"gt","value":10}`
	layout := layoutOf(t, `{"key":"size"},{"key":"note","required_when":`+big+`,"visible_when":{"field":"size","operator":"lt","value":100}}`)
	set := setOf()
	known := &conditions.Context{Now: time.Now(), Zone: time.UTC, Types: conditions.TypesOf(set)}
	for _, tried := range []struct {
		values record.Values
		broken bool
	}{
		{record.Values{"size": 20.0}, true},
		{record.Values{"size": 5.0}, false},
		{record.Values{"size": 200.0}, false},
		{record.Values{"size": 20.0, "note": "x"}, false},
	} {
		if problems := layout.missing(set, tried.values, known); (len(problems) == 1) != tried.broken {
			t.Error(tried.values, problems)
		}
	}
}

func TestCompletedValues(t *testing.T) {
	filled := completed(setOf(), record.Values{"first_name": " Ana ", "last_name": nil}, record.Creating, time.Now())
	if filled["name"] != "Ana" || filled["created_at"] != nil {
		t.Error(filled)
	}
}

func TestConditionsStayInTheLayout(t *testing.T) {
	c := &checker{placed: map[string]string{"size": ""}}
	size, note := query.Filter{Field: "size"}, query.Filter{Field: "note"}
	if !c.holds(&query.Filter{Op: "and", Conditions: []query.Filter{size}}) || c.holds(&query.Filter{Op: "or", Conditions: []query.Filter{size, note}}) {
		t.Error("wrong reach")
	}
}

func TestPackages(t *testing.T) {
	entry := packageLayout{RecordType: "custom.thing", Context: editing, FormLayout: *layoutOf(t, `{"key":"size"},{"key":"note","required_when":{"field":"size","operator":"gt","value":1}}`)}
	created := entry.step(&record.Entity{Type: "custom.thing"}, nil, &access.Scope{}, time.Time{})
	same := entry.step(&record.Entity{Type: "custom.thing"}, created.Subject.(*Stored), &access.Scope{}, time.Time{})
	if created.Item.Action != configuration.Create || same.Item.Action != configuration.Unchanged {
		t.Error(created.Item, same.Item)
	}
	kept, removed := dropFields(t.Context(), []packageLayout{entry}, configuration.UnavailableFields{"custom.thing.size": true})
	left := kept.([]packageLayout)[0].FormLayout.Tabs[0].Sections[0].Columns[0].Fields
	if len(left) != 1 || left[0].Required != nil || len(removed) != 2 {
		t.Error(left, removed)
	}
}

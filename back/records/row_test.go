package records

import (
	"testing"

	"aphel/field"
	"aphel/record"
)

func TestSideTablesReceiveOnlyWhatChanged(t *testing.T) {
	side := &record.Extension{Table: "side"}
	entity := &record.Entity{Fields: []record.Field{
		{Key: "title", Type: field.Text},
		{Key: "one", Type: field.Text, Extension: side},
		{Key: "two", Type: field.Text, Extension: side},
	}}
	before := &record.Snapshot{Values: record.Values{"one": "a", "two": "b"}}
	for name, example := range map[string]struct {
		before *record.Snapshot
		values record.Values
		wanted []string
	}{
		"created without values": {nil, record.Values{"title": "x", "one": nil}, nil},
		"created with a value":   {nil, record.Values{"one": "a", "two": nil}, []string{"one"}},
		"unchanged":              {before, record.Values{"title": "y", "one": "a", "two": "b"}, nil},
		"cleared":                {before, record.Values{"one": "a", "two": nil}, []string{"two"}},
	} {
		columns, err := sideColumns(&record.Draft{Entity: entity, Before: example.before, Values: example.values}, "side")
		if err != nil || len(columns) != len(example.wanted) {
			t.Fatalf("%s: %v %v", name, columns, err)
		}
		for index, wanted := range example.wanted {
			if columns[index].name != wanted {
				t.Errorf("%s: %s", name, columns[index].name)
			}
		}
	}
}

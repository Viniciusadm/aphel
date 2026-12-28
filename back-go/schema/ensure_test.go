package schema

import (
	"strings"
	"testing"

	"aphel/database"
	"aphel/database/databasetest"
	"aphel/field"
	"aphel/record"
)

func TestEnsureCompletesTheTable(t *testing.T) {
	db := databasetest.Open(t)
	entity := book()
	for range 2 {
		if err := Ensure(t.Context(), db, entity); err != nil {
			t.Fatal(err)
		}
	}
	entity.Fields = append(entity.Fields, record.Field{Key: "pages", Type: field.Number})
	entity.Indexes = append(entity.Indexes, record.Index{Key: "by_pages", Fields: []string{"pages"}})
	if err := Ensure(t.Context(), db, entity); err != nil {
		t.Fatal(err)
	}
	columns, err := database.All(t.Context(), db, database.Value[string], "SELECT COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = 'pages'", entity.Table)
	if err != nil || len(columns) != 1 {
		t.Error(columns, err)
	}
	entity.Fields[1].Type = field.Checkbox
	if err := Ensure(t.Context(), db, entity); err == nil || !strings.Contains(err.Error(), "changing the storage of field price needs a data migration") {
		t.Error(err)
	}
	entity.Fields[1].Type, entity.Indexes[2].Unique = field.Currency, true
	if err := Ensure(t.Context(), db, entity); err == nil || !strings.Contains(err.Error(), "changing index by_pages needs a data migration") {
		t.Error(err)
	}
}

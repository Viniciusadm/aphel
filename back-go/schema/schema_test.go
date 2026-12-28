package schema

import (
	"strings"
	"testing"

	"aphel/field"
	"aphel/record"
)

func book() *record.Entity {
	longest := 80
	return &record.Entity{
		Type: "library.book", Table: Table("library.book"), Storage: record.Managed, DeletedColumn: "deleted_at",
		Fields: []record.Field{
			{Key: "title", Type: field.Text, Required: true, Config: field.Config{MaxLength: &longest}},
			{Key: "price", Type: field.Currency}, {Key: "read", Type: field.Checkbox}, {Key: "authors", Type: field.References}, {Key: "story", Type: field.LongText},
		},
		Indexes: []record.Index{{Key: "by_title", Fields: []string{"title"}, Unique: true}, {Key: "by_author", Fields: []string{"authors"}}},
	}
}

func TestStatements(t *testing.T) {
	statements, err := Statements(book())
	if err != nil || len(statements) != 3 {
		t.Fatal(statements, err)
	}
	for index, expected := range []string{"`title` VARCHAR(80) NOT NULL, `price` DECIMAL(24,6) NULL, `read` BOOLEAN NULL",
		"CREATE UNIQUE INDEX `by_title`", "((CAST(`authors` AS CHAR(36) ARRAY)))"} {
		if !strings.Contains(statements[index], expected) {
			t.Errorf("%s\nwithout %s", statements[index], expected)
		}
	}
	if !strings.HasSuffix(statements[1], "(`title`, `_live`)") {
		t.Error(statements[1])
	}
}

func TestRefusedSchemas(t *testing.T) {
	for expected, change := range map[string]func(*record.Entity){
		"must use its own generated table":     func(entity *record.Entity) { entity.Table = "books" },
		"field story cannot be indexed":        func(entity *record.Entity) { entity.Indexes[0].Fields = []string{"story"} },
		"unknown index field nothing":          func(entity *record.Entity) { entity.Indexes[0].Fields = []string{"nothing"} },
		"can only have a non-unique index":     func(entity *record.Entity) { entity.Indexes[1].Unique = true },
		"invalid entity index by_title":        func(entity *record.Entity) { entity.Indexes[1].Key = "by_title" },
		"exceeds the storage key limit":        func(entity *record.Entity) { entity.Fields[0].Config.MaxLength = nil },
		"only managed entities have generated": func(entity *record.Entity) { entity.Storage = record.Native },
	} {
		entity := book()
		change(entity)
		if _, err := Statements(entity); err == nil || !strings.Contains(err.Error(), expected) {
			t.Errorf("%q instead of %q", err, expected)
		}
	}
}

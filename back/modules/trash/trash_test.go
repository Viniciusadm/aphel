package trash

import (
	"strings"
	"testing"

	"aphel/access"
	"aphel/database"
	"aphel/record"
)

type hidden struct{}

func (hidden) Hide(s *database.Statement, entity *record.Entity, alias string) {
	s.Add(" AND hidden("+alias+") = ?", entity.Type)
}

func contract() *record.Entity {
	return &record.Entity{Type: "custom.contract", Table: "contracts", Title: "name", DeletedColumn: "deleted_at", OwnerColumn: "owner_id", Read: "r", Update: "u",
		Fields: []record.Field{{Key: "name", Column: "title"}}}
}

func TestOnlyTypesWithDeletionAndTitleHaveTrash(t *testing.T) {
	entity := contract()
	if !trashable(entity) || trashable(nil) {
		t.Error("a type with deletion and title has a trash")
	}
	entity.Title = "missing"
	if trashable(entity) {
		t.Error("a type without a stored title has no trash")
	}
	entity.Title, entity.DeletedColumn = "name", ""
	if trashable(entity) {
		t.Error("a type deleted for good has no trash")
	}
}

func TestDeletionFallsBackToChangingAndReading(t *testing.T) {
	entity := contract()
	if deletion(entity) != "u" {
		t.Error(deletion(entity))
	}
	entity.Update = ""
	if deletion(entity) != "r" {
		t.Error(deletion(entity))
	}
}

func TestSelectionRestrictsAndHides(t *testing.T) {
	known := whole(contract())
	known.visible = access.Visibility{Reach: access.Own, UserID: "ana"}
	known.hiding = append(known.hiding, hidden{})
	known.subtitles = []string{"email", "phone"}
	statement := database.NewStatement("")
	known.selection(statement, access.System(), "50%")
	for _, wanted := range []string{"FROM `contracts` r", "COALESCE(CAST(r.`email`", "u.id = r.`owner_id`", "hidden(r)", "LIKE ? ESCAPE '!'", `%50!%%`, `"ana"`} {
		if !strings.Contains(statement.String(), wanted) {
			t.Errorf("%s is missing in %s", wanted, statement)
		}
	}
}

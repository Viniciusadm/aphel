package records

import (
	"strings"
	"testing"

	"aphel/database"
	"aphel/record"
)

func TestTextMatchesEscapeWildcards(t *testing.T) {
	for _, match := range []TextMatch{{Contains: []string{"50%_a!"}}, {Digits: []string{"50%_a!"}}} {
		statement := database.NewStatement("")
		match.add(statement, "r.name")
		if written := statement.String(); !strings.Contains(written, "ESCAPE '!'") || !strings.Contains(written, "%50!%!_a!!%") {
			t.Error(written)
		}
	}
	statement := database.NewStatement("")
	TextMatch{Equal: "ANA@X.COM"}.add(statement, "r.email")
	if written := statement.String(); !strings.Contains(written, "LOWER(r.email) = ?") || !strings.Contains(written, "ana@x.com") {
		t.Error(written)
	}
}

func TestTheOwnerCanBeCopiedByAMerge(t *testing.T) {
	entity := &record.Entity{Table: "things", OwnerColumn: "owner_id", DeletedColumn: "deleted_at", Locked: []string{"code"}}
	for key, expected := range map[string]bool{"name": true, "owner_id": true, "code": false, "created_at": false, "deleted_at": false} {
		if copied(entity, &record.Field{Key: key}) != expected {
			t.Error(key)
		}
	}
}

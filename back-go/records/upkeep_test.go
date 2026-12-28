package records

import (
	"strings"
	"testing"

	"aphel/database"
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

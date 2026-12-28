package redaction

import (
	"strings"
	"testing"

	"aphel/database"
)

func TestWildcardsInSubjectsAreEscaped(t *testing.T) {
	for _, subject := range []Subject{{Kind: Email, Email: "ana_lima@example.com"}, {Kind: Text, Text: "ana_lima"}} {
		statement := database.NewStatement("")
		subject.AddMatch(statement, "body")
		if written := statement.String(); !strings.Contains(written, "ESCAPE '!'") || !strings.Contains(written, "ana!_lima") {
			t.Error(written)
		}
	}
}

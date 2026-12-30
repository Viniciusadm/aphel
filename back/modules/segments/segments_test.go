package segments

import (
	"encoding/json"
	"strings"
	"testing"

	"aphel/fault"
	"aphel/query"
)

func TestNames(t *testing.T) {
	for written, valid := range map[string]bool{" Quentes ": true, " ": false, strings.Repeat("ç", 140): true, strings.Repeat("a", 141): false} {
		var problems fault.Problems
		if name := named(written, &problems); (len(problems) == 0) != valid || name != strings.TrimSpace(written) {
			t.Error(written)
		}
	}
	blank := "  "
	if described(&blank, nil) != nil || described(nil, nil) != nil {
		t.Error("kept an empty description")
	}
}

func TestWindow(t *testing.T) {
	rows := []int{1, 2, 3}
	if got := windowed(rows, 2, 5); len(got) != 1 || got[0] != 3 {
		t.Error(got)
	}
	if got := windowed(rows, 9, 5); len(got) != 0 {
		t.Error(got)
	}
}

func TestMembersInput(t *testing.T) {
	archived, sort := "only", "-name"
	input := &membersInput{Filter: json.RawMessage(`{"field":"name","operator":"eq","value":"x"}`), Archived: &archived, Sort: &sort}
	wanted, err := input.query()
	if err != nil || wanted.Filter.Field != "name" || wanted.Archived != query.OnlyArchived || !wanted.Sort[0].Descending || wanted.Limit == 0 {
		t.Error(wanted, err)
	}
	archived, input.Filter = "zz", json.RawMessage(`3`)
	if _, err := input.query(); err == nil {
		t.Error("accepted")
	}
}

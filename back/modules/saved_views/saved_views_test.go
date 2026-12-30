package saved_views

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/access"
	"aphel/contracts/configuration"
	contract "aphel/contracts/views"
	"aphel/fault"
	"aphel/query"
	"aphel/record"
)

const someone = "01a2bb0f-ce61-7ed8-886f-3f839111a6f3"

func filterOf(t *testing.T, written string) *query.Filter {
	t.Helper()
	filter, err := query.ReadFilter([]byte(written))
	if err != nil {
		t.Fatal(err)
	}
	return filter
}

func TestWhoSeesAndChanges(t *testing.T) {
	owner, team := "ana", "sales"
	mine, member, stranger := &access.Scope{UserID: owner}, &access.Scope{UserID: "bento", TeamIDs: []string{team}}, &access.Scope{UserID: "caio"}
	for _, known := range []struct {
		view                     View
		scope                    *access.Scope
		visible, edits, sharable bool
	}{
		{View{Visibility: contract.Private}, mine, true, true, true},
		{View{Visibility: contract.Private, Default: true}, mine, true, true, false},
		{View{Visibility: contract.Private}, member, false, false, true},
		{View{Visibility: contract.Team, TeamID: &team}, member, true, false, true},
		{View{Visibility: contract.Team, TeamID: &team}, mine, true, true, false},
		{View{Visibility: contract.Team, TeamID: &team}, stranger, false, false, false},
		{View{Visibility: contract.Organization}, mine, true, false, false},
	} {
		view := known.view
		view.OwnerID = &owner
		if view.visibleTo(known.scope) != known.visible || view.editableBy(known.scope) != known.edits || view.sharableBy(known.scope) != known.sharable {
			t.Error(view.Visibility, known.scope.UserID)
		}
	}
}

func TestSettings(t *testing.T) {
	for _, known := range []struct {
		written any
		problem bool
	}{{nil, false}, {map[string]any{"a": 1}, false}, {[]any{}, true}, {map[string]any{"a": strings.Repeat("x", contract.WidestSettings)}, true}} {
		var problems fault.Problems
		if _, err := contract.ReadSettings(known.written, &problems); err != nil || (len(problems) > 0) != known.problem {
			t.Error(problems, err)
		}
	}
}

func TestUpdateKeepsWhatIsInvalid(t *testing.T) {
	view := View{Visibility: contract.Private, Type: contract.Table, Settings: map[string]any{"a": 1}}
	visibility, kind, settings := "zz", "zz", any([]any{})
	problems, err := view.apply(&UpdateRequest{Visibility: &visibility, Type: &kind, Settings: &settings})
	if err != nil || len(problems) != 3 || view.Visibility != contract.Private || view.Type != contract.Table || len(view.Settings) != 1 {
		t.Error(problems, view, err)
	}
}

func TestPortableFilters(t *testing.T) {
	bound := `{"field":"owner_id","operator":"in","value":["` + someone + `"]}`
	free := `{"field":"size","operator":"gt","value":1}`
	for written, wanted := range map[string]string{
		free:  free,
		bound: `null`,
		`{"op":"or","conditions":[` + bound + `,` + free + `]}`:                `{"op":"or","conditions":[` + free + `]}`,
		`{"op":"and","conditions":[{"op":"or","conditions":[` + bound + `]}]}`: `null`,
		`{"field":"segment","operator":"in_saved_filter","value":"x"}`:         `null`,
		`{"related":{"relationship":"company","filter":` + bound + `}}`:        `null`,
	} {
		filter := filterOf(t, written)
		if tied(filter) != (written != wanted) {
			t.Error("wrong conflict", written)
		}
		if got, err := json.Marshal(untied(filter)); err != nil || string(got) != wanted {
			t.Error(written, string(got), err)
		}
	}
}

func TestPlannedView(t *testing.T) {
	scope, entity := &access.Scope{UserID: someone}, &record.Entity{Type: "deal"}
	entry := packageView{Key: "open", RecordType: "deal", Name: " Abertos ", Type: "table"}
	created := entry.step(entity, nil, scope, time.Time{})
	if created.Item.Action != configuration.Create || created.Item.Key != "deal.open" || created.Named.Stored != "open" {
		t.Error(created.Item)
	}
	known := []keyedView{{created.Subject.(*View), configuration.Keyed{Key: "open"}}}
	if same := entry.step(entity, known, scope, time.Time{}); same.Item.Action != configuration.Unchanged {
		t.Error(same.Item)
	}
	entry.Filter = filterOf(t, `{"field":"owner_id","operator":"eq","value":"`+someone+`"}`)
	if tied := entry.step(entity, known, scope, time.Time{}); !tied.Item.Resolvable() {
		t.Error(tied.Item)
	}
}

func TestUnavailableFields(t *testing.T) {
	content := []packageView{
		{Key: "a", RecordType: "deal", Filter: filterOf(t, `{"field":"mrr","operator":"gt","value":1}`)},
		{Key: "b", RecordType: "deal", Columns: []string{"name", "mrr"}, Sort: []query.Sort{{Field: "mrr"}}},
	}
	kept, removed := dropFields(t.Context(), content, configuration.UnavailableFields{"deal.mrr": true})
	left := kept.([]packageView)
	if len(left) != 1 || !slices.Equal(left[0].Columns, []string{"name"}) || len(left[0].Sort) != 0 || len(removed) != 3 {
		t.Error(left, removed)
	}
}

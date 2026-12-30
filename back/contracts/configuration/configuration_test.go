package configuration

import (
	"slices"
	"testing"
)

func codes(issues []Issue) (found []string) {
	for _, issue := range issues {
		found = append(found, issue.Path+" "+issue.Code)
	}
	return found
}

func TestParse(t *testing.T) {
	for content, expected := range map[string]string{
		`[]`:             " invalid_package",
		`{"format":"x"}`: "format invalid_format",
		`{"format":"aphel-config","format_version":1,"min_aphel_version":"0.1.0","name":"a","locale":"en","extra":1}`: " invalid_package",
	} {
		if _, issues := Parse([]byte(content)); !slices.Equal(codes(issues), []string{expected}) {
			t.Errorf("%s: %v", content, issues)
		}
	}
	whole, issues := Parse([]byte(`{"format":"aphel-config","format_version":2,"min_aphel_version":"9.0.0","name":" ","locale":"fr"}`))
	if issues != nil {
		t.Fatal(issues)
	}
	expected := []string{"format_version unsupported_format_version", "min_aphel_version aphel_too_old", "name invalid_name", "locale unsupported_locale"}
	if found := codes(whole.HeaderIssues()); !slices.Equal(found, expected) {
		t.Errorf("%v", found)
	}
}

func TestIdentity(t *testing.T) {
	text := func(value string) *string { return &value }
	for _, sample := range []struct {
		id, version string
		issues      int
	}{{"aphel.b2b", "1.0.0", 0}, {"Aphel", "1.0", 2}, {"a..b", "1.0.0-rc.1+x", 1}, {"a", "01.0.0", 1}} {
		whole := &Package{ID: text(sample.id), Version: text(sample.version)}
		if found := whole.IdentityIssues(); len(found) != sample.issues {
			t.Errorf("%v: %v", sample, found)
		}
	}
	if CompareVersions("1.10.0", "1.9.0") <= 0 || CompareVersions("1.0.0-rc.1", "1.0.0") >= 0 {
		t.Error("versions out of order")
	}
}

func TestKeys(t *testing.T) {
	for name, expected := range map[string]string{"Proposta enviada": "proposta_enviada", "Ação!": "acao", "2ª via": "item_2_via", "…": "item"} {
		if found := KeyFromName(name); found != expected {
			t.Errorf("%s: %s", name, found)
		}
	}
	keyed := AssignKeys([]Named{{"1", "Novo"}, {"2", "Novo"}, {"3", "Outro"}}, map[string]string{"3": "novo_2"})
	if keyed[0].Key != "novo" || keyed[1].Key != "novo_3" || keyed[2].Key != "novo_2" || !keyed[2].Explicit {
		t.Errorf("%+v", keyed)
	}
}

func TestPlanItems(t *testing.T) {
	current, proposed := Snapshot{{"name", "a"}, {"size", 1}}, Snapshot{{"name", "a"}, {"size", int64(1)}, {"tags", []string{"x"}}}
	changes := Diff(current, proposed)
	if len(changes) != 1 || changes[0].Property != "tags" || changes[0].Current != nil {
		t.Errorf("%+v", changes)
	}
	item := NewItem("fields", "field", "deal.x", "X")
	conflict := item.Conflicting(changes, "c", "m", true)
	items := []Item{item.Created(nil), item.Compared(changes), item.Compared(nil), conflict}
	if applied, summary := (Decisions{}).Outcome(items); len(applied) != 2 || summary != (Summary{1, 1, 1, 1}) {
		t.Errorf("%+v", summary)
	}
	if applied, summary := (Decisions{conflict.ID: ApplyConflict}).Outcome(items); len(applied) != 3 || summary != (Summary{1, 2, 0, 1}) {
		t.Errorf("%+v", summary)
	}
}

func TestReferencedFields(t *testing.T) {
	unavailable := UnavailableFields{"deal.mrr": true}
	filter := map[string]any{"op": "and", "conditions": []any{map[string]any{"field": "mrr"}}}
	if unavailable.ReferencedIn("deal", filter) != "mrr" || unavailable.ReferencedIn("lead", filter) != "" {
		t.Error("wrong reference")
	}
}

package config_packages

import (
	"reflect"
	"testing"

	"aphel/access"
	"aphel/administration"
	"aphel/contracts/configuration"
)

func named(entries ...string) []any {
	listed := make([]any, len(entries))
	for index, key := range entries {
		listed[index] = map[string]any{"key": key, "name": key}
	}
	return listed
}

var testLayouts = layouts{
	"fields":    fieldFragments,
	"tags":      {Section: "tags", Collections: []configuration.FragmentCollection{{Kind: "tag", Fields: []string{"key"}}}},
	"goals":     {Section: "goals", Collections: []configuration.FragmentCollection{{Path: "goals", Kind: "goal", Fields: []string{"key"}}, {Path: "options", Kind: "options"}}},
	"pipelines": {Section: "pipelines", Nested: &configuration.NestedFragments{Parent: "pipeline", Child: "stage", Children: "stages"}},
}

func sections() map[string]any {
	return map[string]any{
		"fields":    []any{map[string]any{"record_type": "deal", "key": "size"}, map[string]any{"key": "lost"}},
		"tags":      named("vip", "cold"),
		"goals":     map[string]any{"goals": named("year"), "options": map[string]any{"on": true}},
		"pipelines": []any{map[string]any{"key": "sales", "name": "Sales", "stages": named("new", "won")}},
		"other":     map[string]any{"a": int64(1)},
		"empty":     nil,
	}
}

func TestSplittingSections(t *testing.T) {
	expected := []string{"fields:field:deal.size", "goals:goal:year", "goals:options:default", "other:section:*",
		"pipelines:pipeline:sales", "pipelines:stage:sales.new", "pipelines:stage:sales.won", "tags:tag:cold", "tags:tag:vip"}
	parts := testLayouts.split(sections())
	if found := sorted(parts); !reflect.DeepEqual(found, expected) {
		t.Errorf("%v", found)
	}
	if _, nested := parts["pipelines:pipeline:sales"].value.(map[string]any)["stages"]; nested {
		t.Error("the parent fragment still holds its children")
	}
}

func TestReplacingFragments(t *testing.T) {
	original := sections()
	parts := testLayouts.split(original)
	replace := func(id string, value any) map[string]any {
		changed := sections()
		var local *fragment
		if value != nil {
			local = &fragment{value: value}
		}
		testLayouts.replace(changed, parts[id], local)
		return changed
	}
	own := map[string]any{"key": "vip", "name": "Local"}
	if found := replace("tags:tag:vip", own)["tags"].([]any); !reflect.DeepEqual(found[0], own) || len(found) != 2 {
		t.Errorf("%v", found)
	}
	if found := replace("tags:tag:vip", nil)["tags"].([]any); len(found) != 1 {
		t.Errorf("%v", found)
	}
	parent := replace("pipelines:pipeline:sales", map[string]any{"key": "sales", "name": "Local"})["pipelines"].([]any)[0].(map[string]any)
	if parent["name"] != "Local" || len(parent["stages"].([]any)) != 2 {
		t.Errorf("%v", parent)
	}
	stages := replace("pipelines:stage:sales.won", nil)["pipelines"].([]any)[0].(map[string]any)["stages"].([]any)
	if len(stages) != 1 {
		t.Errorf("%v", stages)
	}
	if _, present := replace("other:section:*", nil)["other"]; present {
		t.Error("the section should be gone")
	}
	if goals := replace("goals:goal:year", nil)["goals"].(map[string]any); len(goals["goals"].([]any)) != 0 || goals["options"] == nil {
		t.Errorf("%v", goals)
	}
}

func TestPackageChanges(t *testing.T) {
	changes := packageChanges(map[string]any{"a": int64(1), "b": "x"}, map[string]any{"a": int64(1), "c": true})
	expected := []configuration.Change{{Property: "b", Current: "x"}, {Property: "c", Proposed: true}}
	if !reflect.DeepEqual(changes, expected) {
		t.Errorf("%v", changes)
	}
	if removed := packageChanges("x", nil); len(removed) != 1 || removed[0].Property != "value" {
		t.Errorf("%v", removed)
	}
}

func TestTeamsAreOrderedAndNested(t *testing.T) {
	parent := func(key string) *string { return &key }
	declared := []packageTeam{{Key: "c", Parent: parent("b")}, {Key: "b", Parent: parent("a")}, {Key: "a"}, {Key: "d", Parent: parent("outside")}}
	var order string
	for _, team := range parentsFirst(declared) {
		order += team.Key
	}
	if order != "adbc" || nestedInThemselves(declared) {
		t.Errorf("%s", order)
	}
	declared[2].Parent = parent("c")
	if !nestedInThemselves(declared) || len(parentsFirst(declared)) != 4 {
		t.Error("the cycle was not found")
	}
}

func TestRolePlans(t *testing.T) {
	catalog := []access.Definition{{Permission: "deals.read", RecordScoped: true}, {Permission: "deals.update", RecordScoped: true}}
	known := []administration.Role{{ID: "1", Key: "seller", Name: "Vendedor", Grants: []administration.Grant{{Permission: "deals.read", Scope: "own"}}}}
	name, taken := "Vendas", " VENDEDOR "
	revised := packageRole{Key: "seller", Name: &name, Grants: map[string]string{"deals.read": "team"}}
	if item := revised.step(known, catalog).Item; item.Action != configuration.Update || len(item.Changes) != 2 {
		t.Errorf("%+v", item)
	}
	repeated := packageRole{Key: "other", Name: &taken}
	if item := repeated.step(known, catalog).Item; item.Action != configuration.SkipConflict || item.Resolvable() {
		t.Errorf("%+v", item)
	}
	same := packageRole{Key: "seller", Grants: map[string]string{"deals.read": "own"}}
	if item := same.step(known, catalog).Item; item.Action != configuration.Unchanged {
		t.Errorf("%+v", item)
	}
	if merged := mergedGrants(known[0].Grants, []administration.Grant{{Permission: "deals.update", Scope: "own"}}); len(merged) != 2 {
		t.Errorf("%v", merged)
	}
}

func TestTemplatesAreReadable(t *testing.T) {
	for _, key := range []string{"agency", "crm", "freelancer", "real_estate", "saas", "sales", "service_desk"} {
		for _, locale := range configuration.Locales {
			value, found := readTemplate(key, locale)
			whole, issues := configuration.ParseValue(value)
			if !found || len(issues) > 0 || whole.Locale != locale {
				t.Errorf("%s %s: %v %v", key, locale, found, issues)
			}
		}
	}
	if _, found := readTemplate("../crm", "en"); found {
		t.Error("the key was not checked")
	}
}

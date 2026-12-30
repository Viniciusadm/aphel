package references

import (
	"reflect"
	"testing"
)

func TestRewrite(t *testing.T) {
	filter := map[string]any{"op": "and", "conditions": []any{
		map[string]any{"field": "team_id", "operator": "in", "value": []any{"a", "b"}},
		map[string]any{"field": "name", "operator": "eq", "value": "a"},
	}}
	changed := Rewrite(filter, Fields{"team_id": "teams"}, func(kind, text string) string {
		if kind == "teams" && text == "a" {
			return "A"
		}
		return ""
	})
	expected := map[string]any{"op": "and", "conditions": []any{
		map[string]any{"field": "team_id", "operator": "in", "value": []any{"A", "b"}},
		map[string]any{"field": "name", "operator": "eq", "value": "a"},
	}}
	if !reflect.DeepEqual(changed, expected) {
		t.Errorf("%v", changed)
	}
}

package automation

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestDurationsAndOffsets(t *testing.T) {
	for written, expected := range map[string]time.Duration{"30m": 30 * time.Minute, " 2d": 48 * time.Hour, "521w": 521 * 7 * 24 * time.Hour} {
		if found, ok := ParseDuration(written); !ok || found != expected {
			t.Error(written, found, ok)
		}
	}
	for _, written := range []string{"", "d", "-1d", "1.5h", "3651d", "522w", "2x", "99999999999999999999m"} {
		if found, ok := ParseDuration(written); ok {
			t.Error(written, found)
		}
	}
	if offset, ok := ParseOffset("-3d"); !ok || offset != -72*time.Hour {
		t.Error(offset)
	}
	if offset, ok := ParseOffset("+2h"); !ok || offset != 2*time.Hour {
		t.Error(offset)
	}
}

func TestChangesReadFromPayloads(t *testing.T) {
	changed, previous := Changes(json.RawMessage(`{"changes":[{"field":"custom_fields.size","old":1,"new":2},{"old":1},{"field":"name","new":"a"}]}`))
	if !slices.Equal(changed, []string{"size", "name"}) || !reflect.DeepEqual(previous, map[string]any{"size": 1.0, "name": nil}) {
		t.Error(changed, previous)
	}
	if _, previous := StageChange(json.RawMessage(`{"from":{"id":"a","name":"b"}}`)); previous["stage_id"] != "a" || len(previous) != 2 {
		t.Error(previous)
	}
	if _, previous := PipelineChange(json.RawMessage(`{"from":{"id":"a"},"from_stage":{"id":"b"}}`)); previous["pipeline_id"] != "a" || previous["stage_id"] != "b" {
		t.Error(previous)
	}
}

func TestLaterTriggersReplaceEarlierOnes(t *testing.T) {
	kept := latest([]*Trigger{{Key: "a", Label: "1"}, {Key: "b"}, {Key: "a", Label: "2"}}, func(trigger *Trigger) string { return trigger.Key })
	if len(kept) != 2 || kept[0].Key != "b" || kept[1].Label != "2" {
		t.Errorf("%+v", kept)
	}
}

func TestSpecsKeepTheirOptions(t *testing.T) {
	spec := TriggerSpec{Type: "stage.changed", Options: map[string]any{"stages": []any{" a ", 1, ""}, "note": " x "}}
	if spec.Text("note") != "x" || !slices.Equal(spec.Texts("stages"), []string{"a"}) {
		t.Error(spec.Texts("stages"))
	}
	if written, err := json.Marshal(spec); err != nil || string(written) != `{"note":" x ","stages":[" a ",1,""],"type":"stage.changed"}` {
		t.Errorf("%s, %v", written, err)
	}
}

func TestValidationNamesThePath(t *testing.T) {
	validation := Validation{Path: "definition.steps.0.config"}
	config := map[string]any{"title": "", "body": 3, "extra": true}
	validation.OnlyKeys(config, "title", "body")
	validation.RequiredText(config, "title", 5)
	validation.OptionalText(config, "body", 5)
	if len(validation.Problems) != 3 || validation.Problems[0].Field != "definition.steps.0.config.extra" || validation.Problems[2].Message != "must be a text" {
		t.Errorf("%+v", validation.Problems)
	}
}

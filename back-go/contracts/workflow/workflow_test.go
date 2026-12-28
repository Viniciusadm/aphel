package workflow

import (
	"testing"
	"time"

	"aphel/access"
	"aphel/record"
)

func TestMapping(t *testing.T) {
	plain := &record.Entity{Traits: record.Flags(Staged)}
	if mapping, staged := MappingOf(plain); !staged || mapping.StageField != "stage_id" || !mapping.Requires(Done) || mapping.Requires(Canceled) {
		t.Errorf("%+v", mapping)
	}
	if _, staged := MappingOf(&record.Entity{}); staged {
		t.Error("an entity without the trait is staged")
	}
}

func TestRottingOnlyInOpenStages(t *testing.T) {
	now, days := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC), 5
	entered := now.AddDate(0, 0, -5)
	if state := RottingOf(true, entered, &days, now); !state.IsRotting || state.DaysInStage != 5 {
		t.Errorf("%+v", state)
	}
	if state := RottingOf(false, entered, &days, now); state.IsRotting || state.RottingAt != nil {
		t.Errorf("%+v", state)
	}
}

func TestRestriction(t *testing.T) {
	pipelines := []Pipeline{{ID: "a"}, {ID: "b", TeamIDs: []string{"x"}}}
	scope := access.NewScope("u", "member", nil)
	if visible, restricted := Restriction(scope, pipelines); !restricted || len(visible) != 1 || visible[0] != "a" {
		t.Errorf("%v", visible)
	}
	scope.TeamIDs = []string{"x"}
	if visible, _ := Restriction(scope, pipelines); len(visible) != 2 {
		t.Errorf("%v", visible)
	}
	if _, restricted := Restriction(access.System(), pipelines); restricted {
		t.Error("the system was restricted")
	}
}

func TestFirstActive(t *testing.T) {
	stages := []PipelineStage{{ID: "1", Kind: Open, Position: 0}, {ID: "3", Kind: Open, Position: 1, Active: true}, {ID: "2", Kind: Open, Position: 1, Active: true}}
	if first := FirstActive(stages, Open); first == nil || first.ID != "2" {
		t.Errorf("%+v", first)
	}
	if FirstActive(stages, Done) != nil {
		t.Error("found a stage of another kind")
	}
}

package validation_rules

import (
	"slices"
	"testing"

	"aphel/clock"
	"aphel/contracts/formulas"
	"aphel/record"
)

func TestTiming(t *testing.T) {
	for timing, wanted := range map[Timing][2]bool{Always: {true, true}, Creating: {true, false}, Updating: {false, true}} {
		if timing.applies(record.Creating) != wanted[0] || timing.applies(record.Updating) != wanted[1] {
			t.Error(timing)
		}
	}
}

func TestChanges(t *testing.T) {
	before := &Rule{ID: "1", Key: "a", Name: "A", Timing: Always}
	after := *before
	after.limit(&Limit{Records: 3, Minutes: 5})
	after.Name = "B"
	changes := changesBetween(before, &after)
	if len(changes) != 2 || changes[0].Field != "creation_limit" || changes[0].Old != nil || changes[1].Field != "name" {
		t.Errorf("%+v", changes)
	}
	same := after
	same.limit(&Limit{Records: 3, Minutes: 5})
	if changes := changesBetween(&after, &same); len(changes) != 0 {
		t.Errorf("%+v", changes)
	}
}

func TestProblems(t *testing.T) {
	name := "x"
	rule := &Rule{Field: &name}
	found := rule.problems(&formulas.Check{Errors: []string{"one", "two"}})
	fields := make([]string, len(found))
	for index := range found {
		fields[index] = found[index].Field
	}
	if !slices.Equal(fields, []string{"name", "message", "expression", "expression", "field"}) {
		t.Error(fields)
	}
	for limit, valid := range map[Limit]bool{{0, 1}: false, {1, 1}: true, {10_000, 10_080}: true, {10_001, 1}: false, {1, 10_081}: false} {
		if limit.valid() != valid {
			t.Error(limit)
		}
	}
}

func TestArrange(t *testing.T) {
	existing := []Rule{{ID: clock.NewID(), Key: "a"}, {ID: clock.NewID(), Key: "b", Position: 1}}
	if _, changes, err := arrange(existing, []string{existing[1].ID, existing[0].ID}); err != nil || len(changes) != 2 || changes[0].Field != "b.position" {
		t.Error(changes, err)
	}
	for _, wrong := range [][]string{{existing[0].ID}, {"x", existing[0].ID}, {existing[0].ID, existing[0].ID}} {
		if _, _, err := arrange(existing, wrong); err == nil {
			t.Error(wrong)
		}
	}
}

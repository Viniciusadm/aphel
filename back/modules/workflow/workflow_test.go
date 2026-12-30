package workflow

import (
	"slices"
	"strings"
	"testing"

	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/fault"
	"aphel/portable"
	"aphel/record"
)

func stage(id string, kind contract.Kind, position int) contract.PipelineStage {
	return contract.PipelineStage{ID: id, Name: "n" + id, Kind: kind, Position: position, Active: true}
}

func text(value string) *string { return &value }

func TestClosingStages(t *testing.T) {
	mapping := &contract.Mapping{RequiredKinds: []contract.Kind{contract.Open, contract.Done}}
	known := []contract.PipelineStage{stage("a", contract.Open, 0), stage("b", contract.Done, 1)}
	if err := checkClosing(known, mapping); err != nil {
		t.Error(err)
	}
	known[1].Active = false
	if err := checkClosing(known, mapping); !fault.Is(err, codeClosingStages) {
		t.Error(err)
	}
	if place := afterOpen([]contract.PipelineStage{stage("a", contract.Open, 0), stage("b", contract.Done, 1), stage("c", contract.Open, 2), stage("d", contract.Canceled, 3)}); place != 3 {
		t.Error(place)
	}
}

func TestTightened(t *testing.T) {
	two, five := 2, 5
	for _, known := range []struct {
		before, after *int
		tighter       bool
	}{{nil, nil, false}, {nil, &two, true}, {&two, nil, false}, {&five, &two, true}, {&two, &five, false}, {&two, &two, false}} {
		if tightened(known.before, known.after) != known.tighter {
			t.Errorf("%+v", known)
		}
	}
}

func TestOrder(t *testing.T) {
	first, second := clock.NewID(), clock.NewID()
	if ordered, err := parseOrder([]string{second, first}, []string{first, second}); err != nil || !slices.Equal(ordered, []string{second, first}) {
		t.Error(ordered, err)
	}
	for _, wrong := range [][]string{{first}, {first, first}, {first, "x"}, {first, second, first}} {
		if _, err := parseOrder(wrong, []string{first, second}); err == nil {
			t.Error(wrong)
		}
	}
}

func TestRequirements(t *testing.T) {
	from, to := stage("a", contract.Open, 0), stage("b", contract.Open, 1)
	from.ExitRequired, to.EntryRequired = []string{"x", "y"}, []string{"y", "z"}
	wanted := requirementsOf(&from, &to)
	missing := missingRequirements(wanted, record.Values{"x": " ", "z": 0.0}, record.Values{"x": "ignored", "y": []any{}})
	if len(wanted) != 3 || len(missing) != 2 || missing[0].key != "x" || missing[1].problem != "is required to leave the stage na" {
		t.Errorf("%+v %+v", wanted, missing)
	}
}

func TestAdvance(t *testing.T) {
	open := "open"
	mapping := &contract.Mapping{ActiveState: &open, CompletedStates: []string{"done"}}
	for _, known := range []struct {
		advance            advance
		completes, decided bool
	}{
		{advance{"a", "a", "open", "done", mapping}, true, true},
		{advance{"a", "b", "done", "done", mapping}, false, true},
		{advance{"a", "b", "lost", "open", mapping}, false, true},
		{advance{"a", "a", "open", "open", mapping}, false, true},
		{advance{"a", "b", "open", "open", mapping}, false, false},
	} {
		if completes, decided := known.advance.completes(); completes != known.completes || decided != known.decided {
			t.Errorf("%+v", known)
		}
	}
}

func TestChecklistItems(t *testing.T) {
	kept, dropped := clock.NewID(), clock.NewID()
	current := []checklistItem{{ID: kept, Key: "call"}, {ID: dropped, Key: "send"}}
	var problems fault.Problems
	items := planItems("s", current, []ItemRequest{{ID: &kept, Label: "Ligar"}, {Label: "Send"}, {Label: "Send"}, {Key: text("call"), Label: "Again"}}, clock.Moment{}, &problems)
	keys := idsOf(items, func(item *checklistItem) string { return item.Key })
	if !slices.Equal(keys, []string{"call", "send_2", "send_3", "call"}) || items[0].ID != kept || items[3].ID == kept || len(problems) != 1 || problems[0].Field != "items.3.key" {
		t.Errorf("%v %v", keys, problems)
	}
	if planItems("s", current, make([]ItemRequest, mostItems+1), clock.Moment{}, &problems); len(problems) != 2 {
		t.Error(problems)
	}
}

func TestMergedOrder(t *testing.T) {
	a, b, c := stage("a", contract.Open, 0), stage("b", contract.Open, 1), stage("c", contract.Done, 2)
	current := []keyedStage{{PipelineStage: &a}, {PipelineStage: &b}, {PipelineStage: &c}}
	for written, wanted := range map[string]string{"abc": "", "ac": "", "ca": "cab", "axc": "abxc", "c": ""} {
		steps := make([]portable.Step, len(written))
		for index := range written {
			steps[index].ID = written[index : index+1]
		}
		if order := strings.Join(mergedOrder(current, steps), ""); order != wanted {
			t.Errorf("%s: %s, not %s", written, order, wanted)
		}
	}
}

func TestStageRemoval(t *testing.T) {
	known := []contract.PipelineStage{stage(clock.NewID(), contract.Open, 0), stage(clock.NewID(), contract.Open, 1), stage(clock.NewID(), contract.Done, 2)}
	if _, err := removalStage(&known[0], known, nil, 1); !fault.Is(err, codeStageHasRecords) {
		t.Error(err)
	}
	if target, err := removalStage(&known[0], known, text(" "), 0); target != nil || err != nil {
		t.Error(target, err)
	}
	for _, wrong := range []string{known[0].ID, known[2].ID, "x"} {
		if _, err := removalStage(&known[0], known, &wrong, 0); err == nil {
			t.Error(wrong)
		}
	}
	if target, _ := removalStage(&known[0], known, &known[1].ID, 3); target != &known[1] {
		t.Error(target)
	}
}

func TestRottingFields(t *testing.T) {
	entity := &record.Entity{Type: "deal", Fields: []record.Field{{Key: "stage_id"}, {Key: "stage_entered_at"}, {Key: "status"}}}
	state, open := "status", "open"
	entity.Traits = contract.Stage(func(mapping *contract.Mapping) {
		mapping.Rotting, mapping.StateField, mapping.ActiveState = true, &state, &open
	})
	derived, err := rottingFields(entity)
	if err != nil || len(derived) != 3 || !strings.Contains(derived[1].Computed, "X'6f70656e'") || !strings.HasPrefix(derived[1].Expression("r"), "(EXISTS (SELECT 1 FROM workflow_stages rot_ps WHERE rot_ps.id = r.`stage_id`") {
		t.Errorf("%+v %v", derived, err)
	}
	entity.Fields = append(entity.Fields, derived[0])
	if _, err := rottingFields(entity); err == nil {
		t.Error("a repeated field was accepted")
	}
	entity.Traits = contract.Stage(nil)
	if derived, err := rottingFields(entity); derived != nil || err != nil {
		t.Error(derived, err)
	}
}

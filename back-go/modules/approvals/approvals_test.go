package approvals

import (
	"testing"

	"aphel/fault"
	"aphel/payload"
)

func TestRulesAreSatisfiedByApprovals(t *testing.T) {
	for _, known := range []struct {
		rule                 rule
		approvals, approvers int
		expected             bool
	}{{anyone, 0, 2, false}, {anyone, 1, 2, true}, {everyone, 1, 2, false}, {everyone, 2, 2, true}, {everyone, 0, 0, false}} {
		if known.rule.satisfied(known.approvals, known.approvers) != known.expected {
			t.Errorf("%+v", known)
		}
	}
}

func TestConditionsNeedTheirContent(t *testing.T) {
	text := func(written string) *string { return &written }
	for _, known := range []struct {
		kind  conditionKind
		draft draft
		valid bool
	}{
		{always, draft{}, true}, {byFilter, draft{}, false}, {byFilter, draft{filter: "zz"}, false}, {byFormula, draft{formula: text(" ")}, false},
		{byFormula, draft{formula: text("{{amount}} > 1")}, true}, {"zz", draft{}, false},
	} {
		var problems fault.Problems
		shaped := &policy{}
		known.kind.check(&known.draft, shaped, &problems)
		if (len(problems) == 0) != known.valid || known.valid && shaped.ConditionKind != known.kind {
			t.Errorf("%+v: %v", known, problems)
		}
	}
}

func TestUpdatesKeepWhatWasNotSent(t *testing.T) {
	description, hours := "before", int64(4)
	known := &policy{Name: "Old", Description: &description, DueHours: &hours, Locked: []string{"amount"}, Steps: []step{{Kind: ownerManager, Rule: anyone}}}
	var sent sentPolicy
	if err := payload.Decode([]byte(`{"name":"New","due_hours":null}`), &sent); err != nil {
		t.Fatal(err)
	}
	changed := known.draft()
	changed.apply(&sent)
	if changed.name != "New" || changed.dueHours != nil || changed.description != &description || len(changed.steps) != 1 || len(changed.locked) != 1 {
		t.Errorf("%+v", changed)
	}
}

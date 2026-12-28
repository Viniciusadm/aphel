package sequences

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/contracts/automation"
	"aphel/contracts/mailboxes"
	"aphel/fault"
)

const (
	stored   = "01900000-0000-7000-8000-000000000001"
	template = "01900000-0000-7000-8000-000000000002"
)

func fieldsOf(problems fault.Problems) string {
	var found []string
	for _, problem := range problems {
		found = append(found, problem.Field)
	}
	return strings.Join(found, " ")
}

func TestStepRules(t *testing.T) {
	templates := map[string]string{template: "ola"}
	html := new("<p>Oi</p>")
	for expected, wanted := range map[string][]stepRequest{
		"":                  {{Kind: autoEmail, Subject: new("Oi"), HTML: html}, {Kind: wait, WaitDays: new(uint32(3))}, {Kind: autoEmail, HTML: html}, {Kind: call, Title: new("Ligar")}, {Kind: manualEmail, TemplateID: new(template)}},
		"steps.0.kind":      {{Kind: "x"}},
		"steps.0.wait_days": {{Kind: wait, WaitDays: new(uint32(366))}},
		"steps.0.subject":   {{Kind: autoEmail, HTML: html}},
		"steps.1.subject":   {{Kind: autoEmail, Subject: new("Oi"), HTML: html}, {Kind: manualEmail, HTML: html}},
		"steps.0.body_html": {{Kind: autoEmail, Subject: new("Oi")}},
		"steps.0.title":     {{Kind: task, Title: new(" \n ")}},
		"steps.0.template_id steps.0.body_html steps.0.subject": {{Kind: autoEmail, TemplateID: new(stored)}},
	} {
		var problems fault.Problems
		checkSteps(wanted, nil, templates, &problems)
		if found := fieldsOf(problems); found != expected {
			t.Errorf("expected %q, found %q", expected, found)
		}
	}
	var problems fault.Problems
	if made := checkSteps(slices.Repeat([]stepRequest{{Kind: call, Title: new("a")}}, 31), nil, nil, &problems); len(made) != mostSteps || fieldsOf(problems) != "steps" {
		t.Error(len(made), problems)
	}
}

func TestStepsKeepTheirIdentityOnce(t *testing.T) {
	one := stepRequest{ID: new(strings.ToUpper(stored)), Kind: call, Title: new("a")}
	var problems fault.Problems
	made := checkSteps([]stepRequest{one, one, {ID: new(template), Kind: call, Title: new("b")}}, []step{{ID: stored}}, nil, &problems)
	if made[0].ID != stored || made[1].ID == stored || made[2].ID == template || made[2].Position != 2 {
		t.Errorf("%+v", made)
	}
}

func TestNamesAndWindows(t *testing.T) {
	var problems fault.Problems
	if name, valid := nameOf("  Primeiro \n contato ", &problems); name != "Primeiro contato" || !valid {
		t.Error(name)
	}
	built := newSequence("", time.Now())
	built.openBetween(new("09:30"), new("17:00"), &problems)
	if built.Opening != 570 || built.Closing != 1020 || problems != nil {
		t.Errorf("%+v %v", built, problems)
	}
	built.openBetween(new("18:00"), new("9h"), &problems)
	built.limitTo(0, &problems)
	if _, valid := nameOf(strings.Repeat("a", 201), &problems); valid || fieldsOf(problems) != "window_end daily_limit name" {
		t.Error(problems)
	}
}

func TestSendingHoursSkipWeekends(t *testing.T) {
	hours := newSequence("", time.Now()).hours(time.UTC)
	friday := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	if next, found := hours.NextOpen(friday); !found || !next.Equal(time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)) {
		t.Error(next, found)
	}
}

func TestDefinitiveFailures(t *testing.T) {
	for _, sample := range []struct {
		failure  error
		expected bool
	}{
		{fault.New(fault.Validation, "", "x"), true}, {fault.New(fault.Conflict, "mailbox_disconnected", "x"), true},
		{fault.New(fault.Unavailable, mailboxes.CodeProviderUnavailable, "x"), false}, {fault.New(fault.Conflict, fault.CodeConcurrent, "x"), false},
		{errors.New("connection lost"), false},
	} {
		if definitive(sample.failure) != sample.expected {
			t.Error(sample.failure)
		}
	}
	if failureOf(autoEmail) != sendFailed || failureOf(call) != stepFailed {
		t.Error("wrong exit reason")
	}
}

func TestTransitionsAreAudited(t *testing.T) {
	before := &enrollment{Status: active, Position: 1}
	reason := replied
	after := &enrollment{Status: left, Position: 2, ExitReason: &reason}
	if changes := before.changesTo(after); len(changes) != 3 || changes[1].New != replied || changes[2].Old != before.Position {
		t.Errorf("%+v", changes)
	}
	if changes := after.changesTo(after); len(changes) != 1 {
		t.Errorf("%+v", changes)
	}
}

func TestEnrollmentActionConfiguration(t *testing.T) {
	for expected, config := range map[string]map[string]any{
		"":                     {"sequence_id": stored, "sender": automationAuthor},
		".sequence_id .sender": {"sequence_id": "x", "sender": "y"},
		".sequence_id":         {},
	} {
		validation := &automation.Validation{}
		if err := enrollAction.Check(context.Background(), validation, config); err != nil {
			t.Fatal(err)
		}
		if found := fieldsOf(validation.Problems); found != expected {
			t.Errorf("expected %q, found %q", expected, found)
		}
	}
}

func TestPackagesKeepWhatTheSequenceHas(t *testing.T) {
	original := newSequence("", time.Now())
	original.ID, original.Key, original.Name = "s", "ola", "Olá"
	original.Steps = []step{{ID: stored, Kind: autoEmail, TemplateID: new(template)}, {ID: "b", Position: 1, Kind: wait, WaitDays: 2}}
	written := original.portable(map[string]string{template: "modelo"})
	if *written.Steps[0].TemplateKey != "modelo" || written.Steps[0].WaitDays != nil || *written.Opening != "08:00" {
		t.Errorf("%+v", written)
	}
	var problems fault.Problems
	built := written.build(original, map[string]string{"modelo": template}, false, time.Now(), &problems)
	if problems != nil || built.ID != "s" || built.Steps[0].ID != stored || *built.Steps[0].TemplateID != template || built.Steps[1].WaitDays != 2 {
		t.Errorf("%+v %v", built, problems)
	}
	if written.build(nil, nil, false, time.Now(), &problems); !strings.Contains(fieldsOf(problems), "steps.0.body_html") {
		t.Error(problems)
	}
}

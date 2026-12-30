package sla

import (
	"testing"
	"time"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/sla"
	"aphel/contracts/workflow"
	"aphel/worktime"
)

var began = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

func after(minutes int) time.Time { return began.Add(time.Duration(minutes) * time.Minute) }

func startedClock(t *testing.T, waiting bool) (*runningClock, *worktime.WorkingTime) {
	t.Helper()
	working := worktime.AlwaysOpen(time.UTC)
	applied := &policy{ID: "p", Targets: []target{{Metric: contract.Resolution, Minutes: 100, Warning: 50, Critical: 80}}}
	return &applied.start(working, change.Ref{Type: "tickets.ticket", ID: "r"}, nil, waiting, began)[0], working
}

func TestLevels(t *testing.T) {
	known, working := startedClock(t, false)
	if !known.DueAt.Equal(after(100)) {
		t.Fatal(known.DueAt)
	}
	for minutes, expected := range map[int]string{0: contract.Normal, 49: contract.Normal, 50: contract.Warning, 80: contract.Critical, 100: contract.Critical, 101: contract.Breached} {
		if level := known.levelAt(working, after(minutes)); level != expected {
			t.Errorf("%d: %s", minutes, level)
		}
	}
}

func TestPausesMoveTheDeadline(t *testing.T) {
	known, working := startedClock(t, true)
	if known.State != paused || known.pause(began) || known.levelAt(working, after(500)) != contract.Normal {
		t.Errorf("%+v", known)
	}
	if !known.resume(working, after(30)) || known.Paused != 30 || !known.DueAt.Equal(after(130)) || known.PausedAt != nil || known.resume(working, after(31)) {
		t.Errorf("%+v", known)
	}
	if level := known.levelAt(working, after(79)); level != contract.Normal {
		t.Error(level)
	}
}

func TestStagesMoveTheClock(t *testing.T) {
	known, working := startedClock(t, false)
	if !known.move(working, workflow.Done, false, after(10)) || known.State != met || known.move(working, workflow.Done, false, after(11)) {
		t.Errorf("%+v", known)
	}
	if !known.move(working, workflow.Open, false, after(120)) || known.State != running || known.Completed != nil || known.Level != contract.Breached {
		t.Errorf("%+v", known)
	}
	if !known.move(working, workflow.Done, false, after(130)) || known.State != breached {
		t.Errorf("%+v", known)
	}
	known, _ = startedClock(t, false)
	if !known.move(working, workflow.Canceled, false, after(1)) || known.State != canceled || known.move(working, "", false, began) {
		t.Errorf("%+v", known)
	}
}

func TestEvents(t *testing.T) {
	for _, sample := range []struct {
		level, previous string
		announced       bool
		expected        string
	}{
		{contract.Warning, contract.Normal, false, contract.Warned}, {contract.Critical, contract.Critical, false, ""},
		{contract.Breached, contract.Warning, false, contract.Broken}, {contract.Breached, contract.Warning, true, ""}, {contract.Normal, contract.Warning, false, ""},
	} {
		if event := (&runningClock{Level: sample.level, Announced: sample.announced}).event(sample.previous); event != sample.expected {
			t.Errorf("%+v: %s", sample, event)
		}
	}
}

func TestRules(t *testing.T) {
	known := policy{Rules: rules{"priority": {"high", "urgent"}, "size": {"3"}, "stage": {}}}
	if !known.matches(map[string]any{"priority": "high", "size": int64(3)}) || known.matches(map[string]any{"priority": "low", "size": int64(3)}) || known.matches(map[string]any{"priority": "high"}) {
		t.Error("wrong match")
	}
	tidied := rules{" priority ": {" b ", "a", "", "a"}}.tidy()
	if values := tidied["priority"]; len(values) != 2 || values[0] != "a" {
		t.Error(tidied)
	}
}

func TestRequests(t *testing.T) {
	name, calendar, position := " Gold ", "x", int32(2)
	request := saveRequest{Name: &name, Position: &position}
	if next, err := request.onto(policy{Active: true}); err != nil || next.Name != "Gold" || next.Position != 2 || !next.Active {
		t.Error(next, err)
	}
	request.Calendar.Set, request.Calendar.Value = true, &calendar
	if _, err := request.onto(policy{}); err == nil {
		t.Error("an invalid calendar was accepted")
	}
	calendar = clock.NewID()
	if next, err := request.onto(policy{}); err != nil || *next.Calendar != calendar {
		t.Error(next, err)
	}
}

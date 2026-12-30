package tasks

import (
	"testing"
	"time"

	"aphel/fault"
)

func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

func pointerTo(value int64) *int64 { return &value }

func textOf(value string) *string { return &value }

func TestRulesAreCompletedAndWritten(t *testing.T) {
	anchor := at(t, "2026-01-31 09:30")
	for _, known := range []struct {
		request ruleRequest
		written string
	}{
		{ruleRequest{Frequency: daily}, "FREQ=DAILY;INTERVAL=1"},
		{ruleRequest{Frequency: weekly}, "FREQ=WEEKLY;INTERVAL=1;BYDAY=SA"},
		{ruleRequest{Frequency: weekly, Interval: pointerTo(2), ByWeekday: []weekday{"fr", "mo", "fr"}}, "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,FR"},
		{ruleRequest{Frequency: monthly, Until: textOf("2026-12-31")}, "FREQ=MONTHLY;INTERVAL=1;BYMONTHDAY=31;UNTIL=20261231"},
		{ruleRequest{Frequency: yearly, Count: pointerTo(3)}, "FREQ=YEARLY;INTERVAL=1;COUNT=3"},
	} {
		var problems fault.Problems
		built := known.request.rule(anchor, &problems)
		if len(problems) > 0 || built.String() != known.written {
			t.Errorf("%s: %v %v", known.written, built, problems)
		}
	}
}

func TestRulesAreRefused(t *testing.T) {
	anchor := at(t, "2026-01-31 09:30")
	for field, request := range map[string]ruleRequest{
		"recurrence.interval":   {Frequency: daily, Interval: pointerTo(0)},
		"recurrence.by_weekday": {Frequency: daily, ByWeekday: []weekday{"mo"}},
		"recurrence.month_day":  {Frequency: weekly, MonthDay: pointerTo(3)},
		"recurrence.count":      {Frequency: daily, Count: pointerTo(1001)},
		"recurrence.until":      {Frequency: daily, Until: textOf("2026-01-30")},
	} {
		var problems fault.Problems
		if request.rule(anchor, &problems) != nil || len(problems) != 1 || problems[0].Field != field {
			t.Errorf("%s: %v", field, problems)
		}
	}
	var problems fault.Problems
	both := ruleRequest{Frequency: daily, Until: textOf("2026-02-01"), Count: pointerTo(2)}
	if both.rule(anchor, &problems) != nil || len(problems) != 1 {
		t.Error(problems)
	}
}

func TestNextOccurrences(t *testing.T) {
	day, limit := 31, at(t, "2026-02-01 00:00")
	for _, known := range []struct {
		rule                        rule
		anchor, after, earliest, is string
	}{
		{rule{frequency: daily, interval: 3}, "2026-01-01 08:00", "2026-01-01 08:00", "2026-01-01 00:00", "2026-01-04 08:00"},
		{rule{frequency: daily, interval: 1}, "2026-01-01 08:00", "2026-01-01 08:00", "2026-03-10 00:00", "2026-03-10 08:00"},
		{rule{frequency: weekly, interval: 2, weekdays: []weekday{"mo", "th"}}, "2026-01-05 08:00", "2026-01-08 08:00", "2026-01-01 00:00", "2026-01-19 08:00"},
		{rule{frequency: monthly, interval: 1, monthDay: &day}, "2026-01-31 08:00", "2026-01-31 08:00", "2026-01-01 00:00", "2026-02-28 08:00"},
		{rule{frequency: yearly, interval: 1}, "2024-02-29 08:00", "2024-02-29 08:00", "2024-02-29 00:00", "2025-02-28 08:00"},
		{rule{frequency: daily, interval: 7, until: &limit}, "2026-01-26 08:00", "2026-01-26 08:00", "2026-01-26 00:00", ""},
	} {
		found := known.rule.next(at(t, known.anchor), at(t, known.after), at(t, known.earliest))
		if known.is == "" {
			if found != nil {
				t.Errorf("%s: %s", known.rule.String(), found)
			}
			continue
		}
		if found == nil || !found.Equal(at(t, known.is)) {
			t.Errorf("%s: %v instead of %s", known.rule.String(), found, known.is)
		}
	}
}

func TestSeriesRespectTheZoneAndTheCount(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	two := 2
	due := time.Date(2026, 3, 7, 7, 30, 0, 0, time.UTC)
	known := &series{rule: &rule{frequency: daily, interval: 1, count: &two}, anchor: wall(zone, due)}
	next := known.nextDue(zone, due, 2, due)
	if next == nil || !next.Equal(time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC)) {
		t.Error("the skipped hour must move forward", next)
	}
	if known.nextDue(zone, due, 3, due) != nil {
		t.Error("the count must end the series")
	}
	known.endedAt = &due
	if known.nextDue(zone, due, 2, due) != nil || known.text() != nil {
		t.Error("an ended series has no next task")
	}
}

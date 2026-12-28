package worktime

import (
	"testing"
	"time"

	"aphel/fault"
)

func moment(t *testing.T, written string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, written)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	found, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAddSkipsNightsWeekendsAndClosedDays(t *testing.T) {
	open := New(zone(t, "America/Sao_Paulo"), BusinessWeek(), ClosedDay{Date: moment(t, "2026-12-25T00:00:00Z")}, ClosedDay{Date: moment(t, "2020-01-01T00:00:00Z"), Yearly: true})
	friday := moment(t, "2026-12-18T20:00:00Z")
	if due, ok := open.Add(friday, 2*time.Hour); !ok || !due.Equal(moment(t, "2026-12-21T13:00:00Z")) {
		t.Error("weekend", due)
	}
	if due, ok := open.Add(moment(t, "2026-12-24T20:30:00Z"), time.Hour); !ok || !due.Equal(moment(t, "2026-12-28T12:30:00Z")) {
		t.Error("holiday", due)
	}
	if open.WorkingDay(moment(t, "2027-01-01T00:00:00Z")) || !open.WorkingDay(moment(t, "2027-01-04T00:00:00Z")) {
		t.Error("yearly closed day")
	}
	if elapsed := open.Elapsed(friday, moment(t, "2026-12-21T13:00:00Z")); elapsed != 2*time.Hour {
		t.Error("elapsed", elapsed)
	}
	if due, ok := open.AddWorkingDays(friday, 5); !ok || !due.Equal(moment(t, "2026-12-28T20:00:00Z")) {
		t.Error("working days", due)
	}
	if next, _ := open.NextDayOpen(friday); !next.Equal(moment(t, "2026-12-21T12:00:00Z")) {
		t.Error("next day", next)
	}
	if open.IsOpen(moment(t, "2026-12-21T21:00:00Z")) || !open.IsOpen(moment(t, "2026-12-21T12:00:00Z")) {
		t.Error("the closing minute is closed and the opening one is open")
	}
}

func TestNeverOpenGivesUp(t *testing.T) {
	if _, ok := New(time.UTC, nil).Add(moment(t, "2026-01-01T00:00:00Z"), time.Hour); ok {
		t.Error("found an opening without hours")
	}
	if got := AlwaysOpen(zone(t, "America/New_York")).Elapsed(moment(t, "2026-03-08T00:00:00Z"), moment(t, "2026-03-10T00:00:00Z")); got != 48*time.Hour {
		t.Error("a daylight saving change altered the elapsed time", got)
	}
}

func TestCheck(t *testing.T) {
	var problems fault.Problems
	found := Check("hours", []WeeklyHoursEntry{
		{Weekday: 0, Start: "09:00", End: "10:00"}, {Weekday: 1, Start: "9:00", End: "10:00"}, {Weekday: 1, Start: "11:00", End: "10:00"},
		{Weekday: 2, Start: "12:00", End: "24:00"}, {Weekday: 2, Start: "09:00", End: "13:00"},
	}, &problems)
	if len(found) != 2 || found[0].Start != 9*60 || len(problems) != 4 {
		t.Errorf("%+v %+v", found, problems)
	}
	if problems[0].Field != "hours.0.weekday" || problems[3].Message != "intervals of the same weekday cannot overlap" {
		t.Errorf("%+v", problems)
	}
	if text := found[1].Summary(); text != "2 12:00-24:00" {
		t.Error(text)
	}
}

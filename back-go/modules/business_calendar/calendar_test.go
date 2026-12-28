package business_calendar

import (
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/fault"
	"aphel/worktime"
)

func TestClosedDaysAreSortedAndRefusedOnceEach(t *testing.T) {
	var problems fault.Problems
	found := checkClosures([]closureInput{
		{Date: "2026-12-25", Name: " Natal  do  Senhor ", Yearly: true}, {Date: "2026-02-30", Name: "x"}, {Date: "2026-01-01", Name: "Ano novo"},
		{Date: "2026-12-25", Name: "outro"}, {Date: "2026-03-01", Name: " "},
	}, &problems)
	if !slices.Equal(found, []closure{{"2026-01-01", "Ano novo", false}, {"2026-12-25", "Natal do Senhor", true}}) {
		t.Errorf("%+v", found)
	}
	fields := make([]string, len(problems))
	for index, problem := range problems {
		fields[index] = problem.Field
	}
	if !slices.Equal(fields, []string{"closures.1.date", "closures.3.date", "closures.4.name"}) {
		t.Errorf("%v", fields)
	}
}

func TestNamesAreTidied(t *testing.T) {
	if name, problem := tidyName("  Loja   do  centro "); name != "Loja do centro" || problem != "" {
		t.Errorf("%q %q", name, problem)
	}
	for _, written := range []string{"  ", strings.Repeat("a", longestName+1)} {
		if _, problem := tidyName(written); problem == "" {
			t.Errorf("%q was accepted", written)
		}
	}
}

func TestClosedDaysDoNotCountAsWorkingTime(t *testing.T) {
	calendar := businessCalendar{settings: settings{
		Timezone: "UTC", WeeklyHours: worktime.Entries(worktime.BusinessWeek()), Closures: []closure{{Date: "2026-12-25", Yearly: true}},
	}}
	open, err := calendar.workingTime()
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if elapsed := open.Elapsed(from, from.AddDate(0, 0, 5)); elapsed != 18*time.Hour {
		t.Errorf("%s", elapsed)
	}
}

func TestPackagesNeverTakeTheDefaultAway(t *testing.T) {
	entry := packageCalendar{Name: "Matriz", Timezone: "nowhere"}
	next := entry.onto(businessCalendar{settings: settings{Timezone: "UTC", IsDefault: true}}, time.Unix(0, 0))
	if !next.IsDefault || next.Timezone != "UTC" || next.Name != "Matriz" {
		t.Errorf("%+v", next)
	}
}

package reminders

import (
	"context"
	"strings"
	"testing"
	"time"

	"aphel/change"
	"aphel/contracts/notifications"
	"aphel/contracts/reminders"
	"aphel/fault"
)

type directory struct {
	notifications.Directory
	readable bool
	title    string
}

func (d directory) CanRead(context.Context, string, change.Ref) (bool, error) { return d.readable, nil }

func (d directory) RecordSummary(context.Context, change.Ref) (*notifications.RecordSummary, error) {
	return &notifications.RecordSummary{Title: d.title}, nil
}

func TestNoticesPreferTheRecordTheReaderCanSee(t *testing.T) {
	note := "ligar"
	record := &change.Ref{Type: "custom.contract", ID: "1"}
	cases := []struct {
		due       due
		directory directory
		title     string
		body      bool
		link      bool
		localized bool
	}{
		{due{record: record, note: &note}, directory{readable: true, title: "Alfa"}, "Alfa", true, false, false},
		{due{record: record, note: &note}, directory{readable: true, title: " "}, "ligar", false, false, false},
		{due{record: record}, directory{}, defaultTitle, false, true, true},
		{due{note: &note}, directory{}, "ligar", false, true, false},
	}
	for index, known := range cases {
		intent, err := known.due.intent(t.Context(), known.directory)
		if err != nil {
			t.Fatal(err)
		}
		if intent.Title != known.title || (intent.Body != nil) != known.body || (intent.Link != nil) != known.link || (intent.Localized != nil) != known.localized {
			t.Errorf("%d: %+v", index, intent)
		}
	}
}

func TestNotesAreTidied(t *testing.T) {
	blank, long, good := "  ", strings.Repeat("a", longestNote+1), " a "
	var problems fault.Problems
	if tidyNote(nil, &problems) != nil || tidyNote(&blank, &problems) != nil || *tidyNote(&good, &problems) != "a" || len(problems) != 0 {
		t.Errorf("%+v", problems)
	}
	if tidyNote(&long, &problems); len(problems) != 1 {
		t.Error("a long note was accepted")
	}
}

func TestFiltersNeedBothPartsOfTheRecord(t *testing.T) {
	kind, unknown := "custom.contract", "later"
	for _, wanted := range []reminders.Listed{{RecordType: &kind}, {RecordID: &kind}, {Status: &unknown}, {RecordType: &kind, RecordID: &unknown}} {
		if _, err := filterOf(wanted); err == nil {
			t.Errorf("%+v", wanted)
		}
	}
}

func TestRemindersNeedASubject(t *testing.T) {
	var problems fault.Problems
	if err := (&reminder{remindAt: time.Now()}).requireSubject(&problems); err == nil {
		t.Error("a reminder without record nor note was accepted")
	}
}

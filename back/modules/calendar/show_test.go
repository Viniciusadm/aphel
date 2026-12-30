package calendar

import (
	"fmt"
	"testing"
	"time"

	"aphel/contracts/calendar"
)

func TestOnlyEntriesInsideTheWindowAreShownInOrder(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	answer := &shown{}
	err := answer.take("tasks", []calendar.Entry{
		{RecordID: "late", DueAt: "2026-01-02T03:00:00-03:00"}, {RecordID: "outside", DueAt: "2026-02-01T00:00:00Z"}, {RecordID: "early", DueAt: "2026-01-01T00:00:00Z"},
	}, from, from.AddDate(0, 0, 31))
	answer.arrange()
	if err != nil || len(answer.Items) != 2 || answer.Items[0].ID != "tasks:early" || answer.Items[1].DueAt != "2026-01-02T06:00:00.000000Z" {
		t.Errorf("%+v %v", answer.Items, err)
	}
}

func TestLongCalendarsAreTruncated(t *testing.T) {
	answer := &shown{}
	for index := range mostItems + 1 {
		answer.Items = append(answer.Items, calendar.Entry{ID: fmt.Sprint(index)})
	}
	if answer.arrange(); len(answer.Items) != mostItems || !answer.Truncated {
		t.Errorf("%d %v", len(answer.Items), answer.Truncated)
	}
}

func TestWindowsHaveLimits(t *testing.T) {
	for _, wanted := range []calendar.Query{
		{From: "x", To: "2026-01-02T00:00:00Z"}, {From: "2026-01-02T00:00:00Z", To: "y"}, {From: "2026-01-02T00:00:00Z", To: "2026-01-02T00:00:00Z"},
		{From: "2026-01-01T00:00:00Z", To: "2026-04-01T00:00:00Z"},
	} {
		if _, _, err := window(&wanted); err == nil {
			t.Errorf("%+v", wanted)
		}
	}
}

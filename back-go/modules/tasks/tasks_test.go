package tasks

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"aphel/contracts/remote_calendar"
	"aphel/fault"
	"aphel/record"
)

func TestCoordinatesKeepTheDigitsThatWereWritten(t *testing.T) {
	for _, known := range []struct {
		written float64
		shown   string
	}{{-23.5505199, "-23.550520"}, {1.5, "1.5"}, {-46.6333094, "-46.633309"}, {100, "100"}} {
		var problems fault.Problems
		request := locationRequest{Latitude: 0, Longitude: known.written}
		found := request.check(time.Now(), &problems)
		if len(problems) > 0 || exact(found.longitude) != known.shown {
			t.Errorf("%v: %s %v", known.written, exact(found.longitude), problems)
		}
	}
	if storedCoordinate(1.5) != "1.500000" || storedCoordinate(nil) != nil {
		t.Error("stored coordinates have six decimals")
	}
}

func inboxTask(id string, priority string, due *time.Time, amount string) inboxItem {
	item := inboxItem{activity: &activity{due: due}}
	item.ID, item.Priority = id, priority
	if amount != "" {
		value := decimal.RequireFromString(amount)
		item.deal = &linkedDeal{value: &value}
	}
	return item
}

func TestInboxOrder(t *testing.T) {
	early, late := at(t, "2026-01-01 08:00"), at(t, "2026-01-02 08:00")
	items := []inboxItem{inboxTask("a", "low", nil, "10"), inboxTask("b", "urgent", &late, ""), inboxTask("c", "normal", &early, "20.5"), inboxTask("d", "urgent", &early, "20.5")}
	for order, wanted := range map[string]string{"due": "cdba", "priority": "dbca", "value": "cdab"} {
		sorted := slices.Clone(items)
		slices.SortStableFunc(sorted, func(left, right inboxItem) int { return left.compare(&right, order) })
		found := ""
		for index := range sorted {
			found += sorted[index].ID
		}
		if found != wanted {
			t.Errorf("%s: %s instead of %s", order, found, wanted)
		}
	}
}

func TestInboxGroups(t *testing.T) {
	now, tomorrow := at(t, "2026-01-01 12:00"), at(t, "2026-01-02 00:00")
	for moment, group := range map[string]string{"2026-01-01 11:59": "overdue", "2026-01-01 12:00": "today", "2026-01-02 00:00": "upcoming"} {
		due := at(t, moment)
		if found := groupOf(&due, now, tomorrow); found != group {
			t.Errorf("%s: %s", moment, found)
		}
	}
	if groupOf(nil, now, tomorrow) != "no_due" {
		t.Error("tasks without a due date have their own group")
	}
}

func TestTheBestDealIsThePrimaryOrTheMostValuable(t *testing.T) {
	small, large := decimal.NewFromInt(1), decimal.NewFromInt(2)
	known := map[string]*linkedDeal{"a": {ID: "a", value: &small}, "b": {ID: "b", value: &large}, "c": {ID: "c", value: &large}, "d": {ID: "d"}}
	if bestDeal([]string{"a", "b"}, known, true).ID != "a" || bestDeal([]string{"d", "c", "b", "a"}, known, false).ID != "b" || bestDeal([]string{"x"}, known, true) != nil {
		t.Error("wrong deal")
	}
}

func TestAutomaticTasksAreCreatedOnce(t *testing.T) {
	const run = "01900000-0000-7000-8000-000000000001"
	first, err := automaticID(run, "one")
	again, _ := automaticID(run, "one")
	other, _ := automaticID(run, "two")
	if err != nil || first != again || first == other || first[:13] != run[:13] || first[14] != '7' {
		t.Error(first, again, other, err)
	}
	if _, err := automaticID("x", "one"); err == nil {
		t.Error("the run must be a UUID")
	}
}

func TestMeetingsFromTheCalendar(t *testing.T) {
	start := at(t, "2026-01-01 08:00")
	end := start.Add(90*time.Minute + 30*time.Second)
	values := meetingValues(&remote_calendar.RemoteEvent{Title: " ", Start: &start, End: &end, Description: " pauta "})
	if values[titleField] != "(sem título)" || values[durationField] != int64(90) || values[descriptionField] != "pauta" {
		t.Error(values)
	}
	if values = meetingValues(&remote_calendar.RemoteEvent{Title: "a", Start: &start}); values[durationField] != int64(usualMeeting) || values[descriptionField] != nil {
		t.Error(values)
	}
	meeting := activity{due: &start}
	if event := meeting.remote(); event.End.Sub(event.Start) != usualMeeting*time.Minute {
		t.Error(event)
	}
	if (&activity{}).remote() != nil {
		t.Error("a task without a due date is not a meeting")
	}
}

func TestAttachedDataIsShortened(t *testing.T) {
	short := capped(map[string]any{"phone_number": "1", "summary": string(make([]rune, 2000)), "nested": []any{map[string]any{"url": "x", "ok": true}}}).(map[string]any)
	if _, shown := short["phone_number"]; shown || len([]rune(short["summary"].(string))) != contextAttached+1 {
		t.Error("personal data must be left out and long text cut")
	}
	if nested := short["nested"].([]any)[0].(map[string]any); len(nested) != 1 {
		t.Error(nested)
	}
}

func TestChangesNameLinksAndReminders(t *testing.T) {
	minutes := 10
	known := &details{}
	changes := known.describe(nil, &state{}, &state{reminder: &minutes})
	if len(changes) != 1 || changes[0].Field != reminderField || changes[0].New != 10 {
		t.Error(changes)
	}
	if known.coordinates(record.Values{})[placeFields[0]] != nil {
		t.Error("no place, no coordinates")
	}
}

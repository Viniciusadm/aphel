package outgoing

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"aphel/change"
)

func TestEventsWithoutARecordLoseTheirSecrets(t *testing.T) {
	event := &change.Event{Record: &change.Ref{Type: "a.b", ID: "9"}}
	data := ownPayload(event, map[string]any{"name": "x", "access_token": "t", "Password": "p", "client_secret": "s"})
	if !reflect.DeepEqual(data, map[string]any{"name": "x", "id": "9"}) {
		t.Error(data)
	}
	if data := ownPayload(event, map[string]any{"id": "1"}); data["id"] != "1" {
		t.Error(data)
	}
}

func TestPreviousValues(t *testing.T) {
	content := map[string]any{
		"changes": []any{map[string]any{"field": "name", "old": "a"}, map[string]any{"old": "b"}, "x"}, "old": 1.0, "from": "s1",
	}
	for _, one := range []struct {
		declared *change.Previous
		expected map[string]any
	}{
		{nil, map[string]any{}}, {&change.Previous{Changes: true}, map[string]any{"name": "a"}}, {&change.Previous{Field: "amount"}, map[string]any{"amount": 1.0}},
		{&change.Previous{Field: "stage_id", From: "from"}, map[string]any{"stage_id": "s1"}}, {&change.Previous{Fields: map[string]string{"stage": "from"}}, map[string]any{"stage": "s1"}},
	} {
		if previous := previousOf(one.declared, content); !maps.Equal(previous, one.expected) {
			t.Error(previous)
		}
	}
}

func TestRetriesWaitLongerAndStopGrowing(t *testing.T) {
	if retryAfter(0) != retryDelays[0] || retryAfter(1) != retryDelays[0] || retryAfter(2) != retryDelays[1] || retryAfter(99) != retryDelays[len(retryDelays)-1] {
		t.Error("the delays are out of order")
	}
	if !slices.IsSorted(retryDelays[:]) {
		t.Error(retryDelays)
	}
}

func TestSettingsAreChecked(t *testing.T) {
	if problems := (Configuration{}).Check(map[string]any{}); problems != nil {
		t.Error(problems)
	}
	_, usual := (Configuration{}).Default()
	if problems := (Configuration{}).Check(map[string]any{settingsKey: usual}); len(problems) != 0 {
		t.Error(problems)
	}
	problems := (Configuration{}).Check(map[string]any{settingsKey: map[string]any{"timeout_secs": 121, "disable_after_failures": 0, "retention_days": 3651}})
	if len(problems) != 3 || problems[0].Field != settingsKey+".timeout_secs" {
		t.Error(problems)
	}
	if problems := (Configuration{}).Check(map[string]any{settingsKey: "x"}); len(problems) != 1 {
		t.Error(problems)
	}
}

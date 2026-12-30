package followers

import (
	"encoding/json"
	"strings"
	"testing"

	"aphel/change"
	"aphel/contracts/followers"
	"aphel/contracts/notifications"
	"aphel/field"
	"aphel/mail"
)

func TestDisplayedValues(t *testing.T) {
	choice := &field.Definition{Options: []field.Option{{Value: "a", Label: "Alfa"}}}
	for expected, value := range map[string]any{
		"—": nil, "Alfa": "a", "true": true, "12.5": json.Number("12.5"), "Alfa, —": []any{"a", ""}, "Ana": map[string]any{"display_name": "Ana"},
		`{"x":1}`: map[string]any{"x": 1}, strings.Repeat("é", 80) + "…": strings.Repeat("é", 81),
	} {
		if shown := display(value, choice); shown != expected {
			t.Errorf("%s != %s", shown, expected)
		}
	}
}

func TestSensitiveChangesHideTheirValues(t *testing.T) {
	item, line := describe(change.Field{Field: "salary", Old: 1, New: 2}, &field.Definition{Label: "Salário", Sensitive: true})
	if line != "Salário" || item.Old != "[redacted]" || item.New != "[redacted]" {
		t.Error(item, line)
	}
	if _, line := describe(change.Field{Field: "x", Old: nil, New: "b"}, nil); line != "x: — → b" {
		t.Error(line)
	}
}

func TestSignalsAreChecked(t *testing.T) {
	first, second := change.Ref{Type: "a", ID: "1"}, change.Ref{Type: "b", ID: "2"}
	signal := &followers.Followed{Targets: []change.Ref{second, first, second}}
	if err := checkSignal(signal); err != nil || len(signal.Targets) != 2 || signal.Targets[0] != first {
		t.Error(signal.Targets, err)
	}
	signal.BodyField = &followers.BodyField{Record: change.Ref{Type: "c", ID: "3"}}
	if checkSignal(signal) == nil {
		t.Error("a body from a record that was not required was accepted")
	}
}

func TestHeadlineNamesWhoChanged(t *testing.T) {
	view := &notifications.View{Kind: activityKind, Data: map[string]any{"headline": map[string]any{"en": "{{actor}} did", "pt-BR": "{{actor}} fez"}}}
	if text, ok := headline(view, "Ana", mail.Portuguese); !ok || text != "Ana fez" {
		t.Error(text)
	}
	if _, ok := headline(&notifications.View{Kind: "other"}, "Ana", mail.English); ok {
		t.Error("another kind got the text")
	}
}

func TestChangesKeepTheWholePath(t *testing.T) {
	if found := changesIn(json.RawMessage(`{"changes":[{"field":"custom_fields.a","old":1},{"old":2}]}`)); len(found) != 1 || found[0].Field != "custom_fields.a" {
		t.Error(found)
	}
}

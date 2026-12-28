package privacy

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/privacy"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/record"
	"aphel/records"
	"aphel/redaction"
)

func person() *record.Entity {
	return &record.Entity{
		Type: "people.person", Table: "people", Title: "name", OwnerColumn: "owner_id", FreeText: []string{"notes"}, Traits: contract.Protects("code"),
		Fields: []record.Field{
			{Key: "name", Type: field.Text, Required: true}, {Key: "email", Type: field.Email}, {Key: "code", Type: field.Text},
			{Key: "owner_id", Type: field.User}, {Key: "born", Type: field.Date, Required: true}, {Key: "created_at", Type: field.DateTime, ReadOnly: true}, {Key: "notes", Type: field.LongText},
		},
	}
}

func known(entity *record.Entity, keys ...string) []*fields.Resolved {
	found := []*fields.Resolved{{Definition: &field.Definition{ID: "9", Key: "cpf", Label: "CPF", Type: field.Text, Personal: true, Sensitive: true}}}
	for _, key := range keys {
		system := entity.Field(key)
		found = append(found, &fields.Resolved{Definition: &field.Definition{Key: key, Label: key, Type: system.Type, System: true, Personal: true}, System: system})
	}
	return found
}

func TestSubjectsAreRecognized(t *testing.T) {
	for term, expected := range map[string]redaction.Subject{
		" Ana@X.com ":        {Kind: redaction.Email, Email: "ana@x.com"},
		"ana@":               {Kind: redaction.Email, Email: "ana@"},
		"(11) 98765-4321":    {Kind: redaction.Phone, Phone: "+5511987654321", Digits: "11987654321"},
		"12.345.678/0001-90": {Kind: redaction.Document, Digits: "12345678000190"},
		"12345":              {Kind: redaction.Text, Text: "12345"},
		"Ana Souza":          {Kind: redaction.Text, Text: "Ana Souza"},
	} {
		found, err := parseSubject(term)
		if err != nil || *found != expected {
			t.Errorf("%q: %+v %v", term, found, err)
		}
	}
	for _, term := range []string{" ab ", strings.Repeat("a", 256)} {
		if _, err := parseSubject(term); !fault.Is(err, codeInvalidTerm) {
			t.Error(term, err)
		}
	}
}

func TestAnonymizingKeepsProtectedAndRequiredValues(t *testing.T) {
	entity := person()
	keys, values := assignments(entity, known(entity, "name", "email", "code", "owner_id", "born", "created_at", "notes"))
	mark := redaction.Mark
	expected := []records.Assignment{{Column: "name", Value: &mark}, {Column: "email"}, {Column: "notes"}}
	if !slices.Equal(keys, []string{"name", "email", "notes"}) || !reflect.DeepEqual(values, expected) {
		t.Error(keys, values)
	}
}

func TestRedactionGathersPersonalValues(t *testing.T) {
	entity := person()
	inspected := &records.Inspected{Snapshot: &record.Snapshot{
		Values: record.Values{"name": "Ana Souza", "email": "ana@x.com", "code": "keepme", "notes": "secret note"},
		Custom: record.Values{"cpf": "123.456.789-09"},
	}}
	values := redactionOf(entity, inspected, known(entity, "name", "email", "code")).Values()
	for _, wanted := range []string{"ana souza", "ana@x.com", "123.456.789-09", "secret note"} {
		if !slices.Contains(values, wanted) {
			t.Error(wanted, "is missing in", values)
		}
	}
	if slices.Contains(values, "keepme") {
		t.Error("protected values must stay")
	}
}

func TestTargetsAreTidyAndRoundTrip(t *testing.T) {
	wanted := &targets{
		records: []change.Ref{{Type: "b.b", ID: "2"}, {Type: "a.a", ID: "3"}, {Type: "b.b", ID: "2"}},
		items:   []contract.Target{{Source: "notes", ID: "2"}, {Source: "notes", ID: "1"}, {Source: "notes", ID: "2"}},
	}
	wanted.tidy()
	written, err := json.Marshal(wanted)
	var saved targets
	if err == nil {
		err = json.Unmarshal(written, &saved)
	}
	if err != nil || saved.count() != 4 || !reflect.DeepEqual(saved, *wanted) || !slices.Equal(saved.of("notes"), []string{"1", "2"}) {
		t.Error(string(written), err)
	}
	if !strings.Contains(string(written), `{"record_type":"a.a","id":"3"}`) {
		t.Error(string(written))
	}
}

func TestPreviewsExpire(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	at := func(before time.Duration) *clock.Moment { return &clock.Moment{Time: now.Add(-before)} }
	for _, one := range []struct {
		previewed *clock.Moment
		updated   time.Duration
		fresh     bool
	}{{nil, 0, false}, {at(time.Hour), 2 * time.Hour, true}, {at(61 * time.Minute), 2 * time.Hour, false}, {at(30 * time.Minute), 10 * time.Minute, false}} {
		checked := &policy{PreviewedAt: one.previewed, UpdatedAt: *at(one.updated)}
		if checked.fresh(now) != one.fresh {
			t.Errorf("%+v", one)
		}
	}
	if threshold := (&policy{ThresholdDays: 10}).threshold(now); threshold.Day() != 31 {
		t.Error(threshold)
	}
}

func TestOnlyLastingProblemsEndARequest(t *testing.T) {
	for _, one := range []struct {
		err       error
		permanent bool
	}{
		{errors.New("connection lost"), false}, {fault.New(fault.Internal, "", "x"), false}, {fault.New(fault.Configuration, "", "x"), false},
		{fault.New(fault.Validation, "", "x"), true}, {fault.New(fault.Conflict, "busy", "x"), true}, {fault.New(fault.NotFound, "", "x"), true},
	} {
		if permanent(one.err) != one.permanent {
			t.Error(one.err)
		}
	}
}

func TestAnswersOfExternalSourcesAreCounted(t *testing.T) {
	for _, one := range []struct {
		data     any
		affected int
	}{{map[string]any{"affected": 3.0}, 3}, {map[string]any{"affected": json.Number("4")}, 4}, {map[string]any{"affected": -1.0}, 0}, {nil, 0}, {[]any{}, 0}} {
		if affectedIn(one.data) != one.affected {
			t.Error(one)
		}
	}
}

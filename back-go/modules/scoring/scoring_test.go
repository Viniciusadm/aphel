package scoring

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"aphel/change"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/query"
)

const (
	one = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e81"
	two = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e82"
)

func fieldsOf(problems fault.Problems) (found []string) {
	for _, problem := range problems {
		found = append(found, problem.Field)
	}
	return found
}

func TestCriteriaAreCheckedOneByOne(t *testing.T) {
	filter := map[string]any{"field": "score", "operator": "gte", "value": 1.0}
	var problems fault.Problems
	built := buildCriteria([]draft{
		{Label: " Abriu ", Kind: "behavior", Signal: new("email_opened"), Points: 5, MaxPoints: new(int64(20)), DecayDays: new(int64(30))},
		{Label: "Abriu", Kind: "behavior", Signal: new("email_opened"), Points: -5},
		{Label: "Perfil", Kind: "profile", Filter: filter, Points: 10, Signal: new("email_opened")},
		{Key: new("abriu_3"), Label: "", Kind: "behavior", Filter: filter, Signal: new("zz"), Points: 0, MaxPoints: new(int64(0)), DecayDays: new(int64(9999))},
		{Label: "x", Kind: "zz", Points: 1},
		{Key: new("1x"), Label: "x", Kind: "profile", Filter: "x", Points: 1},
	}, []Criterion{{ID: one, Key: "abriu"}}, &problems)
	if len(built) != 3 || built[0].ID != one || built[0].Key != "abriu" || built[1].Key != "abriu_2" || built[0].Label != "Abriu" {
		t.Errorf("%+v", built)
	}
	expected := []string{
		"criteria.2.kind", "criteria.2.filter", "criteria.3.label", "criteria.3.points", "criteria.3.filter", "criteria.3.signal", "criteria.3.max_points",
		"criteria.3.decay_days", "criteria.4.kind", "criteria.5.key", "criteria.5.filter",
	}
	if found := fieldsOf(problems); !slices.Equal(found, expected) {
		t.Errorf("%v", found)
	}
}

func sample() *Model {
	return &Model{ID: one, Key: "lead", Warm: 10, Hot: 20, Criteria: []Criterion{
		{ID: "a", Key: "a", Kind: profile, Points: 8, Filter: query.Where("source", "eq", "site")},
		{ID: "b", Key: "b", Kind: behavior, Points: 10, Signal: new(emailOpened), MaxPoints: new(int32(15)), DecayDays: new(int32(10))},
		{ID: "c", Key: "c", Kind: behavior, Points: -4, Signal: new(emailClicked), MaxPoints: new(int32(6)), DecayDays: new(int32(4))},
	}}
}

func TestPointsDecayAndStopAtTheCap(t *testing.T) {
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	ago := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	model := sample()
	found := model.calculate(two, map[string]bool{"a": true}, []occurrence{{two, emailOpened, ago(5)}, {two, emailOpened, ago(20)}, {two, emailClicked, now}, {two, emailClicked, ago(-3)}}, now)
	if found.score != 7 || found.band != cold || len(found.explanation) != 3 || found.explanation[1].Points != 5 || found.explanation[1].Occurrences != 1 || found.explanation[2].Points != -6 {
		t.Errorf("%+v", found)
	}
	capped := model.calculate(two, nil, []occurrence{{two, emailOpened, now}, {two, emailOpened, now}}, now)
	if capped.score != 15 || capped.band != warm {
		t.Errorf("%+v", capped)
	}
	if empty := model.calculate(two, nil, nil, now); !empty.blank() || empty.band != cold {
		t.Errorf("%+v", empty)
	}
	if since := model.since(now); since == nil || !since.Equal(ago(10)) {
		t.Errorf("%v", since)
	}
	model.Criteria[1].DecayDays = nil
	if since := model.since(now); since != nil {
		t.Errorf("%v", since)
	}
}

func happenedEvent(kind string, subject *change.Ref, payload string) *change.Event {
	return &change.Event{ID: "e1", Type: kind, Record: subject, Payload: json.RawMessage(payload)}
}

func TestSignalsOfEvents(t *testing.T) {
	person := &change.Ref{Type: "people.person", ID: one}
	cases := []struct {
		event   *change.Event
		signal  Signal
		source  string
		records int
	}{
		{happenedEvent("email.opened", person, `{"email_id":"m1"}`), emailOpened, "email_id:m1", 1},
		{happenedEvent("email.clicked", person, `{"email_id":7}`), emailClicked, "email_id:7", 1},
		{happenedEvent("email.received", person, `{"direction":"inbound"}`), emailReplied, "event:e1", 1},
		{happenedEvent("email.received", person, `{"direction":"inbound","kind":"bounce"}`), "", "", 0},
		{happenedEvent("email.received", person, `{"direction":"outbound"}`), "", "", 0},
		{happenedEvent("meeting.booked", nil, fmt.Sprintf(`{"contact_id":%q,"booking_id":"b"}`, two)), meetingBooked, "booking_id:b", 1},
		{happenedEvent("lead_form.submitted", person, fmt.Sprintf(`{"contact_id":%q}`, one)), formSubmitted, "event:e1", 1},
		{happenedEvent("call.logged", &change.Ref{Type: "tasks.task", ID: two}, fmt.Sprintf(`{"is_connected":true,"activity_id":"t","records":[{"record_type":"deals.deal","record_id":%q}]}`, one)), callConnected, "activity_id:t", 1},
		{happenedEvent("call.logged", person, `{"is_connected":false}`), "", "", 0},
		{happenedEvent("deal.created", person, `{}`), "", "", 0},
	}
	for _, known := range cases {
		found := hitOf(known.event)
		if known.records == 0 {
			if found != nil {
				t.Errorf("%s: %+v", known.event.Type, found)
			}
			continue
		}
		if found == nil || found.signal != known.signal || found.source != known.source || len(found.records) != known.records {
			t.Errorf("%s: %+v", known.event.Type, found)
		}
	}
}

func TestCompaniesThatAPersonLeftAndJoined(t *testing.T) {
	found := changedCompanies(json.RawMessage(fmt.Sprintf(`{"changes":[{"field":"company_id","old":%q,"new":%q},{"field":"name","old":%q}]}`, one, two, one)))
	if !slices.Equal(found, []string{one, two}) {
		t.Error(found)
	}
	if kind, action, known := lifecycleOf("projects.project.updated"); !known || kind != "projects.project" || action != "updated" {
		t.Error(kind, action, known)
	}
}

func TestTheBandTriggerNarrowsByItsOptions(t *testing.T) {
	spec := &automation.TriggerSpec{Type: bandEvent, Options: map[string]any{"band": "hot", "direction": "up"}}
	candidate := func(payload string) *automation.Candidate {
		return &automation.Candidate{Moment: automation.Moment{Payload: json.RawMessage(payload)}}
	}
	if !bandTrigger.Accepts(spec, candidate(`{"band":"hot","direction":"up","model_key":"x"}`)) || bandTrigger.Accepts(spec, candidate(`{"band":"warm","direction":"up"}`)) {
		t.Error("the options do not narrow the trigger")
	}
	wrong := &automation.TriggerSpec{Options: map[string]any{"band": "x", "direction": "y"}}
	if found := fieldsOf(bandTrigger.Check(wrong, nil)); !slices.Equal(found, []string{"trigger.band", "trigger.direction"}) {
		t.Error(found)
	}
}

func TestMergingAPackageKeepsWhatItDoesNotName(t *testing.T) {
	entry := &packageModel{Key: "lead", RecordType: "people.person", Name: " Novo ", Warm: 1, Hot: 2, Criteria: []packageCriterion{{Key: "b", Label: "B", Kind: "behavior", Signal: new("email_opened"), Points: 3}}}
	merged := entry.merged(sample(), two, time.Unix(0, 0))
	keys := []string{}
	for position, criterion := range merged.Criteria {
		keys = append(keys, criterion.Key)
		if criterion.Position != position {
			t.Errorf("%s is at %d", criterion.Key, criterion.Position)
		}
	}
	if merged.ID != one || merged.Name != "Novo" || !slices.Equal(keys, []string{"b", "a", "c"}) || merged.Criteria[0].ID != "b" {
		t.Errorf("%+v", merged)
	}
}

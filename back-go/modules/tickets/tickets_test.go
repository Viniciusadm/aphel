package tickets

import (
	"testing"

	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/record"
)

func TestNumberInTheSubject(t *testing.T) {
	for subject, expected := range map[string]int64{"Re: chamado #42": 42, "#7 e #8": 7, "# 42": 0, "nada": 0, "a #b #9": 0, "#99999999999999999999": 0} {
		if found := numberIn(subject); found != expected {
			t.Errorf("%q: %d", subject, found)
		}
	}
}

func TestStageMarks(t *testing.T) {
	for _, sample := range []struct {
		from, to workflow.Kind
		event    string
	}{
		{workflow.Open, workflow.Done, tickets.Resolved}, {"", workflow.Canceled, tickets.Canceled}, {workflow.Done, workflow.Open, tickets.Reopened},
		{workflow.Done, workflow.Done, ""}, {"", workflow.Open, ""}, {workflow.Canceled, workflow.Done, tickets.Resolved},
	} {
		if _, event := reached(sample.from, sample.to); event != sample.event {
			t.Errorf("%+v: %q", sample, event)
		}
	}
}

func TestCallers(t *testing.T) {
	const id = "0192f0c4-7d0e-7a8a-9f3e-3c2b1a0d9e8f"
	contact, other, written := crm.Contact, "deals.deal", id
	if values, known := (&call{RecordType: &contact, RecordID: &written}).caller(); !known || values[person] != id || values[company] != nil {
		t.Error(values)
	}
	if _, known := (&call{RecordType: &other, RecordID: &written}).caller(); known {
		t.Error("another kind of record")
	}
	if values, known := (&call{}).caller(); !known || values[person] != nil {
		t.Error(values)
	}
}

func TestCustomFieldsAreFlat(t *testing.T) {
	values := flat(record.Values{"subject": "a", "custom_fields": record.Values{"subject": "b", "region": "sul"}})
	if values["subject"] != "a" || values["region"] != "sul" || values["custom_fields"] != nil {
		t.Error(values)
	}
}

func TestNewOwner(t *testing.T) {
	payload := noticePayload{ticketEvent: ticketEvent{Changes: []change.Field{{Field: "subject", New: "x"}, {Field: owner, New: "u"}}}}
	if payload.newOwner() != "u" || !payload.changed(owner) || payload.changed(team) {
		t.Error("owner")
	}
	if (&noticePayload{ticketEvent: ticketEvent{Changes: []change.Field{{Field: owner}}}}).newOwner() != "" {
		t.Error("no owner")
	}
}

package scoring

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/booking"
	"aphel/contracts/email"
	"aphel/contracts/people"
	"aphel/contracts/tasks"
	"aphel/contracts/telephony"
)

const (
	formSubmittedEvent = "lead_form.submitted"
	longestSource      = 100
	companyField       = "company_id"
	purgedAction       = "purged"
	deletedAction      = "deleted"
)

type origin struct {
	signal  Signal
	source  string
	contact bool
}

var origins = map[string]origin{
	email.EventOpened:     {emailOpened, "email_id", false},
	email.EventClicked:    {emailClicked, "email_id", false},
	email.EventReceived:   {emailReplied, "email_id", false},
	booking.EventBooked:   {meetingBooked, "booking_id", true},
	formSubmittedEvent:    {formSubmitted, "submission_id", true},
	telephony.CallLogged:  {callConnected, "activity_id", false},
	telephony.CallUpdated: {callConnected, "activity_id", false},
}

type hit struct {
	signal  Signal
	source  string
	records []change.Ref
}

func text(payload map[string]any, key string) string {
	written, _ := payload[key].(string)
	return written
}

func sourceOf(payload map[string]any, key, event string) string {
	source := "event:" + event
	switch value := payload[key].(type) {
	case nil:
	case string:
		if value != "" {
			source = key + ":" + value
		}
	default:
		if content, err := json.Marshal(value); err == nil {
			source = key + ":" + string(content)
		}
	}
	if letters := []rune(source); len(letters) > longestSource {
		source = string(letters[:longestSource])
	}
	return source
}

func counts(event string, payload map[string]any) bool {
	switch event {
	case email.EventReceived:
		kind, given := payload["kind"].(string)
		return text(payload, "direction") == "inbound" && (!given || kind == "message")
	case telephony.CallLogged, telephony.CallUpdated:
		connected, _ := payload["is_connected"].(bool)
		return connected
	}
	return true
}

func hitOf(event *change.Event) *hit {
	known, signals := origins[event.Type]
	var payload map[string]any
	if !signals || json.Unmarshal(event.Payload, &payload) != nil || !counts(event.Type, payload) {
		return nil
	}
	found := &hit{signal: known.signal, source: sourceOf(payload, known.source, event.ID)}
	if event.Record != nil {
		found.add(event.Record.Type, event.Record.ID)
	}
	listed, _ := payload["records"].([]any)
	for _, one := range listed {
		if written, isObject := one.(map[string]any); isObject {
			found.add(text(written, "record_type"), text(written, "record_id"))
		}
	}
	if known.contact {
		found.add(people.Record, text(payload, "contact_id"))
	}
	if len(found.records) == 0 {
		return nil
	}
	return found
}

func (h *hit) add(kind, written string) {
	id, valid := clock.ParseID(written)
	subject := change.Ref{Type: kind, ID: id}
	if valid && kind != "" && kind != tasks.Record && !slices.Contains(h.records, subject) {
		h.records = append(h.records, subject)
	}
}

var lifecycle = []string{"created", "updated", "restored", deletedAction, purgedAction}

func lifecycleOf(event string) (kind, action string, known bool) {
	place := strings.LastIndex(event, ".")
	if place < 0 || !slices.Contains(lifecycle, event[place+1:]) {
		return "", "", false
	}
	return event[:place], event[place+1:], true
}

func follows(ctx context.Context, event string) bool {
	if _, signals := origins[event]; signals {
		return true
	}
	kind, _, known := lifecycleOf(event)
	if !known {
		return false
	}
	subject, err := scored(ctx)
	return err == nil && subject(kind)
}

func changedCompanies(content json.RawMessage) (found []string) {
	var written struct {
		Changes []change.Field `json:"changes"`
	}
	if json.Unmarshal(content, &written) != nil {
		return nil
	}
	for _, changed := range written.Changes {
		if changed.Field != companyField {
			continue
		}
		for _, side := range []any{changed.Old, changed.New} {
			value, _ := side.(string)
			if id, valid := clock.ParseID(value); valid {
				found = append(found, id)
			}
		}
	}
	return found
}

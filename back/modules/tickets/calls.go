package tickets

import (
	"context"
	"encoding/json"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aifields"
	"aphel/contracts/crm"
	"aphel/contracts/telephony"
	"aphel/contracts/tickets"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

const createFromCalls = "create_from_calls"

type call struct {
	Direction  string  `json:"direction"`
	ActivityID string  `json:"activity_id"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	Transcript *string `json:"transcript"`
}

func consumeCall(ctx context.Context, event change.Event) error {
	var logged call
	if err := json.Unmarshal(event.Payload, &logged); err != nil {
		return err
	}
	ctx = desk.AsSystem(ctx)
	if event.Type == telephony.CallTranscribed {
		return logged.transcribed(ctx)
	}
	return logged.open(ctx)
}

func callSubject(ctx context.Context) (string, error) {
	locale, err := desk.Locale(ctx)
	if strings.HasPrefix(locale, "en") {
		return "Incoming call", err
	}
	return "Ligação recebida", err
}

func (c *call) caller() (values record.Values, known bool) {
	values = record.Values{person: nil, company: nil}
	kind := written(c.RecordType)
	id, valid := clock.ParseID(written(c.RecordID))
	switch {
	case kind == "" || !valid:
	case kind == crm.Contact:
		values[person] = id
	case kind == crm.Company:
		values[company] = id
	default:
		return nil, false
	}
	return values, true
}

func (c *call) open(ctx context.Context) error {
	activity, valid := clock.ParseID(c.ActivityID)
	values, known := c.caller()
	if c.Direction != "inbound" || !valid || !known {
		return nil
	}
	settings, err := module.SettingsOf(ctx, tickets.Key)
	if err != nil || !settings.Flag(createFromCalls) {
		return err
	}
	if values["subject"], err = callSubject(ctx); err != nil {
		return err
	}
	values["channel"] = "phone"
	id, err := desk.Make(ctx, tickets.Ticket, values)
	if err != nil {
		return err
	}
	return desk.Change(ctx, crm.Activity, activity, record.Values{"record_type": tickets.Ticket, "record_id": id})
}

func (c *call) transcribed(ctx context.Context) error {
	id, valid := clock.ParseID(written(c.RecordID))
	transcript := written(c.Transcript)
	if written(c.RecordType) != tickets.Ticket || !valid || transcript == "" {
		return nil
	}
	current, err := desk.Load(ctx, tickets.Ticket, id)
	if err != nil || current == nil {
		return err
	}
	usual, err := callSubject(ctx)
	if err != nil {
		return err
	}
	changes := record.Values{}
	if desk.Text(current, "description") == "" {
		changes["description"] = transcript
	}
	if desk.Text(current, "subject") == usual {
		changes["subject"] = desk.FirstLine(transcript)
	}
	if len(changes) > 0 {
		if err := desk.Change(ctx, tickets.Ticket, id, changes); err != nil {
			return err
		}
	}
	if available, err := aifields.Fill.Available(ctx); err != nil || !available {
		return err
	}
	_, err = aifields.Fill.Call(ctx, aifields.FillRequest{Type: tickets.Ticket, ID: id, Text: &transcript})
	return err
}

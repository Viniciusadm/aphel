package sequences

import (
	"context"
	"encoding/json"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/booking"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/email"
	"aphel/database"
	"aphel/module"
)

const contactDeleted = "contact.deleted"

type happened struct {
	Direction   string `json:"direction"`
	Kind        string `json:"kind"`
	ThreadID    string `json:"thread_id"`
	EmailID     string `json:"email_id"`
	ContactID   string `json:"contact_id"`
	ObjectionID string `json:"objection_id"`
}

func follow(ctx context.Context, event change.Event) error {
	var about happened
	_ = json.Unmarshal(event.Payload, &about)
	switch event.Type {
	case email.EventReceived:
		if about.Direction != "inbound" || about.Kind != "message" {
			return nil
		}
		return leaveAfterMessage(ctx, &event, "replied_at", "thread_id", about.ThreadID, replied)
	case email.EventBounced:
		return leaveAfterMessage(ctx, &event, "bounced_at", "email_id", about.EmailID, bounced)
	case email.EventOpened:
		id, valid := clock.ParseID(about.EmailID)
		if !valid {
			return nil
		}
		return markOpened(ctx, id, event.OccurredAt, clock.Now())
	case booking.EventBooked:
		if id, valid := clock.ParseID(about.ContactID); valid {
			return leaveAll(ctx, []string{id}, nil, meetingBooked)
		}
		return leaveAll(ctx, subjectOf(&event, ""), nil, meetingBooked)
	case deals.Won:
		return leaveWithDeal(ctx, &event, dealWon)
	case deals.Lost:
		return leaveWithDeal(ctx, &event, dealLost)
	case contactDeleted:
		return leaveAll(ctx, subjectOf(&event, crm.Contact), nil, contactGone)
	case email.EventObjectionAdded:
		return leaveObjecting(ctx, about.ObjectionID)
	}
	return nil
}

func subjectOf(event *change.Event, kind string) []string {
	if event.Record == nil || kind != "" && event.Record.Type != kind {
		return nil
	}
	return []string{event.Record.ID}
}

func leaveAfterMessage(ctx context.Context, event *change.Event, moment, column, written string, reason exitReason) error {
	var reached []string
	if id, valid := clock.ParseID(written); valid {
		var err error
		if reached, err = markSent(ctx, moment, column, id, event.OccurredAt, clock.Now()); err != nil {
			return err
		}
	}
	return leaveAll(ctx, subjectOf(event, ""), reached, reason)
}

func leaveWithDeal(ctx context.Context, event *change.Event, reason exitReason) error {
	lifecycle, found, err := module.Provider[deals.Lifecycle](ctx)
	if err != nil || !found {
		return err
	}
	for _, id := range subjectOf(event, crm.Deal) {
		people, err := lifecycle.People(ctx, id)
		if err != nil {
			return err
		}
		return leaveAll(ctx, people, nil, reason)
	}
	return nil
}

func leaveObjecting(ctx context.Context, written string) error {
	id, valid := clock.ParseID(written)
	reader, found, err := module.Provider[email.AutomationReader](ctx)
	if err != nil || !found || !valid {
		return err
	}
	hash, err := reader.ObjectionHash(ctx, id)
	if err != nil || hash == nil {
		return err
	}
	live, err := liveContacts(ctx)
	if err != nil {
		return err
	}
	var objecting []string
	for kind, ids := range live {
		contacts, err := findContacts(ctx, kind, ids)
		if err != nil {
			return err
		}
		for id, one := range contacts {
			if one.email != nil && email.AddressHash(*one.email) == *hash {
				objecting = append(objecting, id)
			}
		}
	}
	return leaveAll(ctx, objecting, nil, objection)
}

func leaveAll(ctx context.Context, contacts, enrollments []string, reason exitReason) error {
	live, err := liveOf(ctx, contacts)
	if err != nil {
		return err
	}
	if live = append(live, enrollments...); len(live) == 0 {
		return nil
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error { return exitIn(ctx, tx, live, reason, clock.Now()) })
}

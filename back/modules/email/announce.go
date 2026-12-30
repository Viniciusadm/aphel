package email

import (
	"context"

	"aphel/change"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	eventSent     = "email.sent"
	eventLinked   = "email_thread.linked"
	eventUnlinked = "email_thread.unlinked"
)

var systemActor = change.Actor{Kind: "system"}

func transact(ctx context.Context, work func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func announce(ctx context.Context, tx *database.Tx, event string, payload any, audited *change.Ref, changes []change.Field) error {
	if err := change.Publish(ctx, tx, change.Mutation{Type: event, Payload: payload}); err != nil {
		return err
	}
	return change.Audit(ctx, tx, change.Mutation{Record: audited, Type: event, Changes: changes})
}

func (m *Message) ref() *change.Ref { return &change.Ref{Type: messageType, ID: m.ID} }

type happening struct {
	message    *Message
	ownerID    string
	visibility Visibility
	records    []change.Ref
	isReply    bool
	extra      map[string]any
}

func (h *happening) publish(ctx context.Context, tx *database.Tx, event string) error {
	records := make([]map[string]any, len(h.records))
	for index, subject := range h.records {
		records[index] = map[string]any{"record_type": subject.Type, "record_id": subject.ID}
	}
	payload := map[string]any{
		"mailbox_id": h.message.mailboxID, "thread_id": h.message.ThreadID, "email_id": h.message.ID, "owner_id": h.ownerID, "direction": h.message.Direction,
		"kind": h.message.Kind, "visibility": h.visibility, "is_reply": h.isReply, "records": records,
	}
	for key, value := range h.extra {
		payload[key] = value
	}
	if len(h.records) == 0 {
		return change.Publish(ctx, tx, change.Mutation{Type: event, Payload: payload})
	}
	for index := range h.records {
		if err := change.Publish(ctx, tx, change.Mutation{Record: &h.records[index], Type: event, Payload: payload}); err != nil {
			return err
		}
	}
	return nil
}

func happeningOf(ctx context.Context, message *Message, extra map[string]any) (*happening, error) {
	thread, err := findThread(ctx, message.ThreadID)
	if err != nil {
		return nil, err
	}
	if thread == nil {
		return nil, fault.New(fault.Internal, "", "e-mail thread disappeared")
	}
	if err := fillThreads(ctx, []*Thread{thread}); err != nil {
		return nil, err
	}
	found := &happening{message: message, ownerID: thread.Owner.ID, visibility: thread.Visibility, isReply: message.inReplyTo != nil, extra: extra}
	for index := range thread.Records {
		found.records = append(found.records, thread.Records[index].record())
	}
	return found, nil
}

func addressesOf(participants []Participant) []string {
	addresses := make([]string, len(participants))
	for index := range participants {
		addresses[index] = participants[index].Address
	}
	return addresses
}

func (m *Message) described() []change.Field {
	return []change.Field{
		{Field: "subject", New: m.Subject}, {Field: "to", New: addressesOf(m.with(toRole))}, {Field: "cc", New: addressesOf(m.with(ccRole))},
		{Field: "bcc_count", New: len(m.with(bccRole))}, {Field: "attachments", New: len(m.Attachments)}, {Field: "tracking", New: m.tracked},
	}
}

func isMessage(kind mailboxes.Kind) bool { return kind == mailboxes.Message }

package messaging

import (
	"context"

	"aphel/change"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/mailtext"
)

const (
	eventFailed        = "message.failed"
	eventStatusChanged = "message.status_changed"
	eventAssigned      = "conversation.assigned"
	eventStatus        = "conversation.status_changed"
	eventLinked        = "conversation.linked"
)

type link struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

func linksOf(subjects []change.Ref) []link {
	links := make([]link, len(subjects))
	for index, subject := range subjects {
		links[index] = link{subject.Type, subject.ID}
	}
	return links
}

func (f *conversation) payload() map[string]any {
	return map[string]any{
		"conversation_id": f.id, "channel_id": f.channelID, "peer": f.peer, "peer_name": f.peerName, "status": f.status, "assignee_user_id": f.assignee, "links": linksOf(f.links),
	}
}

func (m *message) payload(own *channel, found *conversation) map[string]any {
	return map[string]any{
		"conversation_id": found.id, "message_id": m.id, "channel_id": own.id, "channel_kind": own.kind, "channel_name": own.name, "direction": m.direction, "peer": found.peer,
		"peer_name": found.peerName, "subject": m.subject, "excerpt": mailtext.Truncate(mailtext.Reply(m.body), mailtext.ExcerptLength), "message_type": m.kind,
		"automatic": messaging.Automatic(m.kind), "status": m.status, "sent_by_user_id": m.sentBy, "sent_by_service": m.sentByService, "option_id": m.optionID,
		"assignee_user_id": found.assignee, "links": linksOf(found.links),
	}
}

func (f *conversation) publish(ctx context.Context, tx *database.Tx, event string, payload any) error {
	if len(f.links) == 0 {
		return change.Publish(ctx, tx, change.Mutation{Type: event, Payload: payload})
	}
	for index := range f.links {
		if err := change.Publish(ctx, tx, change.Mutation{Record: &f.links[index], Type: event, Payload: payload}); err != nil {
			return err
		}
	}
	return nil
}

func (f *conversation) announce(ctx context.Context, tx *database.Tx, event string, payload any, changes ...change.Field) error {
	if err := f.publish(ctx, tx, event, payload); err != nil {
		return err
	}
	audited := change.Mutation{Type: event, Changes: changes}
	if len(f.links) > 0 {
		audited.Record = &f.links[0]
	}
	return change.Audit(ctx, tx, audited)
}

func (f *conversation) identity() change.Field {
	return change.Field{Field: "conversation_id", New: f.id}
}

func (m *message) announce(ctx context.Context, tx *database.Tx, event string, own *channel, found *conversation, extra map[string]any) error {
	payload := m.payload(own, found)
	for key, value := range extra {
		payload[key] = value
	}
	return found.announce(ctx, tx, event, payload, found.identity(), change.Field{Field: "message_id", New: m.id}, change.Field{Field: "channel_id", New: own.id})
}

func (m *message) preview() *string {
	base := mailtext.Reply(m.body)
	if mailtext.SingleLine(m.body, 1) == "" {
		base = textOr(m.subject)
	}
	return optional(mailtext.SingleLine(base, mailtext.PreviewLength))
}

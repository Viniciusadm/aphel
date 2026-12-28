package bots

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"aphel/change"
	"aphel/channels"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/jobs"
)

const expireJob = "bots.expire"

type happened struct {
	ConversationID string       `json:"conversation_id"`
	MessageID      string       `json:"message_id"`
	Excerpt        string       `json:"excerpt"`
	OptionID       string       `json:"option_id"`
	Handler        string       `json:"handler"`
	SentBy         *string      `json:"sent_by_user_id"`
	Links          []change.Ref `json:"links"`
}

func follows(event string) bool {
	return event == messaging.EventReceived || event == messaging.EventSent || event == messaging.EventReleased
}

func (h *happened) first(record *change.Ref) bool {
	if record == nil || len(h.Links) == 0 {
		return record == nil && len(h.Links) == 0
	}
	return h.Links[0].ID == record.ID
}

func consume(ctx context.Context, event change.Event) error {
	var about happened
	_ = json.Unmarshal(event.Payload, &about)
	conversation, valid := clock.ParseID(about.ConversationID)
	if !valid || !about.first(event.Record) {
		return nil
	}
	ctx = acting(ctx, key)
	switch event.Type {
	case messaging.EventReceived:
		message, valid := clock.ParseID(about.MessageID)
		if !valid || about.Handler != key {
			return nil
		}
		return receive(ctx, &inbound{conversation, message, about.Excerpt, about.OptionID})
	case messaging.EventSent:
		if about.SentBy == nil {
			return nil
		}
		return endSession(ctx, conversation, released, true)
	}
	return endSession(ctx, conversation, released, false)
}

func expire(ctx context.Context, _ jobs.Reserved) error {
	ctx = acting(ctx, key)
	idle, err := expiredConversations(ctx, clock.Now())
	if err != nil {
		return err
	}
	for _, conversation := range idle {
		if err := endSession(ctx, conversation, expired, true); err != nil {
			slog.WarnContext(ctx, "bot session could not expire", "error", err, "conversation", conversation)
		}
	}
	return nil
}

func claims(ctx context.Context, request *messaging.Routing) (bool, error) {
	if slices.ContainsFunc(request.Links, func(link change.Ref) bool { return link.Type != crm.Contact && link.Type != crm.Company }) {
		return false, nil
	}
	channel, err := channels.Find(ctx, request.ChannelKind)
	if err != nil || channel != nil && channel.ContactKind == party.Email {
		return false, err
	}
	known, err := allFlows(ctx)
	return slices.ContainsFunc(known, func(one flow) bool { return one.serves(request.ChannelID) }), err
}

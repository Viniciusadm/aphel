package triage

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/tickets"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

type Received struct {
	Conversation string
	Subject      string
	Excerpt      string
	Channel      string
	Requester    string
	Sender       string
	SenderName   string
	MessageType  string
	Automatic    []string
	UnknownReply bool
}

func Pending(ctx context.Context, links []change.Ref) (bool, error) {
	for _, link := range links {
		if link.Type != tickets.Inbound {
			continue
		}
		found, err := desk.Load(ctx, tickets.Inbound, link.ID)
		if err != nil {
			return false, err
		}
		if slices.Contains([]string{classifying, resolving, Awaiting, notTicket}, desk.Text(found, "status")) {
			return true, nil
		}
	}
	return false, nil
}

func prefilter(ctx context.Context, sender string) (category, reason string, err error) {
	if sender == "" {
		return "", "", nil
	}
	verdict, err := verdictOn(ctx, patterns(sender))
	switch verdict {
	case block:
		return spam, blockedSender, err
	case allow:
		return request, allowedSender, err
	}
	return "", "", err
}

func routed(ctx context.Context, task string) ai.Gateway {
	gateway, err := ai.FindGateway(ctx)
	if err != nil {
		return nil
	}
	if ready, err := gateway.Routed(ctx, task); err != nil || !ready {
		return nil
	}
	return gateway
}

func Receive(ctx context.Context, received *Received) error {
	category, reason, err := prefilter(ctx, received.Sender)
	if err != nil {
		return err
	}
	machine := received.machine()
	asked := category == "" && routed(ctx, classifyTask) != nil
	if category == "" && !asked && machine != "" {
		category, reason = promotion, machine
	}
	reason = cmp.Or(reason, machine)
	if reason == "" && received.UnknownReply {
		reason = unknownReply
	}
	running, err := desk.Running(ctx, "tickets.triage")
	if err != nil {
		return err
	}
	id, err := desk.Make(running, tickets.Inbound, record.Values{
		"subject": received.Subject, "excerpt": received.Excerpt, "sender": desk.OrNil(strings.ToLower(received.Sender)),
		"sender_name": desk.OrNil(received.SenderName), "channel": received.Channel, "conversation_id": received.Conversation,
		"contact_id": desk.OrNil(received.Requester), "category": desk.OrNil(category), "reason": desk.OrNil(reason), "status": classifying,
	})
	if err != nil {
		return err
	}
	if err := desk.Link(ctx, received.Conversation, change.Ref{Type: tickets.Inbound, ID: id}); err != nil || asked {
		return err
	}
	if category != "" {
		return resolve(ctx, id, "")
	}
	return resolve(ctx, id, withoutAI)
}

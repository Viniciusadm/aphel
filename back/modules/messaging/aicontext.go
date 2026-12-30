package messaging

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"strings"

	"aphel/text"
)

const (
	mostContext        = 10
	longestContextBody = 4000
)

func clipped(body string) string {
	trimmed := strings.TrimSpace(body)
	if short := text.Cut(trimmed, longestContextBody); short != trimmed {
		return short + "…"
	}
	return trimmed
}

type contextMessage struct {
	Direction   string        `json:"direction"`
	From        string        `json:"from"`
	Address     string        `json:"address"`
	Subject     *string       `json:"subject"`
	At          clock.Instant `json:"at"`
	Body        string        `json:"body"`
	Attachments []string      `json:"attachments"`
}

var contextSource = &ai.ContextSource{
	Key:     "messaging.conversation",
	Applies: func(string) bool { return true },
	Sections: func(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
		if !request.Personal {
			return nil, nil
		}
		id, err := latestLinked(ctx, change.Ref{Type: request.Type, ID: request.ID})
		if err != nil || id == "" {
			return nil, err
		}
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		if scope.Has(canView) {
			if _, err := reachable(ctx, canView, id); err != nil {
				if fault.Is(err, codeConversationMissing) {
					return nil, nil
				}
				return nil, err
			}
		}
		written, err := recentlySpoken(ctx, id, mostContext)
		if err != nil || len(written) == 0 {
			return nil, err
		}
		shown := make([]contextMessage, len(written))
		for index, line := range written {
			shown[index] = contextMessage{
				Direction: "from_team", From: line.sender, Address: line.sender, Subject: line.subject, At: clock.Instant{Time: line.at}, Body: clipped(line.body),
				Attachments: append([]string{}, line.attachments...),
			}
			if line.direction == inbound {
				shown[index].Direction = "from_customer"
			}
			if line.senderName != nil {
				shown[index].From = *line.senderName
			}
		}
		return []ai.Section{{Key: "conversation", Data: map[string]any{"conversation_id": id, "messages": shown}}}, nil
	},
}

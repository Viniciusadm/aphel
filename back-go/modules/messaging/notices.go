package messaging

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/contracts/notifications"
	"aphel/contracts/party"
	"aphel/fault"
	"aphel/mail"
	"aphel/text"
)

const (
	noticeMessage     = "conversation_message"
	noticeAssigned    = "conversation_assigned"
	noticeTransferred = "conversation_transferred"

	longestNotice         = 200
	longestNoticeTemplate = 900
)

type staffNotices struct{}

func (staffNotices) channel(ctx context.Context) (*channel, error) {
	found, err := storedNoticeChannels(ctx)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	if err := withProviders(ctx, found...); err != nil {
		return nil, err
	}
	for _, one := range found {
		if one.enabled != nil && one.enabled.ContactKind == party.Phone {
			return one, nil
		}
	}
	return nil, nil
}

func (s staffNotices) Ready(ctx context.Context) (bool, error) {
	found, err := s.channel(ctx)
	return found != nil, err
}

func (s staffNotices) Send(ctx context.Context, to, title string, body, link *string) error {
	own, err := s.channel(ctx)
	if err != nil {
		return err
	}
	if own == nil {
		return fault.New(fault.Unavailable, codeNoNoticeChannel, "no messaging channel sends staff notifications")
	}
	connection, err := own.connection(ctx)
	if err != nil {
		return err
	}
	var parts []string
	for _, part := range []string{title, textOr(body), textOr(link)} {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	written := &messaging.Outgoing{
		To: to, Body: text.Cut(strings.Join(parts, "\n\n"), own.enabled.MaxBody()), MessageID: clock.NewID(), References: []string{},
		Content: messaging.Content{Type: messaging.TextContent},
	}
	if own.notices.Template != nil && own.notices.Language != nil {
		written.Content = messaging.Content{
			Type: messaging.TemplateContent, Name: *own.notices.Template, Language: *own.notices.Language,
			Parameters: []string{text.Cut(title, longestNotice), text.Cut(cmp.Or(textOr(body), "-"), longestNoticeTemplate), cmp.Or(textOr(link), "-")},
		}
	}
	if _, failure := own.enabled.Send(ctx, connection, written); failure != nil {
		problem := failureOf(failure)
		return fault.New(fault.Unavailable, problem.Code, problem.Message)
	}
	return nil
}

type noticed struct {
	Conversation string   `json:"conversation_id"`
	Peer         string   `json:"peer"`
	PeerName     *string  `json:"peer_name"`
	Subject      *string  `json:"subject"`
	Assignee     *string  `json:"assignee_user_id"`
	Excerpt      *string  `json:"excerpt"`
	Reason       *string  `json:"reason"`
	Notified     []string `json:"notify_user_ids"`
	Links        []link   `json:"links"`
}

func (n *noticed) title() string {
	for _, written := range []*string{n.PeerName, n.Subject, &n.Peer} {
		if strings.TrimSpace(textOr(written)) != "" {
			return *written
		}
	}
	return ""
}

func cutNotice(written *string) *string {
	if written == nil {
		return nil
	}
	short := text.Cut(*written, longestNotice)
	return &short
}

func conversationIntents(_ context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	var about noticed
	if err := json.Unmarshal(event.Payload, &about); err != nil {
		return nil, nil
	}
	if event.Record != nil && len(about.Links) > 0 && about.Links[0] != (link{event.Record.Type, event.Record.ID}) {
		return nil, nil
	}
	intent := func(recipient, kind string, body *string) notifications.Intent {
		return notifications.Intent{Recipient: recipient, Kind: kind, Title: about.title(), Body: body, Record: event.Record, DedupeKey: notifications.EventKey(event, kind)}
	}
	if event.Type == messaging.EventTransferred {
		var intents []notifications.Intent
		for _, user := range about.Notified {
			if event.Actor.ID != nil && *event.Actor.ID == user {
				continue
			}
			path, moved := "/messaging?conversation="+about.Conversation, intent(user, noticeTransferred, cutNotice(about.Reason))
			moved.Link = &path
			intents = append(intents, moved)
		}
		return intents, nil
	}
	if about.Assignee == nil {
		return nil, nil
	}
	if event.Type == eventAssigned {
		return []notifications.Intent{intent(*about.Assignee, noticeAssigned, nil)}, nil
	}
	return []notifications.Intent{intent(*about.Assignee, noticeMessage, cutNotice(about.Excerpt))}, nil
}

var noticeSource = &notifications.Source{
	Key: "messaging.conversations",
	Accepts: func(event string) bool {
		return slices.Contains([]string{messaging.EventReceived, eventAssigned, messaging.EventTransferred}, event)
	},
	Intents: conversationIntents,
}

var noticeTexts = &notifications.Texts{
	Headline: func(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
		switch view.Kind {
		case noticeMessage:
			return locale.Pick("Nova mensagem numa conversa sua", "New message in one of your conversations"), true
		case noticeAssigned:
			return actor + locale.Pick(" atribuiu uma conversa a você", " assigned you a conversation"), true
		case noticeTransferred:
			return actor + locale.Pick(" transferiu uma conversa para a sua equipe", " transferred a conversation to your team"), true
		}
		return "", false
	},
}

func noticeKind(kind string) notifications.Definition {
	return notifications.Definition{Kind: kind, PushByDefault: true}
}

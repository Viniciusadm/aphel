package messaging

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"aphel/change"
	"aphel/module"
)

const (
	EventReceived    = "message.received"
	EventSent        = "message.sent"
	EventReleased    = "conversation.released"
	EventTransferred = "conversation.transferred"

	HandlerKey       = "handler"
	ReplyNotExpected = "reply_not_expected"
)

type SentReply struct {
	Body string
	At   time.Time
}

type RecordReplies interface {
	DeliveredTo(ctx context.Context, subject change.Ref, contactID string, since time.Time) ([]SentReply, error)
}

type ConversationLinks interface {
	Link(ctx context.Context, conversationID string, subject change.Ref) (bool, error)
}

type ConversationOwner string

func OwnsConversations(ctx context.Context, kind string) (bool, error) {
	owners, err := module.Extensions[ConversationOwner](ctx)
	for _, owner := range owners {
		if string(owner) == kind {
			return true, nil
		}
	}
	return false, err
}

type Routing struct {
	ConversationID string
	ChannelID      string
	ChannelKind    string
	Links          []change.Ref
	Reopened       bool
	New            bool
}

type Router struct {
	Key    string
	Claims func(ctx context.Context, request *Routing) (bool, error)
}

type SilentConversations func(ctx context.Context, conversationID string) (bool, error)

type SenderRules struct {
	Blocked []string
	Allowed []string
}

type BlockedSenders func(ctx context.Context) (SenderRules, error)

func senderMatches(sender, pattern string) bool {
	domain, whole := strings.CutPrefix(pattern, "@")
	if !whole {
		return sender == pattern
	}
	at := strings.LastIndex(sender, "@")
	return at >= 0 && sender[at+1:] == domain
}

func (r SenderRules) Blocks(sender string) bool {
	sender = strings.ToLower(strings.TrimSpace(sender))
	rank := func(patterns []string) int {
		longest := 0
		for _, pattern := range patterns {
			if senderMatches(sender, pattern) {
				longest = max(longest, len(pattern))
			}
		}
		return longest
	}
	return rank(r.Blocked) > rank(r.Allowed)
}

func FindSenderRules(ctx context.Context) (SenderRules, error) {
	var rules SenderRules
	sources, err := module.Extensions[BlockedSenders](ctx)
	if err != nil {
		return rules, err
	}
	for _, source := range sources {
		found, err := source(ctx)
		if err != nil {
			slog.WarnContext(ctx, "blocked sender rules unavailable", "error", err)
			continue
		}
		rules.Blocked, rules.Allowed = append(rules.Blocked, found.Blocked...), append(rules.Allowed, found.Allowed...)
	}
	for _, patterns := range [][]string{rules.Blocked, rules.Allowed} {
		for index, pattern := range patterns {
			patterns[index] = strings.ToLower(strings.TrimSpace(pattern))
		}
	}
	return rules, nil
}

type TranscriptLine struct {
	Inbound  bool
	Body     string
	OptionID *string
	At       time.Time
}

type ConversationFile struct {
	FileID   string
	Name     string
	MimeType string
	Size     *int64
}

type Received struct {
	Body      string
	QuoteLine *int
	At        time.Time
	Files     []string
}

type Conversation struct {
	ID          string
	ChannelID   string
	ChannelKind string
	PeerName    *string
	Handler     *string
	Links       []change.Ref
}

type Conversations interface {
	Conversation(ctx context.Context, id string) (*Conversation, error)
	Transcript(ctx context.Context, id string, limit int) ([]TranscriptLine, error)
	InboundFiles(ctx context.Context, id string) ([]ConversationFile, error)
	LatestFiles(ctx context.Context, id string) ([]ConversationFile, error)
	ReceivedSince(ctx context.Context, id string, since time.Time) ([]Received, error)
	Release(ctx context.Context, id, handler string, resolve bool) (bool, error)
}

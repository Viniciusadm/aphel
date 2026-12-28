package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mailtext"
	"aphel/module"
)

const (
	sendAttempts   = 5
	longestSubject = 500
)

type outgoing struct {
	body    string
	content messaging.Content
}

func (c *channel) windowOpen(found *conversation) bool {
	until := c.replyUntil(found)
	return c.window() == nil || until != nil && !until.Before(clock.Now())
}

func (c *channel) compose(ctx context.Context, found *conversation, body string, content messaging.Content) (*outgoing, error) {
	if !c.active {
		return nil, fault.New(fault.Conflict, codeChannelInactive, "the channel of this conversation is inactive")
	}
	provider, err := c.provider()
	if err != nil {
		return nil, err
	}
	if content.Type == "" {
		content.Type = messaging.TextContent
	}
	written := &outgoing{mailtext.Clean(body), content}
	if err := written.check(ctx, provider.Limits); err != nil {
		return nil, err
	}
	if most := provider.MaxBody(); utf8.RuneCountInString(written.body) > most {
		return nil, refused(codeInvalidReply, "the message is too long", fault.Violation{Field: "body", Message: fmt.Sprintf("a mensagem pode ter até %d caracteres", most)})
	}
	if window := provider.Window(); window != nil && content.Type != messaging.TemplateContent && !c.windowOpen(found) {
		return nil, fault.New(fault.Validation, window.Code, window.Message)
	}
	return written, nil
}

func queueReply(ctx context.Context, conversationID, body string, content messaging.Content) (*message, error) {
	found, err := storedConversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, noConversation()
	}
	return found.reply(ctx, body, content)
}

func (f *conversation) reply(ctx context.Context, body string, content messaging.Content) (*message, error) {
	own, err := findChannel(ctx, f.channelID)
	if err != nil {
		return nil, err
	}
	if own == nil {
		return nil, noChannel()
	}
	written, err := own.compose(ctx, f, body, content)
	if err != nil {
		return nil, err
	}
	return f.queue(ctx, own, written)
}

func (f *conversation) queue(ctx context.Context, own *channel, written *outgoing) (queued *message, err error) {
	if err := expectsReply(ctx, f.id); err != nil {
		return nil, err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := lockedConversation(ctx, tx, f.id)
		if err != nil {
			return err
		}
		if current == nil {
			return noConversation()
		}
		queued, err = current.append(ctx, tx, own, written)
		return err
	})
	return queued, err
}

func expectsReply(ctx context.Context, conversationID string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	if !scope.IsSystem() && scope.Automation() == "" && scope.Service == nil {
		return nil
	}
	sources, err := module.Extensions[messaging.SilentConversations](ctx)
	if err != nil {
		return err
	}
	for _, silent := range sources {
		quiet, err := silent(ctx, conversationID)
		if err != nil {
			return err
		}
		if quiet {
			return fault.New(fault.Conflict, messaging.ReplyNotExpected, "the sender of this notice expects no reply; only a person can write in this conversation")
		}
	}
	return nil
}

func (f *conversation) answerSubject() *string {
	if f.subject == nil || strings.HasPrefix(strings.ToLower(*f.subject), "re:") {
		return f.subject
	}
	subject := mailtext.Truncate("Re: "+*f.subject, longestSubject)
	return &subject
}

func (o *outgoing) message(scope *access.Scope, own *channel, found *conversation) (*message, error) {
	written := &message{
		id: clock.NewID(), conversationID: found.id, channelID: own.id, direction: outbound, sender: own.address(), body: o.body, kind: string(o.content.Type), status: queued,
		createdAt: clock.Now(),
	}
	if own.threaded() {
		written.subject = found.answerSubject()
	}
	if written.body == "" {
		written.body = previewOf(&o.content)
	}
	if !scope.IsSystem() && scope.Automation() == "" {
		written.sentBy = &scope.UserID
	}
	if scope.Service != nil {
		written.sentByService = &scope.Service.Kind
	}
	if o.content.Type == messaging.TextContent {
		return written, nil
	}
	content, err := json.Marshal(o.content)
	written.content = content
	return written, err
}

func (f *conversation) append(ctx context.Context, tx *database.Tx, own *channel, written *outgoing) (*message, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	added, err := written.message(scope, own, f)
	if err != nil {
		return nil, err
	}
	if _, err := insertMessage(ctx, tx, added); err != nil {
		return nil, err
	}
	f.lastMessageAt, f.preview, f.direction, f.unread = added.createdAt, added.preview(), &added.direction, 0
	if err := saveConversation(ctx, tx, f); err != nil {
		return nil, err
	}
	if _, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: sendKind, Payload: messageJob{added.id}, MaxAttempts: sendAttempts}); err != nil {
		return nil, err
	}
	return added, added.announce(ctx, tx, messaging.EventSent, own, f, nil)
}

func reply(ctx context.Context, conversationID string, request ReplyRequest) (*MessageItem, error) {
	if err := access.Require(ctx, canView); err != nil {
		return nil, err
	}
	found, err := reachable(ctx, canReply, conversationID)
	if err != nil {
		return nil, err
	}
	written, err := found.reply(ctx, request.Body, request.content())
	if err != nil {
		return nil, err
	}
	shown := written.shown(nil)
	return &shown, nil
}

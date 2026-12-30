package bots

import (
	"cmp"
	"context"
	"log/slog"
	"strings"

	"aphel/change"
	"aphel/contracts/agents"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/module"
	"aphel/organization"
	"aphel/text"
)

const (
	replyOperation = "messaging.reply"
	openOperation  = "tickets.open"

	describedLines = 20
	longestSubject = 150
	fewestWords    = 3
	unnamed        = "WhatsApp"
	handedOff      = "handoff"
)

func (t *turn) deliver(ctx context.Context) error {
	reply, err := module.RequireOperation(ctx, replyOperation)
	if err != nil {
		return err
	}
	for index := range t.outgoing {
		message := &t.outgoing[index]
		if _, err := reply.Send(ctx, map[string]any{"conversation_id": t.info.ID, "body": message.body, "content": message.content}); err != nil {
			return err
		}
	}
	switch t.session.Status {
	case active:
		return nil
	case handoff:
		if err := t.recordTicket(ctx); err != nil {
			return err
		}
	}
	_, err = t.inbox.Release(ctx, t.info.ID, key, t.session.Status == resolved)
	return err
}

func (t *turn) recordTicket(ctx context.Context) error {
	var ticket any
	if t.openTicket {
		var err error
		if ticket, err = t.open(ctx); err != nil {
			slog.WarnContext(ctx, "bot could not open the ticket on handoff", "error", err, "conversation", t.info.ID)
			ticket = nil
		}
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		return addStep(ctx, tx, t.session.ID, handedOff, nil, nil, map[string]any{"ticket": ticket})
	})
}

func (t *turn) open(ctx context.Context) (any, error) {
	party := partyOf(t.info)
	operation, err := module.FindOperation(ctx, openOperation)
	if err != nil || party == nil || operation == nil {
		return nil, err
	}
	lines, err := t.inbox.Transcript(ctx, t.info.ID, transcriptLines)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	summary := t.summary
	if summary == "" && t.session.Note != nil {
		summary = *t.session.Note
	}
	subject := subjectOf(lines, summary, t.info.PeerName)
	return operation.Send(onBehalf(ctx, party, t.info.ID), map[string]any{"subject": subject, "description": described(lines, profile.Locale)})
}

func onBehalf(ctx context.Context, party *change.Ref, conversation string) context.Context {
	return agents.OnBehalfOf(ctx, agents.Behalf{Party: *party, Conversation: conversation})
}

func firstLine(written string) string {
	for line := range strings.Lines(written) {
		if line = strings.TrimSpace(line); line != "" {
			return text.Truncate(line, longestSubject)
		}
	}
	return ""
}

func subjectOf(lines []messaging.TranscriptLine, summary string, peer *string) string {
	for index := range lines {
		if said := &lines[index]; said.Inbound && said.OptionID == nil && len(strings.Fields(said.Body)) >= fewestWords {
			return firstLine(said.Body)
		}
	}
	if peer == nil {
		return cmp.Or(firstLine(summary), unnamed)
	}
	if subject := firstLine(summary); subject != "" {
		return subject
	}
	return *peer
}

func described(lines []messaging.TranscriptLine, locale string) string {
	customer := "Cliente"
	if strings.HasPrefix(locale, "en") {
		customer = "Customer"
	}
	written := []string{}
	for _, said := range lines[max(len(lines)-describedLines, 0):] {
		speaker := "Bot"
		if said.Inbound {
			speaker = customer
		}
		written = append(written, speaker+": "+strings.TrimSpace(said.Body))
	}
	return strings.Join(written, "\n")
}

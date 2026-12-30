package messaging

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/mailtext"
)

const (
	downloadChecks = 20
	downloadPause  = 3 * time.Second
	mostTranscript = 100
)

type conversations struct{}

func (conversations) DeliveredTo(ctx context.Context, subject change.Ref, contactID string, since time.Time) ([]messaging.SentReply, error) {
	return deliveredTo(ctx, subject, contactID, since)
}

func (conversations) Conversation(ctx context.Context, id string) (*messaging.Conversation, error) {
	found, err := storedConversation(ctx, id)
	if err != nil || found == nil {
		return nil, err
	}
	own, err := storedChannel(ctx, found.channelID)
	if err != nil {
		return nil, err
	}
	shown := &messaging.Conversation{ID: found.id, ChannelID: found.channelID, PeerName: found.peerName, Handler: found.handler, Links: found.links}
	if own != nil {
		shown.ChannelKind = own.kind
	}
	return shown, nil
}

func (conversations) Transcript(ctx context.Context, id string, limit int) ([]messaging.TranscriptLine, error) {
	written, err := messagesOf(ctx, id, min(max(limit, 1), mostTranscript))
	lines := make([]messaging.TranscriptLine, 0, len(written))
	for _, one := range written {
		if one.status != failed {
			lines = append(lines, messaging.TranscriptLine{Inbound: one.direction == inbound, Body: mailtext.Reply(one.body), OptionID: one.optionID, At: one.createdAt})
		}
	}
	return lines, err
}

func (conversations) InboundFiles(ctx context.Context, id string) ([]messaging.ConversationFile, error) {
	last, err := lastReceived(ctx, id)
	if err != nil || last == nil {
		return nil, err
	}
	return filesOf(ctx, last.id)
}

func (conversations) LatestFiles(ctx context.Context, id string) ([]messaging.ConversationFile, error) {
	last, err := lastWithFiles(ctx, id)
	if err != nil || last == "" {
		return nil, err
	}
	return filesOf(ctx, last)
}

func waitForFiles(ctx context.Context, messageID string) ([]*attachment, bool, error) {
	for check := 0; ; check++ {
		attached, err := attachmentsOf(ctx, messageID)
		waiting := slices.ContainsFunc(attached, func(item *attachment) bool { return item.status == statusPending })
		if err != nil || !waiting || check == downloadChecks {
			return attached, waiting, err
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(downloadPause):
		}
	}
}

func filesOf(ctx context.Context, messageID string) ([]messaging.ConversationFile, error) {
	attached, waiting, err := waitForFiles(ctx, messageID)
	if err != nil {
		return nil, err
	}
	if waiting {
		if err := fetchPending(ctx, messageID, false); err != nil {
			slog.WarnContext(ctx, "could not fetch the attachments", "message", messageID, "error", err)
		}
		if attached, err = attachmentsOf(ctx, messageID); err != nil {
			return nil, err
		}
	}
	var found []messaging.ConversationFile
	for _, item := range attached {
		if item.status == stored && item.fileID != nil {
			found = append(found, messaging.ConversationFile{FileID: *item.fileID, Name: textOr(item.filename), MimeType: textOr(item.mimeType), Size: item.size})
		}
	}
	return found, nil
}

func (conversations) ReceivedSince(ctx context.Context, id string, since time.Time) ([]messaging.Received, error) {
	written, err := messagesOf(ctx, id, mostTranscript)
	if err != nil {
		return nil, err
	}
	written = slices.DeleteFunc(written, func(one *message) bool { return one.direction != inbound })
	first := 0
	ids := make([]string, len(written))
	for index, one := range written {
		if ids[index] = one.id; !one.createdAt.After(since) {
			first = index
		}
	}
	written, ids = written[first:], ids[first:]
	attached, err := attachmentsOf(ctx, ids...)
	if err != nil {
		return nil, err
	}
	shown := make([]messaging.Received, len(written))
	for index, one := range written {
		shown[index] = messaging.Received{Body: one.body, At: one.createdAt, Files: []string{}}
		if line, quoted := mailtext.QuoteLine(one.body); quoted {
			shown[index].QuoteLine = &line
		}
		for _, item := range attached {
			if item.messageID == one.id && strings.TrimSpace(textOr(item.filename)) != "" {
				shown[index].Files = append(shown[index].Files, *item.filename)
			}
		}
	}
	return shown, nil
}

func (conversations) Release(ctx context.Context, id, handler string, resolve bool) (released bool, err error) {
	if _, err := access.From(ctx); err != nil {
		return false, err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := lockedConversation(ctx, tx, id)
		if err != nil || found == nil || found.handler == nil || *found.handler != handler {
			return err
		}
		found.handler, released = nil, true
		changes := []change.Field{{Field: "handler", Old: handler}}
		if resolve && found.status != resolved {
			changes = append(changes, change.Field{Field: "status", Old: found.status, New: resolved})
			found.status = resolved
		}
		if err := saveConversation(ctx, tx, found); err != nil {
			return err
		}
		about := map[string]any{"conversation_id": found.id, "channel_id": found.channelID, "handler": handler, "resolved": resolve}
		return found.announce(ctx, tx, messaging.EventReleased, about, changes...)
	})
	return released, err
}

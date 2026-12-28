package messaging

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/mailtext"
	"aphel/tenant"
)

const (
	mediaLinkLife  = time.Hour
	mostReferences = 20
	longestID      = 255
)

type delivery struct {
	*message
	own   *channel
	place *conversation
	actor *access.Scope
}

func deliver(ctx context.Context, job jobs.Reserved) error {
	wanted, err := jobTarget(job, "message_id", func(read *messageJob) string { return read.MessageID })
	if err != nil {
		return err
	}
	leaving, err := loadDelivery(ctx, wanted.MessageID)
	if err != nil || leaving == nil {
		return err
	}
	if leaving.actor == nil {
		return leaving.fail(ctx, messaging.Refused(codeNobodyActs, "nobody can send through this channel anymore"))
	}
	ctx = access.With(ctx, leaving.actor)
	if !leaving.own.active {
		return leaving.fail(ctx, messaging.Refused(codeChannelInactive, "the channel is inactive"))
	}
	connection, err := leaving.own.connection(ctx)
	if err != nil {
		return err
	}
	provider, err := leaving.own.provider()
	if err != nil {
		return err
	}
	written, err := leaving.outgoing(access.With(ctx, access.System()))
	if err != nil {
		return err
	}
	externalID, failure := provider.Send(ctx, connection, written)
	if failure == nil {
		return leaving.succeed(ctx, mailtext.Truncate(externalID, longestID), written)
	}
	problem := failureOf(failure)
	if problem.Permanent || job.Attempt >= job.MaxAttempts {
		return leaving.fail(ctx, problem)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if err := markProblem(ctx, db, leaving.id, queued, problem); err != nil {
		return err
	}
	return fault.New(fault.Unavailable, problem.Code, problem.Message)
}

func loadDelivery(ctx context.Context, id string) (*delivery, error) {
	written, err := storedMessage(ctx, id)
	if err != nil || written == nil {
		return nil, err
	}
	claimed, err := claim(ctx, id)
	if err != nil || !claimed {
		return nil, err
	}
	leaving := &delivery{message: written}
	if leaving.place, err = storedConversation(ctx, written.conversationID); err != nil || leaving.place == nil {
		return nil, err
	}
	if leaving.own, err = findChannel(ctx, written.channelID); err != nil || leaving.own == nil {
		return nil, err
	}
	leaving.actor, err = leaving.own.sendingScope(ctx, written.sentBy)
	return leaving, err
}

func (d *delivery) succeed(ctx context.Context, externalID string, written *messaging.Outgoing) error {
	references := optional(mailtext.Truncate(strings.Join(written.References, " "), longestReferences))
	d.status, d.externalID = sent, &externalID
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := markSent(ctx, tx, d.id, externalID, written.InReplyTo, references); err != nil {
			return err
		}
		return d.place.publish(ctx, tx, eventStatusChanged, d.payload(d.own, d.place))
	})
}

func (d *delivery) fail(ctx context.Context, problem *messaging.Failure) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := markProblem(ctx, tx, d.id, failed, problem); err != nil || d.actor == nil {
			return err
		}
		d.status = failed
		payload := d.payload(d.own, d.place)
		payload["error_code"] = problem.Code
		return d.place.announce(ctx, tx, eventFailed, payload, change.Field{Field: "message_id", New: d.id}, change.Field{Field: "error_code", New: problem.Code})
	})
}

func (d *delivery) outgoing(ctx context.Context) (*messaging.Outgoing, error) {
	domain := "aphel.local"
	if _, after, found := strings.Cut(d.own.address(), "@"); found {
		domain = after
	}
	written := &messaging.Outgoing{
		To: d.place.peer, ToName: d.place.peerName, Body: d.body, Subject: d.subject, MessageID: strings.ReplaceAll(d.id, "-", "") + "@" + domain, References: []string{},
		Content: messaging.Content{Type: messaging.TextContent},
	}
	if d.content != nil {
		if err := json.Unmarshal(d.content, &written.Content); err != nil {
			slog.WarnContext(ctx, "the stored content of a message is not readable", "message", d.id, "error", err)
			written.Content = messaging.Content{Type: messaging.TextContent}
		}
	}
	var err error
	if written.Media, err = attachedMedia(ctx, &written.Content); err != nil || !d.own.threaded() {
		return written, err
	}
	last, err := lastReceived(ctx, d.place.id)
	if err != nil || last == nil || last.externalID == nil || strings.HasPrefix(*last.externalID, "imap-") {
		return written, err
	}
	references := append(strings.Fields(textOr(last.references)), *last.externalID)
	written.InReplyTo, written.References = last.externalID, references[max(0, len(references)-mostReferences):]
	return written, nil
}

func attachedMedia(ctx context.Context, content *messaging.Content) (*messaging.Media, error) {
	kind, fileID, name := content.Kind, content.FileID, content.Filename
	switch {
	case content.Type == messaging.TemplateContent && content.Header != nil:
		kind, fileID, name = content.Header.Kind, content.Header.FileID, content.Header.Filename
	case content.Type != messaging.MediaContent:
		return nil, nil
	}
	id, valid := clock.ParseID(fileID)
	if !valid {
		return nil, nil
	}
	file, err := files.Find(ctx, id)
	if err != nil || file == nil {
		return nil, err
	}
	media := &messaging.Media{Kind: kind, Filename: file.Name, MimeType: file.Type}
	if name != nil {
		media.Filename = *name
	}
	if media.Bytes, err = file.Read(ctx); err != nil {
		return nil, err
	}
	if link, err := files.PublicURL(ctx, file, mediaLinkLife); err == nil {
		media.URL = &link
	} else {
		slog.WarnContext(ctx, "no public link for outgoing media", "error", err)
	}
	return media, nil
}

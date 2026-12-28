package email

import (
	"cmp"
	"context"
	"errors"
	"log/slog"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/mailtext"
	"aphel/organization"
)

func runSend(ctx context.Context, job jobs.Reserved) error {
	var wanted sendPayload
	if err := job.Read(&wanted); err != nil {
		return err
	}
	if _, valid := clock.ParseID(wanted.EmailID); !valid {
		return nil
	}
	allowed, err := wanted.author(ctx)
	if err != nil {
		return err
	}
	claimed := false
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		claimed, err = moveStatus(ctx, tx, wanted.EmailID, scheduled, sending)
		return err
	})
	if err != nil {
		return err
	}
	message, err := findMessage(ctx, wanted.EmailID)
	if err != nil || message == nil {
		return err
	}
	ctx = change.By(ctx, systemActor)
	switch {
	case claimed && allowed == nil:
		return message.fail(ctx, nil, "the author is no longer allowed to send e-mails")
	case claimed:
		scope, err := access.From(allowed)
		if err != nil {
			return err
		}
		return message.deliver(change.By(allowed, systemActor), &scope.UserID, job.Attempt < job.MaxAttempts)
	case allowed != nil && message.Status == sending:
		return message.fail(ctx, nil, "the previous send has an unknown outcome; confirm delivery with the provider before sending again")
	}
	return nil
}

func (p *sendPayload) author(ctx context.Context) (context.Context, error) {
	if p.Authority == nil {
		return nil, nil
	}
	allowed, err := p.Authority.Context(ctx)
	if err != nil {
		slog.Warn("queued e-mail authority is no longer valid", "email_id", p.EmailID, "error", err)
		return nil, nil
	}
	if err := access.Require(allowed, canSend); err != nil {
		return nil, nil
	}
	return allowed, nil
}

func (m *Message) deliver(ctx context.Context, requestedBy *string, canRetry bool) error {
	provider, account, outgoing, err := m.outgoing(ctx)
	if err != nil {
		slog.Warn("queued e-mail delivery failed", "email_id", m.ID, "error", err)
		return m.fail(ctx, requestedBy, fault.From(err).Public())
	}
	delivered, err := provider.Send(ctx, account, outgoing)
	if err == nil {
		return m.succeed(ctx, requestedBy, delivered)
	}
	var refused *mailboxes.Failure
	if !errors.As(err, &refused) {
		refused = mailboxes.Fail(mailboxes.Unexpected, "%s", fault.From(err).Public())
	}
	if canRetry && refused.Retryable() {
		return errors.Join(refused.Unwrap(), transact(ctx, func(ctx context.Context, tx *database.Tx) error {
			_, err := moveStatus(ctx, tx, m.ID, sending, scheduled)
			return err
		}))
	}
	slog.Warn("queued e-mail delivery failed", "email_id", m.ID, "error", err)
	return m.fail(ctx, requestedBy, refused.Error())
}

func (m *Message) outgoing(ctx context.Context) (*mailboxes.Provider, *mailboxes.Account, *mailboxes.Outgoing, error) {
	mailbox, err := findMailbox(ctx, m.mailboxID)
	if err != nil {
		return nil, nil, nil, err
	}
	if mailbox == nil {
		return nil, nil, nil, noMailbox()
	}
	if mailbox.Status == disconnected {
		return nil, nil, nil, fault.New(fault.Validation, codeUnavailable, unavailableMailbox)
	}
	provider, account, err := accountOf(ctx, mailbox)
	if err != nil {
		return nil, nil, nil, err
	}
	body, err := m.body(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	body = cmp.Or(body, new(Body))
	written := &mailboxes.Outgoing{
		MessageID: m.header, From: contract.Address{Address: mailbox.Address, Name: mailbox.DisplayName}, To: recipients(m.with(toRole)), Cc: recipients(m.with(ccRole)),
		Bcc: recipients(m.with(bccRole)), Subject: m.Subject, Text: textOr(body.Text), InReplyTo: textOr(m.inReplyTo), References: m.references,
	}
	if body.HTML != nil {
		if body.Text == nil {
			written.Text = mailtext.FromHTML(*body.HTML)
		}
		html, err := m.trackedHTML(ctx, *body.HTML)
		if err != nil {
			return nil, nil, nil, err
		}
		written.HTML = cleaned(html)
	}
	written.Attachments, err = m.contents(ctx)
	return provider, account, written, err
}

func cleaned(html string) *string {
	clean := mailtext.Sanitize(html)
	return &clean
}

func recipients(participants []Participant) []contract.Address {
	written := make([]contract.Address, len(participants))
	for index := range participants {
		written[index] = contract.Address{Address: participants[index].Address, Name: participants[index].Name}
	}
	return written
}

func (m *Message) contents(ctx context.Context) ([]mailboxes.Attachment, error) {
	loaded := make([]mailboxes.Attachment, len(m.Attachments))
	for index := range m.Attachments {
		known := &m.Attachments[index]
		if known.storageKey == nil {
			return nil, fault.Newf(fault.Validation, "", "the attachment %s is no longer available", known.Name)
		}
		content, err := (&files.File{StorageKey: *known.storageKey}).Read(ctx)
		if err != nil {
			return nil, err
		}
		loaded[index] = mailboxes.Attachment{Name: known.Name, Type: known.Type, Content: content, ContentID: textOr(known.ContentID), Inline: known.Inline}
	}
	return loaded, nil
}

func (m *Message) trackedHTML(ctx context.Context, html string) (string, error) {
	if !m.tracked {
		return html, nil
	}
	settings, err := trackingSettings(ctx)
	if err != nil || !settings.anyEnabled() {
		return html, err
	}
	key, err := ensureSigningKey(ctx)
	if err != nil {
		return "", err
	}
	configured, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	marked := &tracker{key: key, base: configured.BaseURL(), emailID: m.ID}
	if settings.ClicksEnabled {
		html = marked.rewrite(html)
	}
	if settings.OpensEnabled {
		html = marked.withPixel(html)
	}
	return html, transact(ctx, func(ctx context.Context, tx *database.Tx) error { return replaceLinks(ctx, tx, m.ID, marked.urls) })
}

func (m *Message) succeed(ctx context.Context, requestedBy *string, delivered *mailboxes.Sent) error {
	happened, err := happeningOf(ctx, m, map[string]any{"requested_by": requestedBy, "scheduled": m.ScheduledAt != nil, "tracking": m.tracked})
	if err != nil {
		return err
	}
	now := clock.Now()
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := markSent(ctx, tx, m, delivered, now); err != nil {
			return err
		}
		if delivered.Refreshed != nil {
			if err := storeCredentials(ctx, tx, m.mailboxID, delivered.Refreshed); err != nil {
				return err
			}
		}
		if err := refreshThread(ctx, tx, m.ThreadID, now); err != nil {
			return err
		}
		if err := happened.publish(ctx, tx, eventSent); err != nil {
			return err
		}
		changes := append([]change.Field{{Field: "status", Old: sending, New: sent}}, m.described()...)
		return change.Audit(ctx, tx, change.Mutation{Record: m.ref(), Type: eventSent, Changes: changes})
	})
}

func (m *Message) fail(ctx context.Context, requestedBy *string, reason string) error {
	reason = firstRunes(reason, longestReason)
	now := clock.Now()
	payload := m.identity()
	payload["requested_by"], payload["reason"] = requestedBy, reason
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := markFailed(ctx, tx, m.ID, reason, now); err != nil {
			return err
		}
		if err := refreshThread(ctx, tx, m.ThreadID, now); err != nil {
			return err
		}
		return announce(ctx, tx, eventFailed, payload, m.ref(), []change.Field{{Field: "status", Old: sending, New: failed}, {Field: "failure_reason", New: reason}})
	})
}

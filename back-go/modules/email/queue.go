package email

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/mailtext"
)

func (d *draft) filter(ctx context.Context, tx *database.Tx) error {
	tracked := d.Tracking
	if err := OutgoingEmail.Run(ctx, tx, &d.Outgoing); err != nil {
		return err
	}
	d.Tracking = d.Tracking && tracked
	if len(d.To) == 0 {
		return fault.Field(invalidEmail, "to", "must have at least one recipient")
	}
	if strings.TrimSpace(d.Subject) == "" {
		return fault.Field(invalidEmail, "subject", "must not be empty")
	}
	return nil
}

func (d *draft) message(people map[string]string) *Message {
	written := &Message{
		ID: clock.NewID(), Direction: outbound, Kind: mailboxes.Message, Status: scheduled, Subject: d.Subject, ScheduledAt: &clock.Moment{Time: d.scheduledAt},
		Attachments: d.attachments, CreatedBy: &d.SenderID, mailboxID: d.MailboxID, inReplyTo: d.inReplyTo, references: d.references,
		header: strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "") + "@" + domainOf(d.From.Address), hasHTML: d.Body.HTML != nil, tracked: d.Tracking,
		Participants: []Participant{{Role: fromRole, Address: d.From.Address, Name: d.From.Name}},
	}
	text := textOr(d.Body.Text)
	if d.Body.Text == nil && d.Body.HTML != nil {
		text = mailtext.FromHTML(*d.Body.HTML)
	}
	preview := previewOf(text)
	written.Preview = &preview
	for _, group := range []struct {
		role       Role
		recipients []contract.Address
	}{{toRole, d.To}, {ccRole, d.Cc}, {bccRole, d.Bcc}} {
		for _, recipient := range group.recipients {
			written.Participants = append(written.Participants, Participant{group.role, recipient.Address, recipient.Name, optional(people[recipient.Address])})
		}
	}
	return written
}

func (d *draft) enqueue(ctx context.Context, tx *database.Tx) (id string, err error) {
	if err := d.filter(ctx, tx); err != nil {
		return "", err
	}
	addresses := d.addresses()
	people, err := contactsOf(ctx, addresses, true)
	if err != nil {
		return "", err
	}
	others, err := partiesOf(ctx, addresses)
	if err != nil {
		return "", err
	}
	message := d.message(people)
	content, err := d.Body.encode()
	if err != nil {
		return "", err
	}
	body, err := files.Put(ctx, bodyFileName, bodyType, content)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			files.Discard(ctx, body)
		}
	}()
	body.UploadedBy, message.bodyFileID = &files.User{ID: d.SenderID}, &body.ID
	now := clock.Now()
	if message.ThreadID = textOr(d.ThreadID); d.ThreadID == nil {
		message.ThreadID = clock.NewID()
		if err := insertThread(ctx, tx, message.ThreadID, d.MailboxID, d.Subject, now); err != nil {
			return "", err
		}
	}
	if err := files.Register(ctx, tx, body); err != nil {
		return "", err
	}
	inserted, err := insertMessage(ctx, tx, message, now)
	if err != nil {
		return "", err
	}
	if !inserted {
		return "", fault.New(fault.Internal, "", "generated Message-ID already exists")
	}
	if err := d.link(ctx, tx, message.ThreadID, people, others, now); err != nil {
		return "", err
	}
	if err := refreshThread(ctx, tx, message.ThreadID, now); err != nil {
		return "", err
	}
	return message.ID, d.announce(ctx, tx, message)
}

func (d *draft) link(ctx context.Context, tx *database.Tx, threadID string, people map[string]string, others []change.Ref, now time.Time) error {
	var linked []change.Ref
	if d.Record != nil {
		linked = append(linked, *d.Record)
	}
	linked = append(linked, others...)
	for _, address := range d.addresses() {
		if id := people[address]; id != "" {
			linked = append(linked, change.Ref{Type: crm.Contact, ID: id})
		}
	}
	for index, subject := range linked {
		if slices.Contains(linked[:index], subject) {
			continue
		}
		if err := linkThread(ctx, tx, threadID, subject, automatic, now); err != nil {
			return err
		}
	}
	return nil
}

type sendPayload struct {
	EmailID     string               `json:"email_id"`
	RequestedBy string               `json:"requested_by"`
	Authority   *authority.Authority `json:"authority"`
}

func (d *draft) announce(ctx context.Context, tx *database.Tx, message *Message) error {
	captured, err := authority.Capture(ctx)
	if err != nil {
		return err
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{
		Kind: sendJob, Payload: sendPayload{message.ID, d.SenderID, captured}, RunAt: &d.scheduledAt, UniqueKey: sendJob + ":" + message.ID,
	})
	if err != nil {
		return err
	}
	at := clock.ExactAt(d.scheduledAt)
	return announce(ctx, tx, eventScheduled, map[string]any{
		"email_id": message.ID, "thread_id": message.ThreadID, "mailbox_id": d.MailboxID, "scheduled_at": at, "requested_by": d.SenderID,
	}, message.ref(), append(message.described(), change.Field{Field: "scheduled_at", New: at}))
}

func cancel(ctx context.Context, written string) (*Message, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(canSend); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, noEmail()
	}
	message, err := findMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	if message == nil || message.Direction != outbound {
		return nil, noEmail()
	}
	if message.CreatedBy == nil || *message.CreatedBy != scope.UserID {
		mailbox, err := findMailbox(ctx, message.mailboxID)
		if err != nil {
			return nil, err
		}
		if mailbox == nil || mailbox.ownerID != scope.UserID {
			return nil, noEmail()
		}
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		moved, err := moveStatus(ctx, tx, message.ID, scheduled, cancelled)
		if err == nil && !moved {
			err = fault.New(fault.Conflict, codeNotCancellable, "only scheduled e-mails that were not sent yet can be cancelled")
		}
		if err != nil {
			return err
		}
		return announce(ctx, tx, eventCancelled, message.identity(), message.ref(), []change.Field{{Field: "status", Old: scheduled, New: cancelled}})
	})
	if err != nil {
		return nil, err
	}
	return composed(ctx, message.ID)
}

func (m *Message) identity() map[string]any {
	return map[string]any{"email_id": m.ID, "thread_id": m.ThreadID, "mailbox_id": m.mailboxID}
}

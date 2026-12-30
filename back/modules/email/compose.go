package email

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	contract "aphel/contracts/email"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
)

const (
	codeNoEmail         = "email_not_found"
	codeNoMailbox       = "no_mailbox_available"
	codeUnavailable     = "mailbox_unavailable"
	codeNotCancellable  = "email_not_cancellable"
	codeTooHeavy        = "email_attachments_too_large"
	codeUnknownDelivery = "email_delivery_unknown"

	eventScheduled = "email.scheduled"
	eventCancelled = "email.cancelled"
	eventFailed    = "email.failed"

	sendJob      = "email.send_scheduled"
	bodyFileName = "email-body.json"

	mostRecipients     = 50
	mostAttachments    = 20
	longestBody        = 2 << 20
	heaviest           = 25 << 20
	longestSchedule    = 365 * 24 * time.Hour
	immediate          = 5 * time.Second
	longestPersonName  = 200
	invalidEmail       = "invalid e-mail"
	unavailableMailbox = "the mailbox is disconnected; reconnect it before sending"
)

func noEmail() error { return fault.New(fault.NotFound, codeNoEmail, "e-mail was not found") }

type draft struct {
	Outgoing
	inReplyTo   *string
	references  []string
	attachments []Attachment
	scheduledAt time.Time
}

func (d *draft) everyone() []contract.Address { return slices.Concat(d.To, d.Cc, d.Bcc) }

func (d *draft) addresses() []string {
	addresses := []string{}
	for _, recipient := range d.everyone() {
		addresses = append(addresses, recipient.Address)
	}
	return addresses
}

func send(ctx context.Context, command *contract.Send) (*Message, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(canSend); err != nil {
		return nil, err
	}
	return sendAs(ctx, scope.UserID, command)
}

func sendAs(ctx context.Context, senderID string, command *contract.Send) (*Message, error) {
	wanted, err := prepareDraft(ctx, senderID, command)
	if err != nil {
		return nil, err
	}
	var id string
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		id, err = wanted.enqueue(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return composed(ctx, id)
}

func composed(ctx context.Context, id string) (*Message, error) {
	message, err := findMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	if message == nil {
		return nil, noEmail()
	}
	body, err := message.body(ctx)
	message.Body = cmp.Or(body, new(Body))
	return message, err
}

func enqueue(ctx context.Context, tx *database.Tx, command *contract.Send) (string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	if err := scope.Require(canSend); err != nil {
		return "", err
	}
	wanted, err := prepareDraft(ctx, scope.UserID, command)
	if err != nil {
		return "", err
	}
	return wanted.enqueue(ctx, tx)
}

func prepareDraft(ctx context.Context, senderID string, command *contract.Send) (*draft, error) {
	wanted := &draft{Outgoing: Outgoing{SenderID: senderID, Scheduled: true}}
	if err := wanted.chooseRecord(ctx, command.Record); err != nil {
		return nil, err
	}
	replied, mailbox, err := chooseMailbox(ctx, senderID, trimmed(command.ReplyTo), trimmed(command.MailboxID))
	if err != nil {
		return nil, err
	}
	wanted.MailboxID, wanted.From = mailbox.ID, contract.Address{Address: mailbox.Address, Name: mailbox.DisplayName}
	if replied != nil {
		if err := wanted.answer(ctx, replied); err != nil {
			return nil, err
		}
	}
	var problems fault.Problems
	wanted.address(command, &problems)
	wanted.schedule(command.ScheduledAt, &problems)
	if err := wanted.write(ctx, command, replied, problems); err != nil {
		return nil, err
	}
	if err := wanted.attach(ctx, command.Attachments); err != nil {
		return nil, err
	}
	return wanted, wanted.track(ctx, command.Tracking)
}

func (d *draft) chooseRecord(ctx context.Context, written *contract.RecordInput) error {
	if written == nil {
		return nil
	}
	subject, err := files.ParseRecord(written.Type, written.ID)
	if err != nil {
		return err
	}
	accepted, err := isEmailRecord(ctx, subject.Type)
	if err != nil {
		return err
	}
	if !accepted {
		return fault.Field(invalidEmail, "record.record_type", badRecordType)
	}
	d.Record = &subject
	return files.RequireReadable(ctx, subject)
}

func chooseMailbox(ctx context.Context, senderID, replyTo, mailboxID string) (replied *Message, mailbox *Mailbox, err error) {
	if replyTo != "" {
		id, valid := clock.ParseID(replyTo)
		if !valid {
			return nil, nil, noEmail()
		}
		if replied, err = findMessage(ctx, id); err != nil {
			return nil, nil, err
		}
		if replied == nil {
			return nil, nil, noEmail()
		}
		if mailbox, err = findMailbox(ctx, replied.mailboxID); err != nil {
			return nil, nil, err
		}
		if mailbox == nil || mailbox.ownerID != senderID {
			return nil, nil, noEmail()
		}
	}
	switch {
	case mailboxID != "":
		id, valid := clock.ParseID(mailboxID)
		if !valid {
			return nil, nil, noMailbox()
		}
		if mailbox, err = findMailbox(ctx, id); err != nil {
			return nil, nil, err
		}
		if mailbox == nil || mailbox.ownerID != senderID {
			return nil, nil, noMailbox()
		}
		if replied != nil && replied.mailboxID != mailbox.ID {
			return nil, nil, fault.Field(invalidEmail, "mailbox_id", "a reply must be sent from the mailbox of the conversation")
		}
	case replied == nil:
		if mailbox, err = usualMailbox(ctx, senderID); err != nil {
			return nil, nil, err
		}
	}
	if mailbox.Status == disconnected {
		return nil, nil, fault.New(fault.Validation, codeUnavailable, unavailableMailbox)
	}
	return replied, mailbox, nil
}

func usualMailbox(ctx context.Context, senderID string) (*Mailbox, error) {
	known, err := mailboxesOf(ctx, senderID)
	if err != nil {
		return nil, err
	}
	place := slices.IndexFunc(known, func(mailbox *Mailbox) bool { return mailbox.Status == active })
	if place < 0 {
		place = slices.IndexFunc(known, func(mailbox *Mailbox) bool { return mailbox.Status != disconnected })
	}
	if place < 0 {
		return nil, fault.New(fault.Validation, codeNoMailbox, "connect a mailbox before sending e-mails")
	}
	return known[place], nil
}

func (d *draft) answer(ctx context.Context, replied *Message) error {
	d.ThreadID, d.references = &replied.ThreadID, slices.Clone(replied.references)
	if !slices.Contains(d.references, replied.header) {
		d.references = append(d.references, replied.header)
	}
	d.inReplyTo = optional(headerID(replied.header))
	if d.Record != nil {
		return nil
	}
	thread := &Thread{ID: replied.ThreadID}
	if err := fillThreads(ctx, []*Thread{thread}); err != nil {
		return err
	}
	slices.SortStableFunc(thread.Records, func(left, right Link) int {
		return cmp.Compare(boolean(left.RecordType != crm.Contact), boolean(right.RecordType != crm.Contact))
	})
	for index := range thread.Records {
		subject := thread.Records[index].record()
		accepted, err := isEmailRecord(ctx, subject.Type)
		if err != nil {
			return err
		}
		if !accepted {
			continue
		}
		readable, err := files.CanRead(ctx, subject)
		if err != nil {
			return err
		}
		if readable {
			d.Record = &subject
			return nil
		}
	}
	return nil
}

func boolean(value bool) int {
	if value {
		return 1
	}
	return 0
}

var nameNoise = strings.NewReplacer("\r", " ", "\n", " ", `"`, " ")

func (d *draft) address(command *contract.Send, problems *fault.Problems) {
	seen := map[string]bool{}
	for _, group := range []struct {
		field   string
		written []contract.Address
		target  *[]contract.Address
	}{{"to", command.To, &d.To}, {"cc", command.Cc, &d.Cc}, {"bcc", command.Bcc, &d.Bcc}} {
		*group.target = []contract.Address{}
		for index, recipient := range group.written {
			address, problem := contract.NormalizeAddress(recipient.Address)
			problems.Check(fmt.Sprintf("%s.%d.address", group.field, index), problem)
			if problem != "" || seen[address] {
				continue
			}
			seen[address] = true
			name := firstRunes(strings.TrimSpace(nameNoise.Replace(textOr(recipient.Name))), longestPersonName)
			*group.target = append(*group.target, contract.Address{Address: address, Name: optional(name)})
		}
	}
	if len(d.To) == 0 && len(*problems) == 0 {
		problems.Check("to", "must have at least one recipient")
	}
	if len(d.everyone()) > mostRecipients {
		problems.Check("to", fmt.Sprintf("must have at most %d recipients in total", mostRecipients))
	}
	if len(command.Attachments) > mostAttachments {
		problems.Check("attachment_file_ids", fmt.Sprintf("must have at most %d files", mostAttachments))
	}
}

func (d *draft) schedule(wanted *time.Time, problems *fault.Problems) {
	d.scheduledAt = clock.Now()
	if wanted == nil || !wanted.After(d.scheduledAt.Add(immediate)) {
		return
	}
	if wanted.After(d.scheduledAt.Add(longestSchedule)) {
		problems.Check("scheduled_at", "must be at most 365 days ahead")
	}
	d.scheduledAt = wanted.UTC()
}

func filled(written *string) *string {
	if trimmed(written) == "" {
		return nil
	}
	return written
}

func (d *draft) write(ctx context.Context, command *contract.Send, replied *Message, problems fault.Problems) error {
	subject, html, text := filled(command.Subject), filled(command.HTML), filled(command.Text)
	if id := trimmed(command.TemplateID); id != "" {
		template, err := visibleTemplate(ctx, id)
		if err != nil {
			return err
		}
		subject, html = cmp.Or(subject, &template.Subject), cmp.Or(html, &template.HTML)
	}
	if subject == nil && replied != nil {
		subject = &replied.Subject
	}
	if html == nil && text == nil {
		problems.Check("body_html", "body_html, body_text or template_id is required")
	}
	if err := problems.Failure(invalidEmail); err != nil {
		return err
	}
	known, err := variablesOf(ctx, d.SenderID, d.Record)
	if err != nil {
		return err
	}
	rendered := known.email(textOr(subject), textOr(html))
	if d.Subject = rendered.Subject; replied != nil {
		d.Subject = replySubject(d.Subject)
	}
	if d.Subject == "" {
		return fault.Field(invalidEmail, "subject", "must not be empty")
	}
	if utf8.RuneCountInString(d.Subject) > longestSubject {
		return fault.Field(invalidEmail, "subject", fmt.Sprintf("must have at most %d characters", longestSubject))
	}
	if html != nil {
		d.Body = Body{Text: &rendered.Text, HTML: &rendered.HTML}
	}
	if text != nil {
		written := known.render(*text, false, map[string]bool{})
		d.Body.Text = &written
	}
	if d.Body.size() > longestBody {
		return fault.Field(invalidEmail, "body_html", fmt.Sprintf("must have at most %d bytes", longestBody))
	}
	return nil
}

func (d *draft) attach(ctx context.Context, ids []string) error {
	var weight int64
	for _, id := range ids {
		file, err := files.Readable(ctx, id)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(d.attachments, func(known Attachment) bool { return known.FileID == file.ID }) {
			continue
		}
		weight += file.Size
		d.attachments = append(d.attachments, Attachment{FileID: file.ID, Name: file.Name, Type: file.Type, Size: file.Size})
	}
	if weight > heaviest {
		return fault.New(fault.Validation, codeTooHeavy, "attachments must add up to at most 25 MB")
	}
	return nil
}

func (d *draft) track(ctx context.Context, wanted *bool) error {
	settings, err := trackingSettings(ctx)
	if err != nil {
		return err
	}
	if !*cmp.Or(wanted, &settings.DefaultOn) || !settings.anyEnabled() || d.Body.HTML == nil {
		return nil
	}
	hashes := d.addresses()
	for index, address := range hashes {
		hashes[index] = contract.AddressHash(address)
	}
	refused, err := anyObjection(ctx, hashes)
	d.Tracking = !refused
	return err
}

package email

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/files"
	"aphel/mailtext"
)

const (
	importedFileName   = "message.json"
	longestStored      = 1000
	longestHeader      = 998
	longestProviderID  = 255
	longestStoredLabel = 255
)

var (
	errRepeated = errors.New("the message was already imported")
	errUndo     = errors.New("nothing to keep")
)

type importer struct {
	mailbox *Mailbox
	capture *CaptureSettings
	people  *outsiders
}

func newImporter(ctx context.Context, mailbox *Mailbox) (*importer, error) {
	own, err := ownAddresses(ctx)
	if err != nil {
		return nil, err
	}
	blocked, err := everyBlock(ctx)
	if err != nil {
		return nil, err
	}
	capture, err := captureSettings(ctx)
	return &importer{mailbox, capture, outsidersOf(own, blocked)}, err
}

func shortHeader(written string) string { return firstRunes(headerID(written), longestHeader) }

func syntheticID(email *mailboxes.Fetched) string {
	moment, from := "", ""
	if email.Date != nil {
		moment = strconv.FormatInt(email.Date.Unix(), 10)
	}
	if email.From != nil {
		from = strings.ToLower(email.From.Address)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{moment, from, strings.TrimSpace(email.Subject), textOr(email.ProviderID)}, "|")))
	return fmt.Sprintf("aphel-%s@sync.invalid", hex.EncodeToString(sum[:])[:40])
}

func participantsOf(email *mailboxes.Fetched) (participants []Participant, from string) {
	seen := map[string]bool{}
	add := func(role Role, written contract.Address) string {
		address, problem := contract.NormalizeAddress(written.Address)
		if problem != "" {
			return ""
		}
		if mark := string(role) + " " + address; !seen[mark] {
			seen[mark] = true
			name := strings.TrimSpace(strings.Trim(trimmed(written.Name), `"`))
			participants = append(participants, Participant{Role: role, Address: address, Name: optional(firstRunes(name, longestPersonName))})
		}
		return address
	}
	if email.From != nil {
		from = add(fromRole, *email.From)
	}
	for _, group := range []struct {
		role    Role
		written []contract.Address
	}{{toRole, email.To}, {ccRole, email.Cc}, {bccRole, email.Bcc}, {replyToRole, email.ReplyTo}} {
		for _, written := range group.written {
			add(group.role, written)
		}
	}
	return participants, from
}

type arrival struct {
	*Message
	email      *mailboxes.Fetched
	from       string
	external   []string
	people     map[string]string
	captured   map[string][]string
	visibility Visibility
	existing   bool
	links      []change.Ref
	known      []change.Ref
	kept       []*files.File
}

func (i *importer) importOne(ctx context.Context, email *mailboxes.Fetched) error {
	header := shortHeader(email.MessageID)
	if header == "" {
		header = syntheticID(email)
	}
	known, err := hasMessage(ctx, i.mailbox.ID, header)
	if err != nil || known {
		return err
	}
	arrived := i.arrival(email, header)
	if len(arrived.external) == 0 {
		return nil
	}
	if arrived.people, err = contactsOf(ctx, arrived.external, false); err != nil {
		return err
	}
	if i.capture.CreateContacts && isMessage(arrived.Kind) {
		if err := i.captureNew(ctx, arrived); err != nil {
			return err
		}
	}
	for index := range arrived.Participants {
		participant := &arrived.Participants[index]
		participant.ContactID = optional(arrived.people[participant.Address])
	}
	if err := i.place(ctx, arrived); err != nil {
		return err
	}
	if err := i.relate(ctx, arrived); err != nil {
		return err
	}
	if err := arrived.keepFiles(ctx); err != nil {
		files.Discard(ctx, arrived.kept...)
		return err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error { return arrived.store(ctx, tx, i.mailbox) })
	if err != nil {
		files.Discard(ctx, arrived.kept...)
	}
	if errors.Is(err, errRepeated) {
		return nil
	}
	return err
}

func (i *importer) arrival(email *mailboxes.Fetched, header string) *arrival {
	participants, from := participantsOf(email)
	message := &Message{
		ID: clock.NewID(), Direction: inbound, Kind: email.Kind(), Status: received, Subject: firstRunes(strings.TrimSpace(email.Subject), longestStored),
		Participants: participants, mailboxID: i.mailbox.ID, header: header, inReplyTo: optional(shortHeader(email.InReplyTo)),
		reportFor: optional(shortHeader(email.ReportFor)), providerID: shortened(email.ProviderID, longestProviderID), hasHTML: email.HTML != nil,
	}
	if email.SentByAccount || from == i.mailbox.Address {
		message.Direction, message.Status = outbound, sent
	}
	for _, reference := range email.References {
		if id := shortHeader(reference); id != "" {
			message.references = append(message.references, id)
		}
	}
	arrived := &arrival{Message: message, email: email, from: from, captured: map[string][]string{}}
	for _, participant := range participants {
		if participant.Address != i.mailbox.Address && i.people.has(participant.Address) {
			arrived.external = append(arrived.external, participant.Address)
		}
	}
	slices.Sort(arrived.external)
	arrived.external = slices.Compact(arrived.external)
	return arrived
}

func (i *importer) captureNew(ctx context.Context, arrived *arrival) error {
	roles := []Role{fromRole}
	if arrived.Direction == outbound {
		roles = []Role{toRole, ccRole}
	}
	for index := range arrived.Participants {
		candidate := &arrived.Participants[index]
		address := candidate.Address
		if !slices.Contains(roles, candidate.Role) || !slices.Contains(arrived.external, address) || arrived.people[address] != "" {
			continue
		}
		id, err := captureContact(ctx, i.mailbox, i.capture, address, candidate.Name, arrived.Direction)
		if err != nil {
			slog.Warn("could not capture a contact from e-mail", "mailbox_id", i.mailbox.ID, "error", err)
			continue
		}
		if id == nil {
			continue
		}
		arrived.people[address] = *id
		if arrived.captured[address], err = threadsWithAddress(ctx, i.mailbox.ID, address); err != nil {
			return err
		}
	}
	return nil
}

func (i *importer) place(ctx context.Context, arrived *arrival) error {
	headers := slices.Clone(arrived.references)
	if arrived.inReplyTo != nil {
		headers = append([]string{*arrived.inReplyTo}, headers...)
	}
	arrived.ThreadID, arrived.visibility = clock.NewID(), i.mailbox.Visibility
	threadID, err := threadWithAnyOf(ctx, i.mailbox.ID, headers)
	if err != nil || threadID == nil {
		return err
	}
	arrived.ThreadID, arrived.existing = *threadID, true
	thread, err := findThread(ctx, *threadID)
	if err != nil || thread == nil {
		return err
	}
	arrived.visibility = thread.Visibility
	if err := fillThreads(ctx, []*Thread{thread}); err != nil {
		return err
	}
	for index := range thread.Records {
		arrived.known = append(arrived.known, thread.Records[index].record())
	}
	return nil
}

func (i *importer) relate(ctx context.Context, arrived *arrival) error {
	contacts := slices.Compact(slices.Sorted(maps.Values(arrived.people)))
	for _, id := range contacts {
		arrived.links = append(arrived.links, change.Ref{Type: crm.Contact, ID: id})
	}
	parties, err := partiesOf(ctx, arrived.external)
	if err != nil {
		return err
	}
	associated, err := associatedWith(ctx, contacts, i.capture.LinkOpenDeals)
	if err != nil {
		return err
	}
	arrived.links = slices.Concat(arrived.links, parties, associated)
	used, err := InboundLinking.Used(ctx)
	if err != nil {
		return err
	}
	if used {
		linking := &Linking{
			MailboxID: i.mailbox.ID, OwnerID: i.mailbox.ownerID, ThreadID: arrived.ThreadID, MessageID: arrived.header, Direction: arrived.Direction, Kind: arrived.Kind,
			From: optional(arrived.from), Participants: addressesOf(arrived.Participants), ContactIDs: contacts, Records: arrived.links,
		}
		if err := transact(ctx, func(ctx context.Context, tx *database.Tx) error {
			return cmp.Or(InboundLinking.Run(ctx, tx, linking), errUndo)
		}); !errors.Is(err, errUndo) {
			return err
		}
		arrived.links = linking.Records
	}
	for _, subject := range arrived.links {
		if !slices.Contains(arrived.known, subject) {
			arrived.known = append(arrived.known, subject)
		}
	}
	return nil
}

func (a *arrival) keep(ctx context.Context, name, kind string, content []byte) (*files.File, error) {
	file, err := files.Put(ctx, name, kind, content)
	if err == nil {
		a.kept = append(a.kept, file)
	}
	return file, err
}

func (a *arrival) keepFiles(ctx context.Context) error {
	text := ""
	if a.email.Text != nil {
		text = mailtext.DecodeEntities(*a.email.Text)
	} else if a.email.HTML != nil {
		text = mailtext.FromHTML(*a.email.HTML)
	}
	preview := previewOf(text)
	a.Preview = &preview
	if a.email.Text != nil || a.email.HTML != nil {
		content, err := (&Body{Text: a.email.Text, HTML: a.email.HTML}).encode()
		if err != nil {
			return err
		}
		body, err := a.keep(ctx, importedFileName, bodyType, content)
		if err != nil {
			return err
		}
		a.bodyFileID = &body.ID
	}
	for index := range a.email.Attachments {
		found := &a.email.Attachments[index]
		name := files.TidyName(found.Name)
		file, err := a.keep(ctx, name, found.Type, found.Content)
		if err != nil {
			return err
		}
		a.Attachments = append(a.Attachments, Attachment{
			FileID: file.ID, Name: firstRunes(name, longestStoredLabel), Type: firstRunes(found.Type, longestStoredLabel), Size: file.Size,
			ContentID: optional(firstRunes(strings.Trim(found.ContentID, "<>"), longestStoredLabel)), Inline: found.Inline,
		})
	}
	return nil
}

func (a *arrival) store(ctx context.Context, tx *database.Tx, mailbox *Mailbox) error {
	now := clock.Now()
	a.SentAt = &clock.Moment{Time: *cmp.Or(a.email.Date, &now)}
	for _, file := range a.kept {
		if err := files.Register(ctx, tx, file); err != nil {
			return err
		}
	}
	if !a.existing {
		if err := insertThread(ctx, tx, a.ThreadID, mailbox.ID, a.Subject, now); err != nil {
			return err
		}
	}
	inserted, err := insertMessage(ctx, tx, a.Message, now)
	if err != nil {
		return err
	}
	if !inserted {
		return errRepeated
	}
	if err := a.link(ctx, tx, now); err != nil {
		return err
	}
	if err := refreshThread(ctx, tx, a.ThreadID, now); err != nil {
		return err
	}
	return a.publish(change.By(ctx, systemActor), tx, mailbox)
}

func (a *arrival) link(ctx context.Context, tx *database.Tx, now time.Time) error {
	for index, subject := range a.links {
		if slices.Contains(a.links[:index], subject) {
			continue
		}
		if err := linkThread(ctx, tx, a.ThreadID, subject, automatic, now); err != nil {
			return err
		}
	}
	for _, address := range slices.Sorted(maps.Keys(a.people)) {
		contactID := a.people[address]
		previous := slices.DeleteFunc(a.captured[address], func(id string) bool { return id == a.ThreadID })
		if err := setContact(ctx, tx, append([]string{a.ThreadID}, previous...), address, contactID); err != nil {
			return err
		}
		for _, threadID := range previous {
			if err := linkThread(ctx, tx, threadID, change.Ref{Type: crm.Contact, ID: contactID}, automatic, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *arrival) publish(ctx context.Context, tx *database.Tx, mailbox *Mailbox) error {
	event := contract.EventReceived
	if a.Direction == outbound {
		event = eventSent
	}
	happened := &happening{
		message: a.Message, ownerID: mailbox.ownerID, visibility: a.visibility, records: a.known, isReply: a.inReplyTo != nil || len(a.references) > 0,
		extra: map[string]any{"source": "sync"},
	}
	if err := happened.publish(ctx, tx, event); err != nil {
		return err
	}
	return change.Audit(ctx, tx, change.Mutation{Record: a.ref(), Type: event, Changes: []change.Field{
		{Field: "mailbox_id", New: mailbox.ID}, {Field: "thread_id", New: a.ThreadID}, {Field: "direction", New: a.Direction}, {Field: "kind", New: a.Kind}, {Field: "source", New: "sync"},
	}})
}

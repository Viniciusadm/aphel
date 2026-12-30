package email

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/payload"
)

const (
	codeNoThread     = "email_thread_not_found"
	codeNoAttachment = "email_attachment_not_found"
	codeNoLink       = "email_link_not_found"

	eventVisibility = "email_thread.visibility_changed"

	bodyType = "application/vnd.aphel.email-body+json"

	readTogether = 4
)

type VisibilityRequest struct {
	Visibility *string `json:"visibility"`
}

func noThread() error {
	return fault.New(fault.NotFound, codeNoThread, "e-mail conversation was not found")
}

func noAttachment() error {
	return fault.New(fault.NotFound, codeNoAttachment, "attachment was not found")
}

func forbidden(message string) error {
	return fault.New(fault.Forbidden, access.CodePermissionDenied, message)
}

func shownThreads(ctx context.Context, found []*Thread) ([]*Thread, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	shown := []*Thread{}
	for _, thread := range found {
		owner := thread.ownedBy(scope.UserID)
		if thread.Access = thread.Visibility.accessOf(owner); thread.Access == hidden {
			continue
		}
		if thread.Access != complete {
			thread.Snippet = nil
		}
		shown = append(shown, thread)
	}
	return shown, fillThreads(ctx, shown)
}

func listOfRecord(ctx context.Context, kind, id string, page httpapi.Page) ([]*Thread, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err := scope.Require(canRead); err != nil {
		return nil, 0, err
	}
	subject, err := files.ParseRecord(kind, id)
	if err != nil {
		return nil, 0, err
	}
	if err := files.RequireReadable(ctx, subject); err != nil {
		return nil, 0, err
	}
	found, total, err := threadsOfRecord(ctx, subject, scope.UserID, page.Offset(), page.Size)
	if err != nil {
		return nil, 0, err
	}
	shown, err := shownThreads(ctx, found)
	return shown, total, err
}

func listMine(ctx context.Context, mailboxID *string, page httpapi.Page) ([]*Thread, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err := scope.Require(canRead); err != nil {
		return nil, 0, err
	}
	var found []*Thread
	var total int
	if written := trimmed(mailboxID); written == "" {
		found, total, err = threadsOfOwner(ctx, scope.UserID, page.Offset(), page.Size)
	} else {
		if _, valid := clock.ParseID(written); !valid {
			return nil, 0, fault.Field("invalid query", "mailbox_id", "must be a UUID")
		}
		mailbox, missing := owned(ctx, written)
		if missing != nil {
			return nil, 0, missing
		}
		found, total, err = threadsOfMailbox(ctx, mailbox.ID, page.Offset(), page.Size)
	}
	if err != nil {
		return nil, 0, err
	}
	shown, err := shownThreads(ctx, found)
	return shown, total, err
}

func visibleThread(ctx context.Context, written string) (thread *Thread, owner bool, err error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, false, noThread()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, false, err
	}
	found, err := findThread(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if found == nil {
		return nil, false, noThread()
	}
	shown, err := shownThreads(ctx, []*Thread{found})
	if err != nil {
		return nil, false, err
	}
	if len(shown) == 0 {
		return nil, false, noThread()
	}
	if found.ownedBy(scope.UserID) {
		return found, true, nil
	}
	for index := range found.Records {
		readable, err := files.CanRead(ctx, found.Records[index].record())
		if err != nil || readable {
			return found, false, err
		}
	}
	return nil, false, noThread()
}

func getThread(ctx context.Context, id string) (*Detail, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	thread, owner, err := visibleThread(ctx, id)
	if err != nil {
		return nil, err
	}
	messages, err := messagesOfThread(ctx, thread.ID)
	if err != nil {
		return nil, err
	}
	if thread.Access == complete {
		if err := loadBodies(ctx, messages); err != nil {
			return nil, err
		}
	}
	for _, message := range messages {
		message.seenWith(thread.Access, owner)
	}
	return &Detail{Thread: *thread, Messages: append([]*Message{}, messages...)}, nil
}

func loadBodies(ctx context.Context, messages []*Message) error {
	failures, slots := make([]error, len(messages)), make(chan struct{}, readTogether)
	var reading sync.WaitGroup
	for index, message := range messages {
		slots <- struct{}{}
		reading.Go(func() {
			defer func() { <-slots }()
			body, err := message.body(ctx)
			if body != nil && body.HTML != nil {
				clean := cleanHTML(*body.HTML)
				body.HTML = &clean
			}
			message.Body, failures[index] = body, err
		})
	}
	reading.Wait()
	return errors.Join(failures...)
}

type storedBody struct {
	Text *string `json:"text,omitempty"`
	HTML *string `json:"html,omitempty"`
}

func (b *Body) encode() ([]byte, error) { return payload.Encode(storedBody(*b)) }

func (m *Message) body(ctx context.Context) (*Body, error) {
	if m.bodyKey == nil {
		return nil, nil
	}
	content, err := (&files.File{StorageKey: *m.bodyKey}).Read(ctx)
	if err != nil {
		return nil, err
	}
	body := new(Body)
	return body, json.Unmarshal(content, body)
}

func chooseVisibility(ctx context.Context, id string, written *string) (*Detail, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	thread, owner, err := visibleThread(ctx, id)
	if err != nil {
		return nil, err
	}
	if !owner {
		return nil, forbidden("only the mailbox owner can change the visibility of a conversation")
	}
	var chosen *Visibility
	if written != nil {
		visibility, known := parseVisibility(*written)
		if !known {
			return nil, fault.Field("invalid conversation", "visibility", "must be private, metadata, shared or null")
		}
		chosen = &visibility
	}
	if valueOf(chosen) == valueOf(thread.chosen) {
		return getThread(ctx, id)
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveVisibility(ctx, tx, thread.ID, chosen); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: threadType, ID: thread.ID}, Type: eventVisibility,
			Payload: map[string]any{"thread_id": thread.ID, "mailbox_id": thread.MailboxID, "visibility": chosen},
			Changes: []change.Field{{Field: "visibility", Old: thread.chosen, New: chosen}},
		})
	})
	if err != nil {
		return nil, err
	}
	return getThread(ctx, id)
}

func valueOf(visibility *Visibility) Visibility {
	if visibility == nil {
		return ""
	}
	return *visibility
}

func serveAttachment(w http.ResponseWriter, r *http.Request, messageID, attachmentID string) error {
	ctx := r.Context()
	if err := access.Require(ctx, canRead); err != nil {
		return err
	}
	id, valid := clock.ParseID(messageID)
	wanted, readable := clock.ParseID(attachmentID)
	if !valid || !readable {
		return noAttachment()
	}
	message, err := findMessage(ctx, id)
	if err != nil {
		return err
	}
	if message == nil {
		return noAttachment()
	}
	thread, _, err := visibleThread(ctx, message.ThreadID)
	if err != nil || thread.Access != complete {
		return noAttachment()
	}
	place := slices.IndexFunc(message.Attachments, func(attachment Attachment) bool { return attachment.ID == wanted })
	if place < 0 || message.Attachments[place].storageKey == nil {
		return noAttachment()
	}
	found := &message.Attachments[place]
	return (&files.File{StorageKey: *found.storageKey, Name: found.Name, Type: found.Type, Size: found.Size}).Serve(w, r)
}

func linkSubject(ctx context.Context, threadID, kind, id string) (*Thread, change.Ref, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, change.Ref{}, err
	}
	subject, err := files.ParseRecord(kind, id)
	if err != nil {
		return nil, subject, err
	}
	thread, _, err := visibleThread(ctx, threadID)
	if err != nil {
		return nil, subject, err
	}
	if thread.Access != complete {
		return nil, subject, forbidden("full access to the conversation is required to change its links")
	}
	return thread, subject, files.RequireReadable(ctx, subject)
}

func recordLink(ctx context.Context, tx *database.Tx, event string, thread *Thread, subject change.Ref, moved change.Field) error {
	return change.Record(ctx, tx, change.Mutation{Record: &subject, Type: event, Changes: []change.Field{moved}, Payload: map[string]any{
		"thread_id": thread.ID, "mailbox_id": thread.MailboxID, "record_type": subject.Type, "record_id": subject.ID, "origin": manual,
	}})
}

func addLink(ctx context.Context, threadID, kind, id string) (*Detail, error) {
	thread, subject, err := linkSubject(ctx, threadID, kind, id)
	if err != nil {
		return nil, err
	}
	moved := change.Field{Field: "origin", New: manual}
	if known := thread.link(subject); known != nil {
		if known.Origin == manual {
			return getThread(ctx, threadID)
		}
		moved.Old = known.Origin
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := linkThread(ctx, tx, thread.ID, subject, manual, clock.Now()); err != nil {
			return err
		}
		return recordLink(ctx, tx, eventLinked, thread, subject, moved)
	})
	if err != nil {
		return nil, err
	}
	return getThread(ctx, threadID)
}

func removeLink(ctx context.Context, threadID, kind, id string) error {
	thread, subject, err := linkSubject(ctx, threadID, kind, id)
	if err != nil {
		return err
	}
	missing := fault.New(fault.NotFound, codeNoLink, "the conversation is not linked to this record")
	known := thread.link(subject)
	if known == nil {
		return missing
	}
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		removed, err := unlinkThread(ctx, tx, thread.ID, subject)
		if err == nil && !removed {
			err = missing
		}
		if err != nil {
			return err
		}
		return recordLink(ctx, tx, eventUnlinked, thread, subject, change.Field{Field: "origin", Old: known.Origin})
	})
}

func logged(message string, err error, details ...any) {
	if err != nil {
		slog.Warn(message, append(details, "error", err)...)
	}
}

func sameID(written, wanted string) bool {
	return strings.EqualFold(strings.Trim(strings.TrimSpace(written), "<>"), wanted)
}

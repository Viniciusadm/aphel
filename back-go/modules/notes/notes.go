package notes

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/notes"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/mailtext"
	"aphel/tenant"
)

const (
	codeNotFound = "note_not_found"

	longestBody   = 50_000
	mostMentions  = 50
	restoreWindow = 24 * time.Hour

	refused = "invalid note"
)

type content struct {
	Body       string           `json:"body"`
	Visibility notes.Visibility `json:"visibility"`
	Pinned     bool             `json:"pinned"`
}

type note struct {
	content
	id        string
	record    change.Ref
	parentID  *string
	replies   int
	author    *files.User
	createdAt time.Time
	updatedAt time.Time
}

func (n *note) authorID() *string {
	if n.author == nil {
		return nil
	}
	return &n.author.ID
}

func (n *note) writtenBy(userID string) bool { return n.author != nil && n.author.ID == userID }

func (n *note) view() notes.View {
	return notes.View{
		ID: n.id, RecordType: n.record.Type, RecordID: n.record.ID, ParentID: n.parentID, Replies: n.replies, AuthorID: n.authorID(), Author: n.author,
		Body: n.Body, Visibility: n.Visibility, Pinned: n.Pinned, CreatedAt: clock.Text(n.createdAt), UpdatedAt: clock.Text(n.updatedAt),
	}
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "note was not found") }

func denied(action string) error {
	return fault.Newf(fault.Forbidden, access.CodePermissionDenied, "missing permission to %s this note", action)
}

func list(ctx context.Context, wanted listQuery, offset, limit int) ([]notes.View, int, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, 0, err
	}
	subject, err := files.ParseRecord(wanted.RecordType, wanted.RecordID)
	if err != nil {
		return nil, 0, err
	}
	if err := files.RequireReadable(ctx, subject); err != nil {
		return nil, 0, err
	}
	parent, err := parentOf(ctx, wanted.ParentID)
	if err != nil {
		return nil, 0, err
	}
	var parentID *string
	if parent != nil {
		if parent.record != subject {
			return nil, 0, missing()
		}
		parentID = &parent.id
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := findOfRecord(ctx, scope.UserID, subject, parentID, offset, limit)
	shown := make([]notes.View, len(found))
	for index := range found {
		shown[index] = found[index].view()
	}
	return shown, total, err
}

func parentOf(ctx context.Context, written *string) (*note, error) {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil, nil
	}
	return visible(ctx, strings.TrimSpace(*written))
}

func get(ctx context.Context, id string) (*notes.View, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	return shown(visible(ctx, id))
}

func shown(found *note, err error) (*notes.View, error) {
	if err != nil {
		return nil, err
	}
	view := found.view()
	return &view, nil
}

func visible(ctx context.Context, written string) (*note, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing()
	}
	found, err := findNote(ctx, id)
	if err != nil {
		return nil, err
	}
	return seen(ctx, found)
}

func seen(ctx context.Context, found *note) (*note, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if found == nil || found.Visibility == notes.Private && !found.writtenBy(scope.UserID) {
		return nil, missing()
	}
	if readable, err := files.CanRead(ctx, found.record); err != nil || !readable {
		if err == nil {
			err = missing()
		}
		return nil, err
	}
	return found, nil
}

func checkBody(written string, problems *fault.Problems) string {
	body := strings.TrimSpace(written)
	switch {
	case body == "":
		problems.Check("body", "must not be empty")
	case utf8.RuneCountInString(body) > longestBody:
		problems.Check("body", "must have at most 50000 characters")
	}
	return body
}

func create(ctx context.Context, wanted notes.New) (*notes.View, error) {
	if err := access.Require(ctx, canCreate); err != nil {
		return nil, err
	}
	subject, err := files.ParseRecord(wanted.RecordType, wanted.RecordID)
	if err != nil {
		return nil, err
	}
	if subject.Type == noteType {
		return nil, fault.Field(refused, "record_type", "notes cannot be attached to notes")
	}
	if err := files.RequireReadable(ctx, subject); err != nil {
		return nil, err
	}
	parent, err := parentOf(ctx, wanted.ParentID)
	if err != nil {
		return nil, err
	}
	added := &note{id: clock.NewID(), record: subject, content: content{Visibility: notes.Team}}
	if wanted.Visibility != nil {
		added.Visibility = *wanted.Visibility
	}
	if parent != nil {
		if parent.record != subject {
			return nil, fault.Field(refused, "parent_id", "a reply must belong to the same record as its note")
		}
		added.Visibility, added.parentID = parent.Visibility, &parent.id
		if parent.parentID != nil {
			added.parentID = parent.parentID
		}
	}
	added.Pinned = parent == nil && wanted.Pinned != nil && *wanted.Pinned
	var problems fault.Problems
	added.Body = checkBody(wanted.Body, &problems)
	if err := problems.Failure(refused); err != nil {
		return nil, err
	}
	if err := checkMentions(ctx, added.Body, nil); err != nil {
		return nil, err
	}
	changes, err := differences(nil, &added.content)
	if err != nil {
		return nil, err
	}
	err = store(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insert(ctx, tx, added, clock.Now()); err != nil {
			return err
		}
		return announce(ctx, tx, added, []string{eventCreated}, announced(&added.content, nil), changes)
	})
	if err != nil {
		return nil, err
	}
	return stored(ctx, added.id)
}

func store(ctx context.Context, work func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func stored(ctx context.Context, id string) (*notes.View, error) {
	found, err := findNote(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return shown(found, err)
}

func manageable(ctx context.Context, id string, permission access.Permission, action string) (*note, error) {
	current, err := visible(ctx, id)
	if err != nil {
		return nil, err
	}
	return current, requireManage(ctx, current, permission, action)
}

func requireManage(ctx context.Context, current *note, permission access.Permission, action string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	within, err := scope.Visible(permission)
	if err != nil {
		return err
	}
	switch {
	case current.writtenBy(scope.UserID):
		return nil
	case current.Visibility == notes.Private:
		return denied(action)
	case within.Reach == access.Organization:
		return nil
	case current.author == nil || within.Reach != access.Team || len(within.TeamIDs) == 0:
		return denied(action)
	}
	shared, err := belongsToAny(ctx, current.author.ID, within.TeamIDs)
	if err == nil && !shared {
		return denied(action)
	}
	return err
}

func update(ctx context.Context, id string, wanted notes.Changes, expected *time.Time) (*notes.View, error) {
	current, err := manageable(ctx, id, canUpdate, "update")
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.updatedAt); err != nil {
		return nil, err
	}
	next := current.content
	if wanted.Body != nil {
		var problems fault.Problems
		next.Body = checkBody(*wanted.Body, &problems)
		if err := problems.Failure(refused); err != nil {
			return nil, err
		}
		if next.Body != current.Body {
			if err := checkMentions(ctx, next.Body, mailtext.Mentions(current.Body)); err != nil {
				return nil, err
			}
		}
	}
	if wanted.Visibility != nil {
		next.Visibility = *wanted.Visibility
	}
	if wanted.Pinned != nil {
		next.Pinned = *wanted.Pinned
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if next.Visibility != current.Visibility && !current.writtenBy(scope.UserID) {
		return nil, denied("change the visibility of")
	}
	return rewrite(ctx, current, next)
}

func pin(ctx context.Context, id string, pinned bool) (*notes.View, error) {
	current, err := manageable(ctx, id, canUpdate, "update")
	if err != nil {
		return nil, err
	}
	next := current.content
	next.Pinned = pinned
	return rewrite(ctx, current, next)
}

func rewrite(ctx context.Context, current *note, next content) (*notes.View, error) {
	changes, err := differences(&current.content, &next)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return shown(current, nil)
	}
	var events, mentions []string
	updatedAt := current.updatedAt
	if current.Body != next.Body || current.Visibility != next.Visibility {
		events, mentions, updatedAt = append(events, eventUpdated), announced(&next, &current.content), clock.Now()
	}
	if current.Pinned != next.Pinned {
		event := eventUnpinned
		if next.Pinned {
			event = eventPinned
		}
		events = append(events, event)
	}
	changed := *current
	changed.content = next
	err = store(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := save(ctx, tx, &changed, updatedAt); err != nil {
			return err
		}
		return announce(ctx, tx, &changed, events, mentions, changes)
	})
	if err != nil {
		return nil, err
	}
	return stored(ctx, current.id)
}

func remove(ctx context.Context, id string) error {
	current, err := manageable(ctx, id, canDelete, "delete")
	if err != nil {
		return err
	}
	changes, err := differences(&current.content, nil)
	if err != nil {
		return err
	}
	return store(ctx, func(ctx context.Context, tx *database.Tx) error {
		if deleted, err := markDeleted(ctx, tx, current.id); err != nil || !deleted {
			return orMissing(err)
		}
		return announce(ctx, tx, current, []string{eventDeleted}, nil, changes)
	})
}

func orMissing(err error) error {
	if err == nil {
		return missing()
	}
	return err
}

func restore(ctx context.Context, written string) (*notes.View, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing()
	}
	deleted, err := findDeleted(ctx, id, clock.Now().Add(-restoreWindow))
	if err != nil {
		return nil, err
	}
	current, err := seen(ctx, deleted)
	if err != nil {
		return nil, err
	}
	if err := requireManage(ctx, current, canDelete, "restore"); err != nil {
		return nil, err
	}
	err = store(ctx, func(ctx context.Context, tx *database.Tx) error {
		if restored, err := markRestored(ctx, tx, current.id); err != nil || !restored {
			return orMissing(err)
		}
		return announce(ctx, tx, current, []string{eventRestored}, nil, nil)
	})
	if err != nil {
		return nil, err
	}
	return stored(ctx, current.id)
}

func checkMentions(ctx context.Context, body string, known []string) error {
	mentioned := mailtext.Mentions(body)
	if len(mentioned) > mostMentions {
		return fault.Field(refused, "body", "must mention at most 50 users")
	}
	added := slices.DeleteFunc(mentioned, func(id string) bool { return slices.Contains(known, id) })
	if len(added) == 0 {
		return nil
	}
	active, err := countActive(ctx, added)
	if err == nil && active != len(added) {
		return fault.Field(refused, "body", "mentions users who are not active members of the organization")
	}
	return err
}

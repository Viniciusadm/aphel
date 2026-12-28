package publication

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/publication"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	largestPayload = 2 << 20
	longestNote    = 280
)

type content struct {
	Format int           `json:"format"`
	Fields record.Values `json:"fields"`
}

type draftValues struct {
	content content
	hash    string
	files   []string
	version *time.Time
}

func digest(value any) (sum string, size int, err error) {
	written, err := payload.Encode(value)
	if err != nil {
		return "", 0, err
	}
	hashed := sha256.Sum256(written)
	return hex.EncodeToString(hashed[:]), len(written), nil
}

func fileIDs(value any, found []string) []string {
	switch value := value.(type) {
	case string:
		if id, ok := clock.ParseID(value); ok {
			return append(found, id)
		}
		var nested any
		if json.Unmarshal([]byte(value), &nested) != nil {
			return found
		}
		if _, written := nested.(string); !written {
			return fileIDs(nested, found)
		}
	case []any:
		for _, item := range value {
			found = fileIDs(item, found)
		}
	case map[string]any:
		for _, item := range value {
			found = fileIDs(item, found)
		}
	}
	return found
}

func (d *definition) draftIn(values record.Values) (*draftValues, error) {
	draft := &draftValues{content: content{Format: d.format, Fields: record.Values{}}}
	for _, mapped := range d.fields {
		value := values[mapped.draft]
		if mapped.file {
			draft.files = fileIDs(value, draft.files)
		}
		draft.content.Fields[mapped.draft] = value
	}
	slices.Sort(draft.files)
	draft.files = slices.Compact(draft.files)
	hash, size, err := digest(map[string]any{"format": draft.content.Format, "fields": draft.content.Fields})
	if err != nil {
		return nil, err
	}
	if size > largestPayload {
		return nil, fault.New(fault.TooLarge, codePayloadTooLarge, "the content is too large to publish")
	}
	draft.hash = hash
	if written, ok := values["updated_at"].(string); ok {
		if version, problem := payload.ParseMoment(written); problem == "" {
			draft.version = &version
		}
	}
	return draft, nil
}

type target struct {
	*definition
	record change.Ref
}

func visibleTarget(ctx context.Context, kind, id string) (*target, error) {
	found, err := definitionOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	known, err := records.Load(ctx, found.entity, id)
	if err != nil {
		return nil, err
	}
	if known == nil {
		return nil, recordNotFound()
	}
	return &target{found, change.Ref{Type: kind, ID: id}}, nil
}

func writtenTarget(ctx context.Context, kind, written string) (*target, error) {
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, recordNotFound()
	}
	return visibleTarget(ctx, strings.TrimSpace(kind), id)
}

func person(ctx context.Context) (string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	if scope.IsSystem() {
		return "", fault.New(fault.Validation, "", "publication commands need a user actor")
	}
	return scope.UserID, nil
}

func expectedVersion(written *time.Time) error {
	if written == nil {
		return invalid("expected_version", "is required: send the version of the saved draft")
	}
	return nil
}

func noteOf(written *string) (*string, error) {
	if written == nil {
		return nil, nil
	}
	note := strings.TrimSpace(*written)
	switch {
	case note == "":
		return nil, nil
	case utf8.RuneCountInString(note) > longestNote:
		return nil, invalid("note", "is too long")
	}
	return &note, nil
}

func capture(ctx context.Context, input publication.CaptureInput) (*revision, error) {
	user, err := person(ctx)
	if err != nil {
		return nil, err
	}
	of, err := writtenTarget(ctx, input.RecordType, input.RecordID)
	if err != nil {
		return nil, err
	}
	if err := of.mayEdit(ctx); err != nil {
		return nil, err
	}
	if err := expectedVersion(input.ExpectedVersion); err != nil {
		return nil, err
	}
	note, err := noteOf(input.Note)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var captured *revision
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := checkVersion(ctx, tx, of, *input.ExpectedVersion); err != nil {
			return err
		}
		captured, err = captureIn(ctx, tx, of, input.ExpectedVersion, note, &user)
		return err
	})
	return captured, err
}

func checkVersion(ctx context.Context, tx *database.Tx, of *target, expected time.Time) error {
	current, err := records.LockVersion(ctx, tx, of.entity, of.record.ID)
	if err != nil {
		return err
	}
	if current == nil {
		return records.Missing()
	}
	return crud.CheckVersion(&expected, *current)
}

func captureIn(ctx context.Context, tx *database.Tx, of *target, version *time.Time, note, user *string) (*revision, error) {
	stored, err := records.Locked(ctx, tx, of.entity, of.record.ID)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, recordNotFound()
	}
	draft, err := of.draftIn(stored.Values)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	version = cmp.Or(version, draft.version, &now)
	if _, err := lockSubject(ctx, tx, of.record); err != nil {
		return nil, err
	}
	number, err := nextNumber(ctx, tx, of.record)
	if err != nil {
		return nil, err
	}
	added := &revision{
		ID: clock.NewID(), RecordType: of.record.Type, RecordID: of.record.ID, Number: number, Format: of.format, Payload: draft.content, PayloadHash: draft.hash,
		DraftVersion: clock.ExactAt(*version), Note: note, CreatedBy: user, CreatedAt: clock.ExactAt(now),
	}
	if title, ok := draft.content.Fields[of.entity.Title].(string); ok && title != "" {
		added.title = &title
	}
	if err := insertRevision(ctx, tx, added, draft.files); err != nil {
		return nil, err
	}
	return added, change.Record(ctx, tx, change.Mutation{Record: &of.record, Type: publication.EventCaptured, Payload: map[string]any{
		"revision_id": added.ID, "number": number, "payload_hash": added.PayloadHash,
	}})
}

func readRevision(ctx context.Context, written string) (*revision, error) {
	found, _, err := revisionTarget(ctx, written)
	if err != nil && !transient(err) {
		return nil, revisionNotFound()
	}
	return found, err
}

func revisionTarget(ctx context.Context, written string) (*revision, *target, error) {
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, nil, revisionNotFound()
	}
	found, err := revisionByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if found == nil {
		return nil, nil, revisionNotFound()
	}
	of, err := visibleTarget(ctx, found.RecordType, found.RecordID)
	return found, of, err
}

func restore(ctx context.Context, input publication.RestoreInput) (record.Values, error) {
	if _, err := person(ctx); err != nil {
		return nil, err
	}
	found, of, err := revisionTarget(ctx, input.RevisionID)
	if err != nil {
		return nil, err
	}
	if err := of.mayEdit(ctx); err != nil {
		return nil, err
	}
	if err := expectedVersion(input.ExpectedVersion); err != nil {
		return nil, err
	}
	values := record.Values{"_expected_updated_at": clock.ExactText(*input.ExpectedVersion)}
	for _, mapped := range of.fields {
		if value, kept := found.Payload.Fields[mapped.draft]; kept {
			values[mapped.draft] = value
		}
	}
	return records.Rewrite(ctx, of.entity, of.record.ID, values)
}

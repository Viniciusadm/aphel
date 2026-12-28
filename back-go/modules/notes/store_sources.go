package notes

import (
	"context"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/contracts/notes"
	"aphel/contracts/privacy"
	"aphel/contracts/search"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/mailtext"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/redaction"
	"aphel/tenant"
	"aphel/text"
)

const (
	canManagePrivacy access.Permission = "privacy.manage"

	mostSearched   = 50
	longestExcerpt = 200
)

type merged struct{}

func (merged) Move(ctx context.Context, tx *database.Tx, kind, from, to string) (map[string]int64, error) {
	moved, err := database.Exec(ctx, tx, "UPDATE notes SET record_id = ? WHERE record_type = ? AND record_id = ?", to, kind, from)
	return map[string]int64{"notes": moved}, err
}

type activity struct{}

func (activity) RecordType() string { return noteType }

func (activity) Restrict(ctx context.Context, s *database.Statement, plans []*query.Plan) error {
	scope, err := access.From(ctx)
	if err != nil || !scope.Has(canRead) {
		return err
	}
	s.Add(" OR (e.record_type = ? AND e.event_type = ? AND e.record_id IN (SELECT n.id FROM notes n WHERE n.deleted_at IS NULL "+
		"AND (n.visibility = 'team' OR n.author_id = ?) AND (FALSE", noteType, eventCreated, scope.UserID)
	for _, plan := range plans {
		s.Add(" OR (n.record_type = ? AND n.record_id IN (", plan.Entity.Type).Append(plan.IDs()).Add("))")
	}
	s.Add(")))")
	return nil
}

func (activity) Targets(ctx context.Context, ids []string) (map[string]dashboard.Target, error) {
	targets := map[string]dashboard.Target{}
	if len(ids) == 0 {
		return targets, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	_, err = database.Select(ctx, db, func(row database.Row) (found dashboard.Target, err error) {
		var id string
		err = row.Scan(&id, &found.RecordType, &found.RecordID)
		targets[id] = found
		return found, err
	}, database.NewStatement("SELECT id, record_type, record_id FROM notes WHERE id IN ").AddList(ids))
	return targets, err
}

var timelineSource = &timeline.Source{
	Key:     "note",
	Kinds:   []timeline.Kind{{Key: "note", Labels: field.Localized("Notes", "Notas"), HiddenPrefixes: []string{"note."}}},
	Entries: timelineEntries,
}

func timelineEntries(ctx context.Context, request *timeline.Request) ([]timeline.Entry, error) {
	scope, err := access.From(ctx)
	if err != nil || !request.Wants("note") || !scope.Has(canRead) {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement(uncounted+"n.record_type = ? AND n.record_id = ? AND n.deleted_at IS NULL AND (n.visibility = 'team' OR n.author_id = ?)",
		request.Subject.Type, request.Subject.ID, scope.UserID)
	request.Cursor.Before(statement, "n.created_at", "n.id", "note:")
	found, err := database.Select(ctx, db, scan, statement.Add(" ORDER BY n.created_at DESC, n.id DESC LIMIT ?", request.Limit))
	entries := make([]timeline.Entry, len(found))
	for index := range found {
		one := &found[index]
		entries[index] = timeline.Entry{
			ID: "note:" + one.id, Kind: "note", OccurredAt: one.createdAt, Actor: one.author, Title: preview(one.Body), Body: &one.Body,
			Metadata: map[string]any{
				"note_id": one.id, "visibility": one.Visibility, "pinned": one.Pinned, "author_id": one.authorID(), "updated_at": clock.Text(one.updatedAt),
			},
		}
	}
	return entries, err
}

var searchContent = &search.Content{
	Key:     "notes",
	Read:    canRead,
	Applies: func(context.Context, string) (bool, error) { return true, nil },
	Load:    searchableTexts,
	Listens: []string{eventCreated, eventUpdated, eventDeleted},
	Affected: func(_ context.Context, event change.Event) ([]search.Refresh, error) {
		subject := subjectOf(event.Payload)
		if subject == nil {
			return nil, nil
		}
		return []search.Refresh{{Type: subject.Type, IDs: []string{subject.ID}}}, nil
	},
}

func searchableTexts(ctx context.Context, kind string, ids []string) (map[string]string, error) {
	texts := map[string]string{}
	if len(ids) == 0 {
		return texts, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT record_id, body FROM (SELECT record_id, body, ROW_NUMBER() OVER (PARTITION BY record_id ORDER BY pinned DESC, created_at DESC) AS place "+
		"FROM notes WHERE deleted_at IS NULL AND visibility = ? AND record_type = ? AND record_id IN ", notes.Team, kind).AddList(ids)
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		var body string
		err = row.Scan(&id, &body)
		if texts[id] != "" {
			texts[id] += "\n"
		}
		texts[id] += mailtext.MentionsAsText(body)
		return id, err
	}, statement.Add(") ranked WHERE place <= ? ORDER BY record_id, place", mostSearched))
	return texts, err
}

var privacySource = &privacy.Source{
	Key:    "notes",
	Labels: field.Localized("Notes", "Notas"),
	Available: func(ctx context.Context) (bool, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return false, err
		}
		return redaction.TableExists(ctx, db, "notes")
	},
	Search:   mentioningSubject,
	Existing: existingNotes,
	Snapshot: exportNotes,
	Erase:    eraseNotes,
	Redact: func(ctx context.Context, tx *database.Tx, wanted *redaction.Redaction) (int, error) {
		return wanted.Rewrite(ctx, tx, "notes", "body")
	},
	Inactive: func(_ context.Context, s *database.Statement, kind string, threshold time.Time) error {
		s.Add(" AND NOT EXISTS(SELECT 1 FROM notes n WHERE n.record_type = ? AND n.record_id = r.id AND n.updated_at >= ?)", kind, threshold)
		return nil
	},
}

func mentioningSubject(ctx context.Context, subject *redaction.Subject, related []change.Ref, limit int) ([]privacy.Item, error) {
	if err := access.Require(ctx, canManagePrivacy); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement(uncounted + "(")
	subject.AddMatch(statement, "n.body")
	if len(related) > 0 {
		redaction.AddRefs(statement.Add(" OR "), "n.record_type", "n.record_id", related)
	}
	found, err := database.Select(ctx, db, scan, statement.Add(") ORDER BY n.created_at DESC, n.id LIMIT ?", limit))
	items := make([]privacy.Item, len(found))
	for index := range found {
		one := &found[index]
		excerpt, reason := text.Cut(one.Body, longestExcerpt), "mention"
		if slices.Contains(related, one.record) {
			reason = "record"
		}
		items[index] = privacy.Item{
			Target: privacy.Target{Source: "notes", ID: one.id}, Record: &one.record, Title: preview(one.Body), Excerpt: &excerpt, Reason: reason,
			Metadata: map[string]any{"created_at": clock.Instant{Time: one.createdAt}, "visibility": one.Visibility},
		}
	}
	return items, err
}

func targets(ctx context.Context, written []string) ([]string, error) {
	if err := access.Require(ctx, canManagePrivacy); err != nil {
		return nil, err
	}
	ids := make([]string, len(written))
	for index, text := range written {
		id, valid := clock.ParseID(text)
		if !valid {
			return nil, fault.New(fault.Validation, "", "invalid note privacy target")
		}
		ids[index] = id
	}
	return ids, nil
}

func existingNotes(ctx context.Context, written []string) ([]string, error) {
	ids, err := targets(ctx, written)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT id FROM notes WHERE id IN ").AddList(ids))
}

func chosen(statement *database.Statement, related []change.Ref, ids []string) *database.Statement {
	statement.Add("(FALSE")
	if len(ids) > 0 {
		statement.Add(" OR n.id IN ").AddList(ids)
	}
	if len(related) > 0 {
		redaction.AddRefs(statement.Add(" OR "), "n.record_type", "n.record_id", related)
	}
	return statement.Add(")")
}

func exportNotes(ctx context.Context, related []change.Ref, written []string) (*privacy.Snapshot, error) {
	ids, err := targets(ctx, written)
	if err != nil || len(related)+len(ids) == 0 {
		return &privacy.Snapshot{}, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, scan, chosen(database.NewStatement(uncounted), related, ids).Add(" ORDER BY n.created_at, n.id"))
	snapshot := &privacy.Snapshot{}
	for index := range found {
		one := &found[index]
		var author *string
		if one.author != nil {
			author = &one.author.Name
		}
		snapshot.Identifiers = append(snapshot.Identifiers, one.Body)
		snapshot.Data = append(snapshot.Data, map[string]any{
			"id": one.id, "record": map[string]any{"record_type": one.record.Type, "id": one.record.ID}, "body": one.Body, "visibility": one.Visibility,
			"author": author, "created_at": clock.Instant{Time: one.createdAt}, "updated_at": clock.Instant{Time: one.updatedAt},
		})
	}
	return snapshot, err
}

func eraseNotes(ctx context.Context, tx *database.Tx, request *privacy.Request) (privacy.Erased, error) {
	ids, err := targets(ctx, request.Items)
	if err != nil || len(request.Records)+len(ids) == 0 {
		return privacy.Erased{}, err
	}
	found, err := database.Select(ctx, tx, database.Value[string],
		chosen(database.NewStatement("SELECT n.id FROM notes n WHERE "), request.Records, ids).Add(" FOR UPDATE"))
	if err != nil || len(found) == 0 {
		return privacy.Erased{}, err
	}
	if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM notes WHERE id IN ").AddList(found)); err != nil {
		return privacy.Erased{}, err
	}
	for _, id := range found {
		if err := records.Purged(ctx, tx, &record.Entity{Type: noteType}, change.Ref{Type: noteType, ID: id}); err != nil {
			return privacy.Erased{}, err
		}
	}
	return privacy.Erased{Affected: len(found)}, nil
}

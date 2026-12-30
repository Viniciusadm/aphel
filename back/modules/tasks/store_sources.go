package tasks

import (
	"context"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/notifications"
	"aphel/contracts/privacy"
	"aphel/contracts/tasks"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/query"
	"aphel/redaction"
	"aphel/tenant"
	"aphel/text"
	"aphel/worktime"
)

const (
	canManagePrivacy access.Permission = "privacy.manage"

	longestExcerpt = 200
	mostReminders  = 1000
	longestMeeting = 8 * 24 * time.Hour
)

func relatedTo(subject change.Ref) query.Node {
	return query.Matching("({record}.record_type = ? AND {record}.record_id = ?) OR {record}.id IN (SELECT l.activity_id FROM task_links l WHERE l.record_type = ? AND l.record_id = ?)",
		subject.Type, subject.ID, subject.Type, subject.ID)
}

func ownersOf(ctx context.Context, ids []string) (map[string]*files.User, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]*files.User, len(ids))
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		var owner, name *string
		err = row.Scan(&id, &owner, &name)
		owners[id] = person(owner, name)
		return id, err
	}, database.NewStatement("SELECT a.id, a.owner_id, u.display_name FROM tasks a LEFT JOIN users u ON u.id = a.owner_id WHERE a.id IN ").AddList(ids))
	return owners, err
}

func busySpans(ctx context.Context, ownerID string, from, to time.Time, except string) ([]worktime.Span, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT due_at, DATE_ADD(due_at, INTERVAL duration_minutes MINUTE) FROM tasks WHERE owner_id = ? AND status = 'open' AND deleted_at IS NULL "+
		"AND duration_minutes > 0 AND due_at < ? AND due_at >= ?", ownerID, to, from.Add(-longestMeeting))
	if except != "" {
		statement.Add(" AND id <> ?", except)
	}
	found, err := database.Select(ctx, db, func(row database.Row) (span worktime.Span, err error) { return span, row.Scan(&span.From, &span.To) }, statement)
	return slices.DeleteFunc(found, func(span worktime.Span) bool { return !span.To.After(from) }), err
}

type merged struct{}

func (merged) Move(ctx context.Context, tx *database.Tx, kind, from, to string) (map[string]int64, error) {
	total := int64(0)
	for _, statement := range []string{
		"UPDATE tasks SET record_id = ? WHERE record_type = ? AND record_id = ?", "UPDATE IGNORE task_links SET record_id = ? WHERE record_type = ? AND record_id = ?",
	} {
		moved, err := database.Exec(ctx, tx, statement, to, kind, from)
		if err != nil {
			return nil, err
		}
		total += moved
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM task_links WHERE record_type = ? AND record_id = ?", kind, from)
	return map[string]int64{"tasks": total}, err
}

func openTasksDue(ctx context.Context, ownerID *string, from, to time.Time, limit int) ([]notifications.DueTask, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT a.id, a.owner_id, a.title, a.due_at FROM tasks a JOIN users m ON m.id = a.owner_id "+
		"WHERE a.status = 'open' AND a.deleted_at IS NULL AND m.status = 'active' AND a.due_at > ? AND a.due_at <= ?", from, to)
	if ownerID != nil {
		statement.Add(" AND a.owner_id = ?", *ownerID)
	}
	return database.Select(ctx, db, func(row database.Row) (due notifications.DueTask, err error) {
		return due, row.Scan(&due.ID, &due.OwnerID, &due.Title, &due.DueAt)
	}, statement.Add(" ORDER BY a.due_at, a.id LIMIT ?", limit))
}

type reminders struct{}

func (reminders) Due(ctx context.Context, since, now time.Time, limit int) ([]tasks.Reminder, error) {
	if limit < 1 || limit > mostReminders {
		return nil, fault.New(fault.Validation, "", "task reminder limit must be between 1 and 1000")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (due tasks.Reminder, err error) {
		return due, row.Scan(&due.ID, &due.OwnerID, &due.Title, &due.DueAt, &due.At, &due.MinutesBefore)
	}, "SELECT a.id, a.owner_id, a.title, a.due_at, a.reminder_at, COALESCE(a.reminder_minutes_before, 0) FROM tasks a JOIN users m ON m.id = a.owner_id "+
		"WHERE a.status = 'open' AND a.reminder_sent_at IS NULL AND a.reminder_at > ? AND a.reminder_at <= ? AND a.deleted_at IS NULL AND a.due_at IS NOT NULL "+
		"AND m.status = 'active' ORDER BY a.reminder_at, a.id LIMIT ?", since, now, limit)
}

func (reminders) Sent(ctx context.Context, reminder *tasks.Reminder, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE tasks SET reminder_sent_at = ?, updated_at = updated_at WHERE id = ? AND reminder_at = ? AND reminder_sent_at IS NULL",
		now, reminder.ID, reminder.At)
	return err
}

func timelineActivities(ctx context.Context, request *timeline.Request) ([]activity, error) {
	plan, err := query.Prepare(ctx, entity, &query.Query{Archived: query.WithArchived, Limit: 1})
	if err != nil {
		return nil, err
	}
	plan.Filter = append(plan.Filter, relatedTo(request.Subject))
	if err := plan.Constrain(ctx); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement(selection + "a.id IN (").Append(plan.IDs()).Add(")")
	request.Cursor.Before(statement, "COALESCE(a.completed_at, a.created_at)", "a.id", "activity:")
	return database.Select(ctx, db, scanActivity, statement.Add(" ORDER BY COALESCE(a.completed_at, a.created_at) DESC, a.id DESC LIMIT ?", request.Limit))
}

var privacySource = &privacy.Source{
	Key: "tasks", EntityType: kind, Labels: field.Localized("Tasks", "Tarefas"),
	Available: func(ctx context.Context) (bool, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return false, err
		}
		return redaction.TableExists(ctx, db, "tasks")
	},
	Search:   mentioningSubject,
	Existing: existingTasks,
	Snapshot: exportTasks,
	Erase: func(_ context.Context, _ *database.Tx, request *privacy.Request) (privacy.Erased, error) {
		if len(request.Items) > 0 {
			return privacy.Erased{}, fault.New(fault.Validation, "", "task privacy targets must be canonical records")
		}
		return privacy.Erased{}, nil
	},
	Redact: func(ctx context.Context, tx *database.Tx, wanted *redaction.Redaction) (int, error) {
		titles, err := wanted.Rewrite(ctx, tx, "tasks", titleField)
		if err != nil {
			return 0, err
		}
		descriptions, err := wanted.Rewrite(ctx, tx, "tasks", descriptionField)
		return titles + descriptions, err
	},
	Inactive: func(_ context.Context, s *database.Statement, kind string, threshold time.Time) error {
		s.Add(" AND NOT EXISTS(SELECT 1 FROM tasks a WHERE a.record_type = ? AND a.record_id = r.id AND a.updated_at >= ?)", kind, threshold)
		s.Add(" AND NOT EXISTS(SELECT 1 FROM task_links l JOIN tasks a ON a.id = l.activity_id WHERE l.record_type = ? AND l.record_id = r.id AND a.updated_at >= ?)", kind, threshold)
		return nil
	},
}

func aboutRecords(statement *database.Statement, related []change.Ref) *database.Statement {
	if statement.Add("(FALSE"); len(related) > 0 {
		redaction.AddRefs(statement.Add(" OR "), "a.record_type", "a.record_id", related)
		redaction.AddRefs(statement.Add(" OR a.id IN (SELECT l.activity_id FROM task_links l WHERE "), "l.record_type", "l.record_id", related)
		statement.Add(")")
	}
	return statement.Add(")")
}

func instant(moment *time.Time) any {
	if moment == nil {
		return nil
	}
	return clock.Instant{Time: *moment}
}

func mentioningSubject(ctx context.Context, subject *redaction.Subject, related []change.Ref, limit int) ([]privacy.Item, error) {
	if err := access.Require(ctx, canManagePrivacy); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT a.id, a.title, a.description, a.status, a.due_at FROM tasks a WHERE (")
	subject.AddMatch(statement, "a.title")
	subject.AddMatch(statement.Add(" OR "), "COALESCE(a.description, '')")
	aboutRecords(statement.Add(" OR "), related)
	return database.Select(ctx, db, func(row database.Row) (found privacy.Item, err error) {
		var id, state string
		var due *time.Time
		if err = row.Scan(&id, &found.Title, &found.Excerpt, &state, &due); err != nil {
			return found, err
		}
		if found.Excerpt != nil {
			short := text.Cut(*found.Excerpt, longestExcerpt)
			found.Excerpt = &short
		}
		found.Target, found.Record, found.Reason = privacy.Target{Source: "tasks", ID: id}, &change.Ref{Type: kind, ID: id}, "mention"
		found.Metadata = map[string]any{statusField: state, dueField: instant(due)}
		return found, nil
	}, statement.Add(") ORDER BY a.created_at DESC, a.id LIMIT ?", limit))
}

func existingTasks(ctx context.Context, written []string) ([]string, error) {
	if err := access.Require(ctx, canManagePrivacy); err != nil {
		return nil, err
	}
	ids := make([]string, len(written))
	for index, text := range written {
		id, valid := clock.ParseID(text)
		if !valid {
			return nil, fault.New(fault.Validation, "", "invalid task privacy target")
		}
		ids[index] = id
	}
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT id FROM tasks WHERE id IN ").AddList(ids))
}

func exportTasks(ctx context.Context, related []change.Ref, _ []string) (*privacy.Snapshot, error) {
	if err := access.Require(ctx, canManagePrivacy); err != nil || len(related) == 0 {
		return &privacy.Snapshot{}, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	snapshot := &privacy.Snapshot{}
	_, err = database.Select(ctx, db, func(row database.Row) (id string, err error) {
		var title, state, priority string
		var description, kind, recordType, recordID, latitude, longitude *string
		var accuracy *int
		var due, completed, created, captured *time.Time
		err = row.Scan(&id, &title, &description, &state, &priority, &due, &completed, &created, &recordType, &recordID, &latitude, &longitude, &accuracy, &captured, &kind)
		snapshot.Identifiers = append(snapshot.Identifiers, map[string]any{titleField: title, descriptionField: description})
		snapshot.Data = append(snapshot.Data, map[string]any{
			"id": id, titleField: title, descriptionField: description, "activity_type": kind, statusField: state, priorityField: priority,
			recordTypeField: recordType, recordIDField: recordID, dueField: instant(due), completedField: instant(completed), "created_at": instant(created),
			"location": map[string]any{"latitude": latitude, "longitude": longitude, "accuracy_m": accuracy, "captured_at": instant(captured)},
		})
		return id, err
	}, aboutRecords(database.NewStatement("SELECT a.id, a.title, a.description, a.status, a.priority, a.due_at, a.completed_at, a.created_at, a.record_type, a.record_id, "+
		"a.location_latitude, a.location_longitude, a.location_accuracy_m, a.location_captured_at, t.name FROM tasks a "+
		"LEFT JOIN task_types t ON t.id = a.activity_type_id WHERE "), related).Add(" ORDER BY a.created_at, a.id"))
	return snapshot, err
}

func typeKeys(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findTypes(ctx, db, true)
	keys := make(map[string]string, len(found))
	for index := range found {
		keys[found[index].ID] = found[index].Key
	}
	return keys, err
}

func hasRead(ctx context.Context) (bool, error) {
	scope, err := access.From(ctx)
	return err == nil && scope.Has(crm.ReadTasks), err
}

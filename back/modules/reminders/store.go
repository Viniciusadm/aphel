package reminders

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/tenant"
)

const columns = "SELECT r.id, r.record_type, r.record_id, r.remind_at, r.note, r.status, r.sent_at, r.created_at, r.updated_at FROM reminders r"

func reference(kind, id *string) *change.Ref {
	if kind == nil || id == nil {
		return nil
	}
	return &change.Ref{Type: *kind, ID: *id}
}

func parts(record *change.Ref) (kind, id *string) {
	if record == nil {
		return nil, nil
	}
	return &record.Type, &record.ID
}

func scan(row database.Row) (found reminder, err error) {
	var kind, record *string
	err = row.Scan(&found.id, &kind, &record, &found.remindAt, &found.note, &found.status, &found.sentAt, &found.createdAt, &found.updatedAt)
	found.record = reference(kind, record)
	return found, err
}

func (f filter) apply(s *database.Statement, userID string) *database.Statement {
	s.Add(" WHERE r.user_id = ?", userID)
	if f.status != "" {
		s.Add(" AND r.status = ?", f.status)
	}
	if f.record != nil {
		s.Add(" AND r.record_type = ? AND r.record_id = ?", f.record.Type, f.record.ID)
	}
	return s
}

func findPage(ctx context.Context, userID string, chosen filter, offset, limit int) ([]reminder, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], chosen.apply(database.NewStatement("SELECT COUNT(*) FROM reminders r"), userID))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, scan, chosen.apply(database.NewStatement(columns), userID).
		Add(" ORDER BY r.remind_at, r.id LIMIT ? OFFSET ?", limit, offset))
	return found, *total, err
}

func findReminder(ctx context.Context, userID, id string) (*reminder, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scan, columns+" WHERE r.user_id = ? AND r.id = ?", userID, id)
}

func insert(ctx context.Context, userID string, added *reminder, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	kind, id := parts(added.record)
	_, err = database.Exec(ctx, db, "INSERT INTO reminders (id, user_id, record_type, record_id, remind_at, note, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		added.id, userID, kind, id, added.remindAt, added.note, added.status, now, now)
	return err
}

func save(ctx context.Context, userID string, changed *reminder, now time.Time) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	kind, id := parts(changed.record)
	saved, err := database.Exec(ctx, db, "UPDATE reminders SET sent_at = IF(? = 'pending', NULL, sent_at), record_type = ?, record_id = ?, remind_at = ?, note = ?, status = ?, updated_at = ? WHERE user_id = ? AND id = ?",
		changed.status, kind, id, changed.remindAt, changed.note, changed.status, now, userID, changed.id)
	return saved == 1, err
}

func deleteReminder(ctx context.Context, userID, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	removed, err := database.Exec(ctx, db, "DELETE FROM reminders WHERE user_id = ? AND id = ?", userID, id)
	return removed == 1, err
}

func findDue(ctx context.Context, since, now time.Time) ([]due, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found due, err error) {
		var kind, record *string
		err = row.Scan(&found.id, &found.userID, &kind, &record, &found.note, &found.remindAt)
		found.record = reference(kind, record)
		return found, err
	}, "SELECT r.id, r.user_id, r.record_type, r.record_id, r.note, r.remind_at FROM reminders r JOIN users m ON m.id = r.user_id "+
		"WHERE r.status = 'pending' AND r.remind_at > ? AND r.remind_at <= ? AND m.status = 'active' ORDER BY r.remind_at, r.id LIMIT ?", since, now, mostPerRun)
}

func markSent(ctx context.Context, sent *due, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE reminders SET status = 'sent', sent_at = ?, updated_at = ? WHERE id = ? AND status = 'pending' AND remind_at = ?",
		now, now, sent.id, sent.remindAt)
	return err
}

package notifications

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/files"
	"aphel/jobs"
	"aphel/tenant"
	"aphel/text"
)

const (
	longestTitle = 255

	selected = "SELECT n.id, n.user_id, n.kind, n.title, n.body, n.record_type, n.record_id, n.actor_id, au.display_name, n.link, n.data, n.read_at, n.emailed_at, n.created_at " +
		"FROM notifications n LEFT JOIN users au ON au.id = n.actor_id WHERE "
)

type kept struct {
	notifications.View
	userID    string
	emailedAt *time.Time
}

func scan(row database.Row) (found kept, err error) {
	var recordType, recordID, actorID, actorName *string
	var data database.Stored[map[string]any]
	err = row.Scan(&found.ID, &found.userID, &found.Kind, &found.Title, &found.Body, &recordType, &recordID, &actorID, &actorName,
		&found.Link, &data, &found.ReadAt, &found.emailedAt, &found.CreatedAt)
	found.Data = data.Value
	if recordType != nil && recordID != nil {
		found.Record = &change.Ref{Type: *recordType, ID: *recordID}
	}
	if actorID != nil && actorName != nil {
		found.Actor = &files.User{ID: *actorID, Name: *actorName}
	}
	return found, err
}

func findInbox(ctx context.Context, userID string, unread bool, after *cursor, limit int) ([]kept, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement(selected+"n.user_id = ? AND n.in_app = TRUE", userID)
	if unread {
		statement.Add(" AND n.read_at IS NULL")
	}
	if after != nil {
		statement.Add(" AND (n.created_at < ? OR (n.created_at = ? AND n.id < ?))", after.moment, after.moment, after.id)
	}
	return database.Select(ctx, db, scan, statement.Add(" ORDER BY n.created_at DESC, n.id DESC LIMIT ?", limit))
}

func findDeliverable(ctx context.Context, id string) (*kept, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scan, selected+"n.id = ?", id)
}

func countUnread(ctx context.Context, userID string) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int64], "SELECT COUNT(*) FROM notifications WHERE user_id = ? AND in_app = TRUE AND read_at IS NULL", userID)
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func execute(ctx context.Context, statement string, arguments ...any) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, statement, arguments...)
}

func markAllRead(ctx context.Context, userID string) (int64, error) {
	return execute(ctx, "UPDATE notifications SET read_at = ? WHERE user_id = ? AND in_app = TRUE AND read_at IS NULL", clock.Now(), userID)
}

func markRead(ctx context.Context, userID, id string) (bool, error) {
	changed, err := execute(ctx, "UPDATE notifications SET read_at = ? WHERE user_id = ? AND id = ? AND in_app = TRUE AND read_at IS NULL", clock.Now(), userID, id)
	if err != nil || changed > 0 {
		return changed > 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[int], "SELECT 1 FROM notifications WHERE user_id = ? AND id = ? AND in_app = TRUE", userID, id)
	return found != nil, err
}

func markEmailed(ctx context.Context, id string) error {
	_, err := execute(ctx, "UPDATE notifications SET emailed_at = ? WHERE id = ? AND emailed_at IS NULL", clock.Now(), id)
	return err
}

func insert(ctx context.Context, tx *database.Tx, written fresh) error {
	data := written.Data
	if data == nil {
		data = map[string]any{}
	}
	document, err := database.JSON(data)
	if err != nil {
		return err
	}
	var recordType, recordID *string
	if written.Record != nil {
		recordType, recordID = &written.Record.Type, &written.Record.ID
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO notifications (id, user_id, kind, title, body, record_type, record_id, actor_id, link, data, dedupe_key, in_app, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		written.id, written.Recipient, written.Kind, text.Cut(written.Title, longestTitle), written.Body, recordType, recordID, written.ActorID, written.Link,
		document, written.DedupeKey, written.inApp, written.moment)
	return err
}

func forget(ctx context.Context, readBefore, createdBefore time.Time) error {
	if err := jobs.Purge(ctx, "DELETE FROM notifications WHERE read_at IS NOT NULL AND read_at < ? LIMIT ?", readBefore); err != nil {
		return err
	}
	return jobs.Purge(ctx, "DELETE FROM notifications WHERE created_at < ? LIMIT ?", createdBefore)
}

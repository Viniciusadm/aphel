package telephony

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"aphel/database"
	"aphel/tenant"
)

const (
	contactsAtOnce = 200
	selectSession  = "SELECT id, user_id, view_id, name, script, status, position, total, completed_at, created_at, updated_at FROM call_sessions WHERE "
	selectItems    = "SELECT position, contact_id, status, activity_id, outcome_key, handled_at FROM call_session_items WHERE session_id = ? "
)

func scanSession(row database.Row) (found session, err error) {
	return found, row.Scan(&found.ID, &found.userID, &found.ViewID, &found.Name, &found.Script, &found.Status, &found.Position, &found.Total,
		&found.CompletedAt, &found.CreatedAt, &found.UpdatedAt)
}

func scanItem(row database.Row) (found sessionItem, err error) {
	return found, row.Scan(&found.Position, &found.ContactID, &found.Status, &found.ActivityID, &found.OutcomeKey, &found.HandledAt)
}

func insertSession(ctx context.Context, tx *database.Tx, started *session, contacts []string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO call_sessions (id, user_id, view_id, name, script, status, position, total, completed_at, created_at, updated_at) VALUES ("+database.Marks(11)+")",
		started.ID, started.userID, started.ViewID, started.Name, started.Script, started.Status, started.Position, started.Total, started.CompletedAt, started.CreatedAt, started.UpdatedAt)
	if err != nil {
		return err
	}
	position := 0
	for chunk := range slices.Chunk(contacts, contactsAtOnce) {
		statement := database.NewStatement("INSERT INTO call_session_items (session_id, position, contact_id, status) VALUES ")
		for index, contact := range chunk {
			if index > 0 {
				statement.Add(", ")
			}
			statement.Add("(?, ?, ?, ?)", started.ID, position, contact, itemPending)
			position++
		}
		if _, err := database.Run(ctx, tx, statement); err != nil {
			return err
		}
	}
	return nil
}

func findSession(ctx context.Context, id string) (*session, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanSession, selectSession+"id = ?", id)
}

func lockSession(ctx context.Context, tx *database.Tx, id string) (*session, error) {
	return database.First(ctx, tx, scanSession, selectSession+"id = ? FOR UPDATE", id)
}

func saveSession(ctx context.Context, tx *database.Tx, changed *session) error {
	_, err := database.Exec(ctx, tx, "UPDATE call_sessions SET status = ?, position = ?, completed_at = ?, updated_at = ? WHERE id = ?",
		changed.Status, changed.Position, changed.CompletedAt, changed.UpdatedAt, changed.ID)
	return err
}

func sessionsOf(ctx context.Context, userID string, activeOnly bool, offset, limit int) (total int, found []session, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, nil, err
	}
	condition := "user_id = ?"
	if activeOnly {
		condition += " AND status = 'active'"
	}
	if total, err = counted(ctx, db, "call_sessions WHERE "+condition, userID); err != nil {
		return 0, nil, err
	}
	found, err = database.All(ctx, db, scanSession, selectSession+condition+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", userID, limit, offset)
	return total, found, err
}

func itemsOf(ctx context.Context, sessionID string, offset, limit int) (total int, found []sessionItem, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, nil, err
	}
	if total, err = counted(ctx, db, "call_session_items WHERE session_id = ?", sessionID); err != nil {
		return 0, nil, err
	}
	found, err = database.All(ctx, db, scanItem, selectItems+"ORDER BY position LIMIT ? OFFSET ?", sessionID, limit, offset)
	return total, found, err
}

func counted(ctx context.Context, q database.Querier, from, argument string) (int, error) {
	total, err := database.First(ctx, q, database.Value[int], "SELECT COUNT(*) FROM "+from, argument)
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func itemAt(ctx context.Context, sessionID string, position uint32) (*sessionItem, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanItem, selectItems+"AND position = ?", sessionID, position)
}

func countItems(ctx context.Context, sessionID string) (*counts, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found counts, err error) {
		return found, row.Scan(&found.Pending, &found.Logged, &found.Skipped)
	}, "SELECT COUNT(CASE WHEN status = 'pending' THEN 1 END), COUNT(CASE WHEN status = 'logged' THEN 1 END), COUNT(CASE WHEN status = 'skipped' THEN 1 END) "+
		"FROM call_session_items WHERE session_id = ?", sessionID)
}

func markItem(ctx context.Context, tx *database.Tx, sessionID string, marked *sessionItem, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE call_session_items SET status = ?, activity_id = COALESCE(?, activity_id), outcome_key = COALESCE(?, outcome_key), handled_at = ? "+
		"WHERE session_id = ? AND position = ?", marked.Status, marked.ActivityID, marked.OutcomeKey, at, sessionID, marked.Position)
	return err
}

func nextPending(ctx context.Context, tx *database.Tx, sessionID string, after uint32) (position uint32, found bool, err error) {
	next, err := database.First(ctx, tx, database.Value[sql.Null[uint32]], "SELECT position FROM call_session_items WHERE session_id = ? AND status = 'pending' "+
		"ORDER BY position > ? DESC, position LIMIT 1", sessionID, after)
	if err != nil || next == nil {
		return 0, false, err
	}
	return next.V, next.Valid, nil
}

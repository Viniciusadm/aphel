package email

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/tenant"
)

const selectMailbox = "SELECT m.id, m.user_id, m.provider, m.address, m.display_name, m.status, m.status_reason, m.settings, m.sync_cursor, m.history_days, " +
	"m.default_visibility, m.sync_started_at, m.last_synced_at, m.created_at, m.updated_at FROM mailboxes m WHERE "

func scanMailbox(row database.Row) (*Mailbox, error) {
	found, settings := new(Mailbox), database.Stored[mailboxes.Settings]{}
	err := row.Scan(&found.ID, &found.ownerID, &found.Provider, &found.Address, &found.DisplayName, &found.Status, &found.StatusReason, &settings, (*[]byte)(&found.cursor),
		&found.HistoryDays, &found.Visibility, &found.SyncStartedAt, &found.LastSyncedAt, &found.CreatedAt, &found.UpdatedAt)
	found.Settings = settings.Value
	return found, err
}

func oneMailbox(ctx context.Context, condition string, arguments ...any) (*Mailbox, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, scanMailbox, selectMailbox+condition, arguments...)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func findMailbox(ctx context.Context, id string) (*Mailbox, error) {
	return oneMailbox(ctx, "m.id = ?", id)
}

func mailboxWithAddress(ctx context.Context, ownerID, address string) (*Mailbox, error) {
	return oneMailbox(ctx, "m.user_id = ? AND m.address = ?", ownerID, address)
}

func mailboxesOf(ctx context.Context, ownerID string) ([]*Mailbox, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanMailbox, selectMailbox+"m.user_id = ? ORDER BY m.created_at, m.id", ownerID)
}

func insertMailbox(ctx context.Context, tx *database.Tx, added *Mailbox, now time.Time) error {
	settings, err := database.JSON(added.Settings)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO mailboxes (id, user_id, provider, address, display_name, status, settings, history_days, default_visibility, created_at, updated_at) "+
		"VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)",
		added.ID, added.ownerID, added.Provider, added.Address, added.DisplayName, settings, added.HistoryDays, added.Visibility, now, now)
	return err
}

func saveMailbox(ctx context.Context, tx *database.Tx, changed *Mailbox, now time.Time, reconnected bool) error {
	statement := database.NewStatement("UPDATE mailboxes SET display_name = ?, history_days = ?, default_visibility = ?, updated_at = ?",
		changed.DisplayName, changed.HistoryDays, changed.Visibility, now)
	if reconnected {
		settings, err := database.JSON(changed.Settings)
		if err != nil {
			return err
		}
		statement.Add(", settings = ?, status = IF(status = 'disconnected', status, 'active'), status_reason = IF(status = 'disconnected', status_reason, NULL), sync_started_at = NULL", settings)
		if _, err := database.Exec(ctx, tx, "DELETE FROM mailbox_sync_failures WHERE mailbox_id = ?", changed.ID); err != nil {
			return err
		}
	}
	_, err := database.Run(ctx, tx, statement.Add(" WHERE id = ?", changed.ID))
	return err
}

func deleteMailbox(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM mailboxes WHERE id = ?", id)
	return removed == 1, err
}

func saveState(ctx context.Context, id string, status State, reason *string) error {
	return saveProgress(ctx, id, &progress{status: status, reason: reason})
}

type progress struct {
	status    State
	reason    *string
	cursor    any
	startedAt *time.Time
	syncedAt  *time.Time
}

func saveProgress(ctx context.Context, id string, reached *progress) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var cursor *string
	if reached.cursor != nil {
		written, err := database.JSON(reached.cursor)
		if err != nil {
			return err
		}
		cursor = &written
	}
	_, err = database.Exec(ctx, db, "UPDATE mailboxes SET status = ?, status_reason = ?, sync_cursor = COALESCE(?, sync_cursor), sync_started_at = ?, "+
		"last_synced_at = COALESCE(?, last_synced_at), updated_at = ? WHERE id = ? AND status <> 'disconnected'",
		reached.status, reached.reason, cursor, reached.startedAt, reached.syncedAt, clock.Now(), id)
	return err
}

func ownAddresses(ctx context.Context) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT address FROM mailboxes WHERE status <> 'disconnected' UNION SELECT LOWER(email) FROM users WHERE status = 'active'")
}

type dueMailbox struct{ id, ownerID string }

func dueMailboxes(ctx context.Context, syncedBefore time.Time, limit int) ([]dueMailbox, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (due dueMailbox, err error) { return due, row.Scan(&due.id, &due.ownerID) },
		"SELECT m.id, m.user_id FROM mailboxes m LEFT JOIN mailbox_sync_failures f ON f.mailbox_id = m.id "+
			"WHERE m.status IN ('active', 'error', 'syncing') AND (m.last_synced_at IS NULL OR m.last_synced_at < ?) "+
			"AND (f.mailbox_id IS NULL OR f.retry_after <= ?) ORDER BY m.last_synced_at IS NOT NULL, m.last_synced_at, m.id LIMIT ?", syncedBefore, clock.Now(), limit)
}

type syncFailure struct {
	kind       string
	failures   int
	retryAfter *time.Time
}

func lastFailure(ctx context.Context, mailboxID string) (*syncFailure, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found syncFailure, err error) {
		return found, row.Scan(&found.kind, &found.failures, &found.retryAfter)
	}, "SELECT kind, failures, retry_after FROM mailbox_sync_failures WHERE mailbox_id = ?", mailboxID)
}

func recordFailure(ctx context.Context, mailboxID, kind string, retryAfter *time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO mailbox_sync_failures (mailbox_id, kind, failures, retry_after, updated_at) SELECT id, ?, 1, ?, ? FROM mailboxes WHERE id = ? "+
		"ON DUPLICATE KEY UPDATE kind = VALUES(kind), failures = failures + 1, retry_after = VALUES(retry_after), updated_at = VALUES(updated_at)",
		kind, retryAfter, clock.Now(), mailboxID)
	return err
}

func clearFailure(ctx context.Context, mailboxID string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM mailbox_sync_failures WHERE mailbox_id = ?", mailboxID)
	return err
}

func filesOfMailbox(ctx context.Context, mailboxID string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT e.body_file_id FROM email_messages e WHERE e.mailbox_id = ? AND e.body_file_id IS NOT NULL "+
		"UNION SELECT a.file_id FROM email_attachments a JOIN email_messages e ON e.id = a.message_id WHERE e.mailbox_id = ?", mailboxID, mailboxID)
}

func sendableMailbox(ctx context.Context, ownerID string, id *string) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT id FROM mailboxes WHERE user_id = ? AND status <> 'disconnected'", ownerID)
	if id != nil {
		statement.Add(" AND id = ?", *id)
	}
	return database.SelectFirst(ctx, db, database.Value[string], statement.Add(" ORDER BY (status = 'active') DESC, created_at LIMIT 1"))
}

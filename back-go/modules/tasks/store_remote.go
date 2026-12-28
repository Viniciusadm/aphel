package tasks

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/remote_calendar"
	"aphel/database"
	"aphel/tenant"
	"aphel/text"
)

const (
	mostConnections  = 1000
	longestAccount   = 320
	longestErrorCode = 64
	longestErrorText = 500
	longestEtag      = 255
)

type connection struct {
	remote_calendar.Connection
	cursor  *string
	synced  *time.Time
	created time.Time
}

type remoteLink struct {
	userID        string
	activityID    string
	remoteID      string
	etag          *string
	remoteUpdated *time.Time
	localUpdated  *time.Time
}

func first[T any](ctx context.Context, scan func(database.Row) (T, error), statement string, arguments ...any) (*T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scan, statement, arguments...)
}

func run(ctx context.Context, statement string, arguments ...any) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, statement, arguments...)
	return err
}

func shortened(written *string, most int) *string {
	if written == nil {
		return nil
	}
	short := text.Cut(*written, most)
	return &short
}

func emailOf(ctx context.Context, userID string) (*string, error) {
	return first(ctx, database.Value[string], "SELECT email FROM users WHERE id = ?", userID)
}

func findConnection(ctx context.Context, key, userID string) (*connection, error) {
	return first(ctx, func(row database.Row) (found connection, err error) {
		return found, row.Scan(&found.AccountEmail, &found.Status, &found.cursor, &found.synced, &found.LastErrorCode, &found.LastErrorMessage,
			&found.ImportedCount, &found.ExportedCount, &found.created)
	}, "SELECT account_email, status, sync_cursor, last_synced_at, last_error_code, last_error_message, imported_count, exported_count, created_at "+
		"FROM task_calendar_connections WHERE provider_key = ? AND user_id = ?", key, userID)
}

func connectedUsers(ctx context.Context, key string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT user_id FROM task_calendar_connections WHERE provider_key = ? AND status <> ? ORDER BY created_at LIMIT ?", key, remote_calendar.Revoked, mostConnections)
}

func saveConnection(ctx context.Context, tx *database.Tx, key, userID string, email *string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO task_calendar_connections (id, provider_key, user_id, account_email, status) VALUES (?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE account_email = VALUES(account_email), status = VALUES(status), sync_cursor = NULL, "+
		"last_error_code = NULL, last_error_message = NULL, updated_at = CURRENT_TIMESTAMP(6)",
		clock.NewID(), key, userID, shortened(email, longestAccount), remote_calendar.Active)
	return err
}

func deleteConnection(ctx context.Context, tx *database.Tx, key, userID string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM task_calendar_connections WHERE provider_key = ? AND user_id = ?", key, userID)
	return err
}

func finishSync(ctx context.Context, key, userID string, outcome *syncOutcome) error {
	return run(ctx, "UPDATE task_calendar_connections SET status = IF(status = ?, status, ?), sync_cursor = COALESCE(?, sync_cursor), last_synced_at = ?, "+
		"last_error_code = ?, last_error_message = ?, imported_count = imported_count + ?, updated_at = CURRENT_TIMESTAMP(6) WHERE provider_key = ? AND user_id = ?",
		remote_calendar.Revoked, remote_calendar.Active, outcome.cursor, clock.Now(), shortened(outcome.code, longestErrorCode), shortened(outcome.message, longestErrorText),
		outcome.imported, key, userID)
}

func resetCursor(ctx context.Context, key, userID string) error {
	return run(ctx, "UPDATE task_calendar_connections SET sync_cursor = NULL WHERE provider_key = ? AND user_id = ?", key, userID)
}

func markFailure(ctx context.Context, key, userID string, failure error, unexpected string) error {
	code, status := failureCode(failure), remote_calendar.Error
	if code == remote_calendar.CodeRevoked || code == remote_calendar.CodeNotConnected {
		status = remote_calendar.Revoked
	}
	return run(ctx, "UPDATE task_calendar_connections SET status = ?, last_error_code = ?, last_error_message = ?, updated_at = CURRENT_TIMESTAMP(6) "+
		"WHERE provider_key = ? AND user_id = ?", status, text.Cut(code, longestErrorCode), text.Cut(failureText(failure, unexpected), longestErrorText), key, userID)
}

func countExport(ctx context.Context, key, userID string) error {
	return run(ctx, "UPDATE task_calendar_connections SET exported_count = exported_count + 1 WHERE provider_key = ? AND user_id = ?", key, userID)
}

func scanLink(row database.Row) (found remoteLink, err error) {
	return found, row.Scan(&found.userID, &found.activityID, &found.remoteID, &found.remoteUpdated, &found.localUpdated)
}

const linkSelection = "SELECT user_id, activity_id, remote_id, remote_updated_at, local_updated_at FROM task_calendar_links WHERE provider_key = ? AND "

func linkOf(ctx context.Context, key, activityID string) (*remoteLink, error) {
	return first(ctx, scanLink, linkSelection+"activity_id = ?", key, activityID)
}

func linkOfRemote(ctx context.Context, key, userID, remoteID string) (*remoteLink, error) {
	return first(ctx, scanLink, linkSelection+"user_id = ? AND remote_id = ?", key, userID, remoteID)
}

func saveLink(ctx context.Context, key string, link *remoteLink) error {
	return run(ctx, "INSERT INTO task_calendar_links (id, provider_key, user_id, activity_id, remote_id, remote_etag, remote_updated_at, local_updated_at, last_synced_at) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE user_id = VALUES(user_id), activity_id = VALUES(activity_id), remote_id = VALUES(remote_id), "+
		"remote_etag = VALUES(remote_etag), remote_updated_at = VALUES(remote_updated_at), local_updated_at = VALUES(local_updated_at), last_synced_at = VALUES(last_synced_at)",
		clock.NewID(), key, link.userID, link.activityID, link.remoteID, shortened(link.etag, longestEtag), link.remoteUpdated, link.localUpdated, clock.Now())
}

func deleteLink(ctx context.Context, key, activityID string) error {
	return run(ctx, "DELETE FROM task_calendar_links WHERE provider_key = ? AND activity_id = ?", key, activityID)
}

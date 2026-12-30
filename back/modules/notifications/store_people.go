package notifications

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/identity"
	"aphel/record"
	"aphel/tenant"
	"aphel/webpush"
)

func findRecipient(ctx context.Context, userID string) (*notifications.Recipient, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found notifications.Recipient, err error) {
		return found, row.Scan(&found.ID, &found.Name, &found.Email, &found.Locale)
	}, "SELECT u.id, u.display_name, u.email, COALESCE(u.locale, o.locale) FROM users u LEFT JOIN organization_settings o ON o.id = 1 WHERE u.id = ? AND u.status = 'active'", userID)
}

func findText(ctx context.Context, statement string, arguments ...any) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, database.Value[*string], statement, arguments...)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func findUserZone(ctx context.Context, userID string) (string, error) {
	name, err := findText(ctx, "SELECT timezone FROM users WHERE id = ?", userID)
	if err != nil || name == nil {
		return "", err
	}
	return *name, nil
}

func findTokenOwner(ctx context.Context, tokenID string) (*string, error) {
	return findText(ctx, "SELECT created_by FROM api_tokens WHERE id = ?", tokenID)
}

func findSummary(ctx context.Context, entity *record.Entity, title, id string) (*notifications.RecordSummary, error) {
	owner := "NULL"
	if entity.OwnerColumn != "" {
		owner = database.Quote(entity.OwnerColumn)
	}
	statement := database.NewStatement("SELECT "+database.Quote(title)+", "+owner+" FROM "+database.Quote(entity.Table)+" WHERE id = ?", id)
	if entity.DeletedColumn != "" {
		statement.Add(" AND " + database.Quote(entity.DeletedColumn) + " IS NULL")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.SelectFirst(ctx, db, func(row database.Row) (found notifications.RecordSummary, err error) {
		var written *string
		err = row.Scan(&written, &found.OwnerID)
		if written != nil {
			found.Title = *written
		}
		return found, err
	}, statement)
}

func findChoices(ctx context.Context, userID string) (choices, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored := choices{}
	_, err = database.All(ctx, db, func(row database.Row) (found choice, err error) {
		var enabled bool
		err = row.Scan(&found.kind, &found.channel, &enabled)
		stored[found] = enabled
		return found, err
	}, "SELECT kind, channel, enabled FROM notification_preferences WHERE user_id = ?", userID)
	return stored, err
}

func saveChoices(ctx context.Context, userID string, chosen choices) error {
	statement, now := database.NewStatement("INSERT INTO notification_preferences (user_id, kind, channel, enabled, updated_at) VALUES "), clock.Now()
	for index, one := range chosen.sorted() {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?, ?, ?)", userID, one.kind, one.channel, chosen[one], now)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Run(ctx, db, statement.Add(" ON DUPLICATE KEY UPDATE enabled = VALUES(enabled), updated_at = VALUES(updated_at)"))
	return err
}

func findSubscribers(ctx context.Context, definition *notifications.Definition, channel notifications.Channel) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string],
		"SELECT u.id FROM users u LEFT JOIN notification_preferences p ON p.user_id = u.id AND p.kind = ? AND p.channel = ? WHERE u.status = 'active' AND COALESCE(p.enabled, ?) = TRUE ORDER BY u.id",
		definition.Kind, channel, definition.Default(channel))
}

func findPhone(ctx context.Context, userID string) (*string, error) {
	return findText(ctx, "SELECT phone FROM notification_phones WHERE user_id = ?", userID)
}

func activePhone(ctx context.Context, userID string) (*string, error) {
	return findText(ctx, "SELECT p.phone FROM notification_phones p JOIN users u ON u.id = p.user_id WHERE p.user_id = ? AND u.status = 'active'", userID)
}

func storePhone(ctx context.Context, userID, phone string) error {
	if phone == "" {
		_, err := execute(ctx, "DELETE FROM notification_phones WHERE user_id = ?", userID)
		return err
	}
	_, err := execute(ctx, "INSERT INTO notification_phones (user_id, phone) VALUES (?, ?) ON DUPLICATE KEY UPDATE phone = VALUES(phone), updated_at = CURRENT_TIMESTAMP(6)", userID, phone)
	return err
}

func endpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}

func saveSubscription(ctx context.Context, userID, sessionID string, target webpush.Target, agent *string) error {
	now := clock.Now()
	_, err := execute(ctx, "INSERT INTO push_subscriptions (id, user_id, session_id, endpoint, endpoint_hash, p256dh, auth, user_agent, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE user_id = VALUES(user_id), session_id = VALUES(session_id), endpoint = VALUES(endpoint), p256dh = VALUES(p256dh), auth = VALUES(auth), user_agent = VALUES(user_agent), updated_at = VALUES(updated_at)",
		clock.NewID(), userID, sessionID, target.Endpoint, endpointHash(target.Endpoint), target.Key, target.Secret, agent, now, now)
	return err
}

func removeEndpoint(ctx context.Context, userID, endpoint string) error {
	_, err := execute(ctx, "DELETE FROM push_subscriptions WHERE endpoint_hash = ? AND user_id = ?", endpointHash(endpoint), userID)
	return err
}

func findSubscriptions(ctx context.Context, userID string) ([]subscription, error) {
	now := clock.Now()
	_, err := execute(ctx, "DELETE p FROM push_subscriptions p JOIN sessions s ON s.id = p.session_id WHERE p.user_id = ? AND (s.revoked_at IS NOT NULL OR s.expires_at <= ? OR s.user_id <> p.user_id)", userID, now)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found subscription, err error) {
		return found, row.Scan(&found.id, &found.Endpoint, &found.Key, &found.Secret)
	}, "SELECT p.id, p.endpoint, p.p256dh, p.auth FROM push_subscriptions p JOIN sessions s ON s.id = p.session_id WHERE p.user_id = ? AND s.user_id = p.user_id AND s.revoked_at IS NULL AND s.expires_at > ? ORDER BY p.id", userID, now)
}

func claimPush(ctx context.Context, id string) (bool, error) {
	claimed, err := execute(ctx, "UPDATE notifications SET pushed_at = ? WHERE id = ? AND pushed_at IS NULL", clock.Now(), id)
	return claimed > 0, err
}

func releasePush(ctx context.Context, id string) error {
	_, err := execute(ctx, "UPDATE notifications SET pushed_at = NULL WHERE id = ?", id)
	return err
}

func settleSubscriptions(ctx context.Context, used, gone []string, now time.Time) error {
	if len(used) > 0 {
		if _, err := execute(ctx, "UPDATE push_subscriptions SET last_used_at = ? WHERE id IN ("+database.Marks(len(used))+")", append([]any{now}, database.Arguments(used)...)...); err != nil {
			return err
		}
	}
	if len(gone) > 0 {
		_, err := execute(ctx, "DELETE FROM push_subscriptions WHERE id IN ("+database.Marks(len(gone))+")", database.Arguments(gone)...)
		return err
	}
	return nil
}

type revoked struct{}

func (revoked) SessionsRevoked(ctx context.Context, tx *database.Tx, revocation identity.Revocation) error {
	if revocation.SessionID != "" {
		if _, err := database.Exec(ctx, tx, "DELETE FROM push_subscriptions WHERE session_id = ?", revocation.SessionID); err != nil {
			return err
		}
	}
	if revocation.UserID != "" {
		_, err := database.Exec(ctx, tx, "DELETE FROM push_subscriptions WHERE user_id = ? AND session_id <> ?", revocation.UserID, revocation.Keep)
		return err
	}
	return nil
}

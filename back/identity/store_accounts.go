package identity

import (
	"context"
	"time"

	"aphel/auth"
	"aphel/database"
)

func markVerified(ctx context.Context, q database.Querier, token string, now time.Time) (int64, error) {
	return database.Exec(ctx, q, "UPDATE user_tokens t JOIN users u ON u.id = t.user_id SET t.used_at = ?, u.email_verified_at = COALESCE(u.email_verified_at, ?) "+
		"WHERE t.token_hash = ? AND t.purpose = ? AND t.used_at IS NULL AND t.expires_at > ?", now, now, auth.TokenDigest(token), verification.purpose, now)
}

func replacePassword(ctx context.Context, tx *database.Tx, userID, hash string, now time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE users SET password_hash = ?, email_verified_at = COALESCE(email_verified_at, ?) WHERE id = ?", hash, now, userID)
	return err
}

func (a *account) join(ctx context.Context, tx *database.Tx, now time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE users SET display_name = ?, password_hash = ?, email_verified_at = ?, joined_at = COALESCE(joined_at, ?), status = ? WHERE id = ? AND status = ?",
		a.user.DisplayName, *a.password, *a.user.Verified, now, statusActive, a.user.ID, statusInvited)
	return err
}

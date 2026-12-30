package identity

import (
	"context"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/module"
	"aphel/tenant"
)

const twoFactorColumns = "EXISTS(SELECT 1 FROM user_two_factor f WHERE f.user_id = u.id AND f.enabled_at IS NOT NULL), " +
	"(SELECT o.two_factor_policy FROM organization_settings o WHERE o.id = 1)"

const sessionStatement = "SELECT s.id, s.stage, s.last_seen_at, s.expires_at, s.revoked_at, " + userColumns + ", " + twoFactorColumns + ", " +
	access.Columns + " FROM sessions s JOIN users u ON u.id = s.user_id JOIN roles r ON r.id = u.role_id WHERE s.token_hash = ?"

func scanSession(row database.Row) (found storedSession, err error) {
	targets := []any{&found.id, &found.stage, &found.lastSeen, &found.expires, &found.revoked}
	targets = append(targets, found.user.targets()...)
	targets = append(targets, &found.twoFactor.Enabled, &found.policy)
	return found, row.Scan(append(targets, found.access.Targets()...)...)
}

func findSession(ctx context.Context, token, stage string) (*storedSession, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := database.First(ctx, db, scanSession, sessionStatement, auth.TokenDigest(token))
	if err != nil {
		return nil, err
	}
	if stored == nil || stored.revoked != nil || !stored.expires.After(clock.Now()) || stored.stage != stage || !stored.user.Active() {
		return nil, invalidSession()
	}
	return stored, nil
}

func startSession(ctx context.Context, userID, stage string, client Client, now time.Time, lifetime time.Duration) (id, token string, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", "", err
	}
	id = clock.NewID()
	token, digest := auth.IssueToken()
	_, err = database.Exec(ctx, db,
		"INSERT INTO sessions (id, user_id, token_hash, stage, ip, user_agent, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		id, userID, digest, stage, client.IP, client.Agent, now, now, now.Add(lifetime))
	return id, token, err
}

func (r Revocation) Apply(ctx context.Context, tx *database.Tx) (int64, error) {
	listeners, err := module.Extensions[RevocationListener](ctx)
	if err != nil {
		return 0, err
	}
	now := clock.Now()
	statement := database.NewStatement("UPDATE sessions SET revoked_at = ? WHERE revoked_at IS NULL", now)
	if r.SessionID != "" {
		statement.Add(" AND id = ?", r.SessionID)
	}
	if r.UserID != "" {
		statement.Add(" AND user_id = ?", r.UserID)
	}
	if r.Keep != "" {
		statement.Add(" AND id <> ? AND expires_at > ?", r.Keep, now)
	}
	count, err := database.Run(ctx, tx, statement)
	if err != nil {
		return 0, err
	}
	for _, listener := range listeners {
		if err := listener.SessionsRevoked(ctx, tx, r); err != nil {
			return 0, err
		}
	}
	return count, nil
}

func revoke(ctx context.Context, revoked Revocation) (count int64, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		count, err = revoked.Apply(ctx, tx)
		return err
	})
	return count, err
}

func endSession(ctx context.Context, token string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	id, err := database.First(ctx, db, database.Value[string],
		"SELECT id FROM sessions WHERE token_hash = ? AND revoked_at IS NULL AND expires_at > ?", auth.TokenDigest(token), clock.Now())
	if err != nil {
		return err
	}
	if id == nil {
		return invalidSession()
	}
	_, err = revoke(ctx, Revocation{SessionID: *id})
	return err
}

func touchSession(ctx context.Context, id string, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, "UPDATE sessions SET last_seen_at = ? WHERE id = ?", now, id)
	}
	return err
}

func teamsNamed(ctx context.Context, ids []string) ([]team, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, func(row database.Row) (found team, err error) {
		return found, row.Scan(&found.ID, &found.Name)
	}, database.NewStatement("SELECT id, name FROM teams WHERE id IN ").AddList(ids).Add(" ORDER BY name"))
}

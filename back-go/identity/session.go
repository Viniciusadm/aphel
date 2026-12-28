package identity

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/tenant"
)

const (
	sessionCookie = "aphel_session"
	deviceCookie  = "aphel_device"

	longestDeviceCookie = 400 * 24 * time.Hour

	sessionLifetime   = 30 * 24 * time.Hour
	challengeLifetime = 10 * time.Minute
	touchInterval     = time.Minute

	stageFull    = "full"
	stagePending = "two_factor_pending"

	statusActive = "active"
)

type User struct {
	ID          string
	Email       string
	DisplayName string
	Verified    *time.Time
	Status      string
	Locale      *string
	Timezone    *string
}

func (u *User) Active() bool { return u.Status == statusActive }

const userColumns = "u.id, u.email, u.display_name, u.email_verified_at, u.status, u.locale, u.timezone"

func (u *User) targets() []any {
	return []any{&u.ID, &u.Email, &u.DisplayName, &u.Verified, &u.Status, &u.Locale, &u.Timezone}
}

type TwoFactor struct {
	Enabled  bool `json:"enabled"`
	Required bool `json:"required"`
}

func (t TwoFactor) Blocks() bool { return t.Required && !t.Enabled }

type Session struct {
	ID        string
	User      User
	Scope     *access.Scope
	TwoFactor TwoFactor
}

type storedSession struct {
	id        string
	stage     string
	lastSeen  time.Time
	expires   time.Time
	revoked   *time.Time
	user      User
	twoFactor TwoFactor
	policy    *string
	access    access.Stored
}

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

func authenticate(ctx context.Context, app *module.App, token string) (*Session, error) {
	stored, err := findSession(ctx, token, stageFull)
	if err != nil {
		return nil, err
	}
	if now := clock.Now(); now.Sub(stored.lastSeen) >= touchInterval {
		db, err := tenant.DB(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := database.Exec(ctx, db, "UPDATE sessions SET last_seen_at = ? WHERE id = ?", now, stored.id); err != nil {
			return nil, err
		}
	}
	scope, err := app.Scope(ctx, stored.user.ID, &stored.access)
	if err != nil {
		return nil, err
	}
	stored.twoFactor.Required = requiresTwoFactor(stored.policy, scope)
	return &Session{stored.id, stored.user, scope, stored.twoFactor}, nil
}

func requiresTwoFactor(policy *string, scope *access.Scope) bool {
	return policy != nil && policyCovers(*policy, scope)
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

type Revocation struct {
	SessionID string
	UserID    string
	Keep      string
}

type RevocationListener interface {
	SessionsRevoked(ctx context.Context, tx *database.Tx, revoked Revocation) error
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
	err = db.Transaction(ctx, func(tx *database.Tx) (err error) {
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

func readCookie(r *http.Request, name string) string {
	for _, header := range r.Header.Values("Cookie") {
		for pair := range strings.SplitSeq(header, ";") {
			if found, value, ok := strings.Cut(strings.TrimSpace(pair), "="); ok && found == name && value != "" {
				return value
			}
		}
	}
	return ""
}

func writeCookie(w http.ResponseWriter, name, value string, lifetime time.Duration, secure bool) {
	written := name + "=" + value + "; Path=/; HttpOnly; SameSite=Lax; Max-Age=" + strconv.FormatInt(int64(max(lifetime, 0)/time.Second), 10)
	if secure {
		written += "; Secure"
	}
	w.Header().Add("Set-Cookie", written)
}

func invalidSession() error {
	return fault.New(fault.Unauthorized, "", "invalid or expired session")
}

func missingSession() error { return fault.New(fault.Unauthorized, "", "missing session") }

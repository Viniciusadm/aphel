package identity

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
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

func authenticate(ctx context.Context, app *module.App, token string) (*Session, error) {
	stored, err := findSession(ctx, token, stageFull)
	if err != nil {
		return nil, err
	}
	if now := clock.Now(); now.Sub(stored.lastSeen) >= touchInterval {
		if err := touchSession(ctx, stored.id, now); err != nil {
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

type Revocation struct {
	SessionID string
	UserID    string
	Keep      string
}

type RevocationListener interface {
	SessionsRevoked(ctx context.Context, tx *database.Tx, revoked Revocation) error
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

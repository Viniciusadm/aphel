package identity

import (
	"context"
	"slices"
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
	tokenPrefix       = "aphel_"
	tokenIDLength     = 8
	tokenSecretLength = 32

	personalToken = "personal"
	deviceToken   = "device"

	CodeInvalidToken = "invalid_api_token"
)

var credentialNames = map[string]string{personalToken: "token:", deviceToken: "device:"}

type storedToken struct {
	id       string
	kind     string
	scopes   database.Stored[[]string]
	lastUsed *time.Time
	lastIP   *string
	user     User
	access   access.Stored
}

const tokenStatement = "SELECT t.id, t.kind, t.scopes, t.last_used_at, t.last_used_ip, " + userColumns + ", " + access.Columns +
	" FROM api_tokens t JOIN users u ON u.id = t.created_by JOIN roles r ON r.id = u.role_id " +
	"WHERE t.token_hash = ? AND t.revoked_at IS NULL AND (t.expires_at IS NULL OR t.expires_at > ?) AND u.status = 'active'"

func scanToken(row database.Row) (found storedToken, err error) {
	targets := []any{&found.id, &found.kind, &found.scopes, &found.lastUsed, &found.lastIP}
	targets = append(targets, found.user.targets()...)
	return found, row.Scan(append(targets, found.access.Targets()...)...)
}

func authenticateToken(ctx context.Context, app *module.App, raw, kind string, ip *string) (*Caller, error) {
	if !wellFormed(raw) {
		return nil, invalidToken()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	stored, err := database.First(ctx, db, scanToken, tokenStatement, auth.TokenDigest(raw), now)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		return nil, invalidToken()
	}
	if stored.lastUsed == nil || now.Sub(*stored.lastUsed) >= touchInterval || !sameText(stored.lastIP, ip) {
		if _, err := database.Exec(ctx, db, "UPDATE api_tokens SET last_used_at = ?, last_used_ip = ? WHERE id = ?", now, ip, stored.id); err != nil {
			return nil, err
		}
	}
	if stored.kind != kind {
		return nil, invalidToken()
	}
	scope, err := app.Scope(ctx, stored.user.ID, &stored.access)
	if err != nil {
		return nil, err
	}
	narrowed := scope.ThroughToken(access.Token{ID: stored.id, Allows: func(permission access.Permission) bool {
		return slices.Contains(stored.scopes.Value, tokenScope(permission))
	}}, app.Catalog())
	return &Caller{User: stored.user, Scope: narrowed, credential: credentialNames[kind] + stored.id}, nil
}

func tokenScope(permission access.Permission) string {
	resource, action := string(permission), ""
	if cut := strings.LastIndexByte(resource, '.'); cut >= 0 {
		resource, action = resource[:cut], resource[cut+1:]
	}
	if action == "read" {
		return resource + ":read"
	}
	return resource + ":write"
}

func wellFormed(raw string) bool {
	rest, ok := strings.CutPrefix(raw, tokenPrefix)
	id, secret, split := strings.Cut(rest, "_")
	return ok && split && len(id) == tokenIDLength && len(secret) >= tokenSecretLength && hexadecimal(id) && hexadecimal(secret)
}

func hexadecimal(text string) bool { return strings.Trim(text, "0123456789abcdefABCDEF") == "" }

func sameText(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func invalidToken() error {
	return fault.New(fault.Unauthorized, CodeInvalidToken, "the API token is invalid, expired or revoked")
}

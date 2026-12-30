package identity

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/clock"
	"aphel/database"
	"aphel/module"
	"aphel/tenant"
)

const CodeSSORequired = "sso_required"

type SignInOption struct {
	Provider string `json:"provider"`
	Label    string `json:"label"`
	URL      string `json:"url"`
	Required bool   `json:"required"`
}

type SignInProvider interface {
	Discover(ctx context.Context, email string) ([]SignInOption, error)
}

func signInOptions(ctx context.Context, email string) ([]SignInOption, error) {
	options := []SignInOption{}
	email = strings.ToLower(strings.TrimSpace(email))
	providers, err := module.Extensions[SignInProvider](ctx)
	if err != nil || email == "" {
		return options, err
	}
	for _, provider := range providers {
		found, err := provider.Discover(ctx, email)
		if err != nil {
			slog.WarnContext(ctx, "a login provider failed", "error", err)
			continue
		}
		options = append(options, found...)
	}
	return options, nil
}

type account struct {
	user      User
	password  *string
	twoFactor TwoFactor
	policy    *string
	access    access.Stored
}

const accountStatement = "SELECT " + userColumns + ", u.password_hash, " + twoFactorColumns + ", " + access.Columns + " FROM " + access.Tables + " "

func findAccount(ctx context.Context, rest string, arguments ...any) (*account, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found account, err error) {
		targets := append(found.user.targets(), &found.password, &found.twoFactor.Enabled, &found.policy)
		return found, row.Scan(append(targets, found.access.Targets()...)...)
	}, accountStatement+rest, arguments...)
}

type SignedIn struct {
	Session *Session
	Token   string
	Expires time.Time
}

func login(ctx context.Context, app *module.App, email, password string, client Client) (*SignedIn, error) {
	try := attempt{tidyEmail(email), client}
	if err := try.ensureAllowed(ctx); err != nil {
		return nil, err
	}
	found, err := findAccount(ctx, "WHERE u.email = ?", try.email)
	if err != nil {
		return nil, err
	}
	if reason := refusal(found, password); reason != "" {
		var userID *string
		if found != nil {
			userID = &found.user.ID
		}
		try.failed(ctx, userID, reason)
		return nil, invalidCredentials()
	}
	return signIn(ctx, app, found, client)
}

func refusal(found *account, password string) string {
	switch {
	case found == nil:
		auth.HashPassword(password)
		return "unknown_account"
	case !found.hasPassword():
		auth.HashPassword(password)
		return "wrong_password"
	case !auth.VerifyPassword(password, *found.password):
		return "wrong_password"
	case !found.user.Active():
		return "inactive_account"
	}
	return ""
}

func signIn(ctx context.Context, app *module.App, found *account, client Client) (*SignedIn, error) {
	if !found.twoFactor.Enabled {
		return enter(ctx, app, found, client)
	}
	now := clock.Now()
	_, token, err := startSession(ctx, found.user.ID, stagePending, client, now, challengeLifetime)
	return &SignedIn{Token: token, Expires: now.Add(challengeLifetime)}, err
}

func enter(ctx context.Context, app *module.App, found *account, client Client) (*SignedIn, error) {
	now := clock.Now()
	id, token, err := startSession(ctx, found.user.ID, stageFull, client, now, sessionLifetime)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := database.Exec(ctx, db, "UPDATE users SET last_login_at = ? WHERE id = ?", now, found.user.ID); err != nil {
		return nil, err
	}
	scope, err := app.Scope(ctx, found.user.ID, &found.access)
	if err != nil {
		return nil, err
	}
	RecordSecurity(ctx, SecurityEvent{UserID: &found.user.ID, Kind: loginSucceeded, Subject: found.user.Email, Client: client, Metadata: map[string]any{"session_id": id}})
	found.twoFactor.Required = requiresTwoFactor(found.policy, scope)
	return &SignedIn{&Session{id, found.user, scope, found.twoFactor}, token, now.Add(sessionLifetime)}, nil
}

func lowerASCII(text string) string {
	return strings.Map(func(letter rune) rune {
		if letter >= 'A' && letter <= 'Z' {
			return letter + 'a' - 'A'
		}
		return letter
	}, text)
}

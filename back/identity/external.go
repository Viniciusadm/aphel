package identity

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"aphel/module"
	"aphel/organization"
)

func SignInExternal(ctx context.Context, method, email string) (*SignedIn, error) {
	found, err := findAccount(ctx, "WHERE u.email = ?", email)
	if err != nil || found == nil || !found.user.Active() {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	slog.InfoContext(ctx, "external sign-in", "method", method, "user_id", found.user.ID)
	return signIn(ctx, app, found, ClientOf(ctx))
}

func (s *SignedIn) WriteCookie(ctx context.Context, w http.ResponseWriter) error {
	secure, err := organization.SecureCookies(ctx)
	if err == nil {
		writeCookie(w, sessionCookie, s.Token, time.Until(s.Expires), secure)
	}
	return err
}

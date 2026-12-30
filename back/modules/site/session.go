package site

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"aphel/contracts/site"
	"aphel/organization"
)

const (
	sessionCookie = "aphel_site_session"
	longestCookie = 128
	endedSession  = sessionCookie + "=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0"
)

func cookieIn(r *http.Request, name string) string {
	for _, header := range r.Header.Values("Cookie") {
		for pair := range strings.SplitSeq(header, ";") {
			key, value, found := strings.Cut(strings.TrimSpace(pair), "=")
			if !found || key != name {
				continue
			}
			if value = strings.TrimSpace(value); len(value) <= longestCookie {
				return value
			}
			return ""
		}
	}
	return ""
}

func signedIn(r *http.Request) *site.Customer {
	token := cookieIn(r, sessionCookie)
	if token == "" {
		return nil
	}
	customer, err := currentCustomer(r.Context(), token)
	if err != nil {
		slog.WarnContext(r.Context(), "could not read the site session", "error", err)
	}
	return customer
}

func sessionCookieFor(ctx context.Context, token string) (string, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	secure := ""
	if config.SecureCookies() {
		secure = "; Secure"
	}
	return fmt.Sprintf("%s=%s; Path=/; HttpOnly; SameSite=Lax; Max-Age=%d%s", sessionCookie, token, sessionDays*24*60*60, secure), nil
}

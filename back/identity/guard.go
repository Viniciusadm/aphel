package identity

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
)

const (
	CodeTokenNotAllowed = "api_token_not_allowed"
	CodeDeviceReadOnly  = "device_read_only"
	CodeSetupRequired   = "two_factor_setup_required"
)

type Caller struct {
	User  User
	Scope *access.Scope

	credential string
	session    string
}

type Gate struct {
	App     *module.App
	Proxies httpapi.Proxies
}

type outcome struct {
	caller *Caller
	err    error
}

type callerKey struct{}

type sessionKey struct{}

func SessionOf(ctx context.Context) string {
	id, _ := ctx.Value(sessionKey{}).(string)
	return id
}

type remembered struct {
	found  *outcome
	client Client
}

func (g *Gate) Remember(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, &remembered{client: g.Client(r)})))
	})
}

func ClientOf(ctx context.Context) Client {
	if known, ok := ctx.Value(callerKey{}).(*remembered); ok {
		return known.client
	}
	return Client{}
}

func (g *Gate) Client(r *http.Request) Client {
	return Client{IP: g.Proxies.ClientIP(r), Agent: httpapi.UserAgent(r)}
}

func (g *Gate) Member(next httpapi.Handler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		caller, err := g.Caller(r)
		if err != nil {
			return err
		}
		ctx := access.With(r.Context(), caller.Scope)
		ctx = change.With(ctx, change.Circumstances{IP: g.Proxies.ClientIP(r)})
		return next(w, r.WithContext(ctx))
	}
}

func (g *Gate) Caller(r *http.Request) (*Caller, error) {
	known, _ := r.Context().Value(callerKey{}).(*remembered)
	if known != nil && known.found != nil {
		return known.found.caller, known.found.err
	}
	caller, err := g.resolve(r)
	if known != nil {
		known.found = &outcome{caller, err}
	}
	return caller, err
}

func (g *Gate) resolve(r *http.Request) (*Caller, error) {
	if token, ok := httpapi.BearerToken(r); ok {
		return authenticateToken(r.Context(), g.App, token, personalToken, g.Proxies.ClientIP(r))
	}
	device := readCookie(r, deviceCookie)
	if device != "" && readCookie(r, sessionCookie) == "" {
		return g.device(r, device)
	}
	caller, err := g.fromSession(r)
	if err != nil && device != "" {
		return g.device(r, device)
	}
	return caller, err
}

func (g *Gate) device(r *http.Request, token string) (*Caller, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return nil, fault.New(fault.Forbidden, CodeDeviceReadOnly, "a paired screen can only read")
	}
	return authenticateToken(r.Context(), g.App, token, deviceToken, g.Proxies.ClientIP(r))
}

func (g *Gate) fromSession(r *http.Request) (*Caller, error) {
	session, err := g.Session(r)
	if err != nil {
		return nil, err
	}
	if session.TwoFactor.Blocks() {
		return nil, fault.New(fault.Forbidden, CodeSetupRequired, "this organization requires two-factor authentication; enable it in your security settings")
	}
	return &Caller{User: session.User, Scope: session.Scope, credential: "user:" + session.User.ID, session: session.ID}, nil
}

func (g *Gate) Session(r *http.Request) (*Session, error) {
	token, err := sessionToken(r)
	if err != nil {
		return nil, err
	}
	return authenticate(r.Context(), g.App, token)
}

func sessionToken(r *http.Request) (string, error) {
	if _, bearer := httpapi.BearerToken(r); bearer {
		return "", fault.New(fault.Forbidden, CodeTokenNotAllowed, "this route only accepts a browser session, not an API token")
	}
	token := readCookie(r, sessionCookie)
	if token == "" {
		return "", missingSession()
	}
	return token, nil
}

func (g *Gate) IdempotencyScope(r *http.Request) (string, bool) {
	caller, err := g.Caller(r)
	if err != nil {
		return "", false
	}
	return auth.TokenDigest("idempotency:" + caller.credential), true
}

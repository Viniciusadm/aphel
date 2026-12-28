package identity

import (
	"net/http"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/organization"
	"aphel/tenant"
)

const tooManyAttempts = "too many attempts, try again later"

var loginLimit = limit.Limiter{Scope: "auth.login", Limit: 10, Window: 5 * time.Minute}

type me struct {
	User         meUser                `json:"user"`
	Organization *organization.Profile `json:"organization"`
	RoleKey      string                `json:"role_key"`
	Permissions  []grant               `json:"permissions"`
	TwoFactor    TwoFactor             `json:"two_factor"`
	Teams        []team                `json:"teams"`
}

type meUser struct {
	ID          string  `json:"id"`
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	Verified    bool    `json:"email_verified"`
	Locale      *string `json:"locale"`
	Timezone    *string `json:"timezone"`
}

type grant struct {
	Permission access.Permission `json:"permission"`
	Scope      string            `json:"scope"`
}

type team struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type pendingChallenge struct {
	Required bool   `json:"two_factor_required"`
	Expires  string `json:"expires_at"`
}

func (g *Gate) Mount(routes *httpapi.Group) {
	routes.Open(http.MethodPost, "/auth/login", g.login)
	routes.Open(http.MethodPost, "/auth/sso/discover", g.discover)
	routes.Open(http.MethodPost, "/auth/logout", g.logout)
	routes.Open(http.MethodPost, "/auth/logout-all", g.logoutAll)
	routes.Open(http.MethodGet, "/auth/me", g.me)
	g.mountAccounts(routes)
	g.mountTwoFactor(routes)
	g.mountSecurity(routes)
	g.mountTokens(routes.As(g.Personal))
	g.mountDevices(routes.As(g.Personal))
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type SsoDiscoverRequest struct {
	Email string `json:"email"`
}

func (g *Gate) login(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[LoginRequest](w, r)
	if err != nil {
		return err
	}
	ctx, client := r.Context(), g.Client(r)
	if err := loginLimit.Check(ctx, client.address()+"|"+tidyEmail(request.Email), tooManyAttempts); err != nil {
		return err
	}
	options, err := signInOptions(ctx, request.Email)
	if err != nil {
		return err
	}
	for _, option := range options {
		if option.Required {
			return fault.New(fault.Forbidden, CodeSSORequired, "this email must sign in with single sign-on")
		}
	}
	signed, err := login(ctx, g.App, request.Email, request.Password, client)
	if err != nil {
		return err
	}
	return g.answer(w, r, signed)
}

func (g *Gate) answer(w http.ResponseWriter, r *http.Request, signed *SignedIn) error {
	secure, err := organization.SecureCookies(r.Context())
	if err != nil {
		return err
	}
	var body any = pendingChallenge{true, clock.Text(signed.Expires)}
	if signed.Session != nil {
		if body, err = g.describe(r, signed.Session); err != nil {
			return err
		}
	}
	writeCookie(w, sessionCookie, signed.Token, time.Until(signed.Expires), secure)
	return httpapi.JSON(w, http.StatusOK, body)
}

func (g *Gate) discover(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[SsoDiscoverRequest](w, r)
	if err != nil {
		return err
	}
	if err := loginLimit.Check(r.Context(), "sso|"+g.Client(r).address(), tooManyAttempts); err != nil {
		return err
	}
	options, err := signInOptions(r.Context(), request.Email)
	if err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, options)
}

func (g *Gate) logout(w http.ResponseWriter, r *http.Request) error {
	token, err := sessionToken(r)
	if err != nil {
		return err
	}
	if err := endSession(r.Context(), token); err != nil {
		return err
	}
	return clearedSession(w, r)
}

func (g *Gate) logoutAll(w http.ResponseWriter, r *http.Request) error {
	session, err := g.Session(r)
	if err != nil {
		return err
	}
	if _, err := revoke(r.Context(), Revocation{UserID: session.User.ID}); err != nil {
		return err
	}
	return clearedSession(w, r)
}

func clearedSession(w http.ResponseWriter, r *http.Request) error {
	secure, err := organization.SecureCookies(r.Context())
	if err != nil {
		return err
	}
	writeCookie(w, sessionCookie, "", 0, secure)
	return httpapi.Empty(w)
}

func (g *Gate) me(w http.ResponseWriter, r *http.Request) error {
	session, err := g.Session(r)
	if err != nil {
		return err
	}
	described, err := g.describe(r, session)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, http.StatusOK, described)
}

func (g *Gate) describe(r *http.Request, session *Session) (*me, error) {
	ctx, user := r.Context(), session.User
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	described := &me{
		User:         meUser{user.ID, user.Email, user.DisplayName, user.Verified != nil, user.Locale, user.Timezone},
		Organization: profile,
		RoleKey:      session.Scope.RoleKey,
		Permissions:  []grant{},
		TwoFactor:    session.TwoFactor,
		Teams:        []team{},
	}
	for _, held := range session.Scope.Grants(g.App.Catalog()) {
		described.Permissions = append(described.Permissions, grant{held.Permission, held.Reach.String()})
	}
	if len(session.Scope.TeamIDs) == 0 {
		return described, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	described.Teams, err = database.Select(ctx, db, func(row database.Row) (found team, err error) {
		return found, row.Scan(&found.ID, &found.Name)
	}, database.NewStatement("SELECT id, name FROM teams WHERE id IN ").AddList(session.Scope.TeamIDs).Add(" ORDER BY name"))
	return described, err
}

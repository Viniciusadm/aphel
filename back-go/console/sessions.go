package console

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/auth"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenancy"
)

const cookieName = "aphel_console_session"

type signedKey struct{}

func signedIn(r *http.Request) *session { return r.Context().Value(signedKey{}).(*session) }

func readCookie(r *http.Request) string {
	for _, header := range r.Header.Values("Cookie") {
		for pair := range strings.SplitSeq(header, ";") {
			if name, value, ok := strings.Cut(strings.TrimSpace(pair), "="); ok && name == cookieName && value != "" {
				return value
			}
		}
	}
	return ""
}

func (c *Console) writeCookie(w http.ResponseWriter, token string, lifetime time.Duration) {
	written := cookieName + "=" + token + "; Path=/; HttpOnly; SameSite=Strict; Max-Age=" + strconv.Itoa(int(lifetime/time.Second))
	if c.secure() {
		written += "; Secure"
	}
	w.Header().Add("Set-Cookie", written)
}

func (c *Console) operators() operators { return operators{c.Control.DB} }

func (c *Console) member(next httpapi.Handler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		var signed *session
		if token := readCookie(r); token != "" {
			var err error
			if signed, err = c.operators().session(r.Context(), token); err != nil {
				return err
			}
		}
		if signed == nil {
			return fault.New(fault.Unauthorized, "console_session_required", "sign in to the console")
		}
		return next(w, r.WithContext(context.WithValue(r.Context(), signedKey{}, signed)))
	}
}

func (c *Console) as(r *http.Request, operator *Operator) tenancy.Actor {
	return tenancy.Actor{OperatorID: &operator.ID, IP: c.Proxies.ClientIP(r)}
}

func (c *Console) actor(r *http.Request) tenancy.Actor { return c.as(r, &signedIn(r).operator) }

func (c *Console) audit(r *http.Request, action string, details tenancy.Details) {
	c.Control.Audit(r.Context(), c.actor(r), action, nil, details)
}

type credentialsBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type passwordBody struct {
	Current string `json:"current_password"`
	New     string `json:"new_password"`
}

func (c *Console) mountSessions(r *httpapi.Group) {
	r.Get("/session", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Answer(w, http.StatusOK, signedIn(r).operator)
	})
	r.Open(http.MethodPost, "/session", c.signIn)
	r.Open(http.MethodDelete, "/session", func(w http.ResponseWriter, r *http.Request) error {
		if token := readCookie(r); token != "" {
			if err := c.operators().revoke(r.Context(), auth.TokenDigest(token)); err != nil {
				return err
			}
		}
		c.writeCookie(w, "", 0)
		return httpapi.Empty(w)
	})
	r.Post("/session/password", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[passwordBody](w, r)
		if err != nil {
			return err
		}
		if err := c.operators().changePassword(r.Context(), signedIn(r), request.Current, request.New); err != nil {
			return err
		}
		c.audit(r, "operator.password_changed", tenancy.Details{})
		return httpapi.Empty(w)
	})
}

func (c *Console) signIn(w http.ResponseWriter, r *http.Request) error {
	request, err := httpapi.Body[credentialsBody](w, r)
	if err != nil {
		return err
	}
	address := "unknown"
	if ip := c.Proxies.ClientIP(r); ip != nil {
		address = *ip
	}
	if err := c.signIns.admit(address, clock.Now()); err != nil {
		return err
	}
	operator, err := c.operators().authenticate(r.Context(), request.Email, request.Password)
	if err != nil {
		return err
	}
	c.Control.Audit(r.Context(), c.as(r, operator), "operator.signed_in", nil, tenancy.Details{})
	return c.enter(w, r, operator, http.StatusOK)
}

func (c *Console) enter(w http.ResponseWriter, r *http.Request, operator *Operator, status int) error {
	token, err := c.operators().open(r.Context(), operator.ID, c.Proxies.ClientIP(r), httpapi.UserAgent(r))
	if err != nil {
		return err
	}
	c.writeCookie(w, token, sessionLifetime)
	return httpapi.Answer(w, status, operator)
}

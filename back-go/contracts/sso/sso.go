package sso

import (
	"context"
	"net/http"
	"slices"

	"aphel/fault"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/limit"
	"aphel/module"
	"aphel/oauth"
	"aphel/organization"
)

const (
	CodeNoAccount        = "no_account"
	CodeInvalidState     = "invalid_state"
	CodeInvalidRequest   = "invalid_request"
	CodeAccessDenied     = "access_denied"
	CodeDisabled         = "sso_disabled"
	CodeNotConfigured    = "sso_not_configured"
	CodeEmailNotVerified = "email_not_verified"
	CodeDomainNotAllowed = "domain_not_allowed"
	CodeRateLimited      = "rate_limited"
	CodeFailed           = "sso_failed"

	PublicPrefix = "/api/v1/public/"
)

var Contract = module.Contract{Name: "sso", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "sso.identity_flows", Kind: module.ExtensionPointKey, Description: "Owner-managed scoped identity login and token exchange flows"},
	{Key: "sso.oauth_protocol", Kind: module.ExtensionPointKey, Description: "Enabled OAuth token and discovery protocol executor"},
	{Key: "sso.oauth_states", Kind: module.ExtensionPointKey, Description: "Provider-partitioned single-use OAuth nonce and PKCE state"},
}}

var shownCodes = []string{
	CodeNoAccount, CodeInvalidState, CodeInvalidRequest, CodeAccessDenied, CodeDisabled,
	CodeNotConfigured, CodeEmailNotVerified, CodeDomainNotAllowed, CodeRateLimited,
	oauth.CodeExchangeFailed, oauth.CodeInvalidGrant, oauth.CodeInvalidToken, oauth.CodeProviderUnavailable,
}

func ShownCode(err error) string {
	known := fault.From(err)
	switch {
	case known.Code == module.CodeDisabled:
		return CodeDisabled
	case known.Kind == fault.RateLimited:
		return CodeRateLimited
	case known.Kind == fault.Configuration:
		return oauth.CodeProviderUnavailable
	}
	if slices.Contains(shownCodes, known.Code) {
		return known.Code
	}
	return CodeFailed
}

type Provider struct {
	Key        string
	Label      func(settings module.Settings) string
	Endpoints  func(ctx context.Context, settings module.Settings) (*oauth.Endpoints, error)
	Parameters []oauth.Parameter
	Issued     func(issuer string, endpoints *oauth.Endpoints, settings module.Settings) bool
	Email      func(claims oauth.Claims, settings module.Settings) (string, error)
	Complete   func(w http.ResponseWriter, r *http.Request, state *State, code string) error
}

type State struct {
	Purpose  string
	Nonce    string
	Verifier string
	UserID   *string
	Redirect *string
}

type Fresh struct {
	State    string
	Nonce    string
	Verifier string
}

type Exchanged struct {
	Tokens *oauth.Tokens
	Claims oauth.Claims
}

type Status struct {
	Provider    string   `json:"provider"`
	Label       string   `json:"label"`
	CallbackURL string   `json:"callback_url"`
	Configured  bool     `json:"configured"`
	Domains     []string `json:"domains"`
	RequireSSO  bool     `json:"require_sso"`
}

type Flows interface {
	Login(w http.ResponseWriter, r *http.Request, provider *Provider) error
	Callback(w http.ResponseWriter, r *http.Request, provider *Provider) error
	Status(ctx context.Context, provider *Provider) (*Status, error)
	Credentials(ctx context.Context, key string, settings module.Settings) (oauth.Credentials, error)
	Remember(ctx context.Context, key, purpose string, userID, redirect *string) (*Fresh, error)
	Exchange(ctx context.Context, provider *Provider, state *State, code string) (*Exchanged, error)
}

func Refused(code, message string) error { return fault.New(fault.Validation, code, message) }

func NotVerified(message string) error { return Refused(CodeEmailNotVerified, message) }

func FindFlows(ctx context.Context) (Flows, error) {
	return module.Require[Flows](ctx, "identity_flows_unavailable", "identity flows are not enabled")
}

func Mount(routes *httpapi.Group, provider *Provider, attempts *limit.Limiter) {
	open := func(path string, answer func(Flows, http.ResponseWriter, *http.Request) error) {
		routes.Open(http.MethodGet, "/public/"+provider.Key+path, func(w http.ResponseWriter, r *http.Request) error {
			if attempts != nil {
				if err := attempts.Check(r.Context(), identity.ClientOf(r.Context()).Address(), "too many sign-in attempts"); err != nil {
					return err
				}
			}
			flows, err := FindFlows(r.Context())
			if err != nil {
				return err
			}
			return answer(flows, w, r)
		})
	}
	open("/login", func(flows Flows, w http.ResponseWriter, r *http.Request) error { return flows.Login(w, r, provider) })
	open("/callback", func(flows Flows, w http.ResponseWriter, r *http.Request) error { return flows.Callback(w, r, provider) })
}

func CallbackURL(ctx context.Context, key string) (string, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	return config.AppLink(PublicPrefix + key + "/callback"), nil
}

func Redirect(w http.ResponseWriter, location string) error {
	w.Header().Set("Location", location)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusFound)
	return nil
}

func CallbackHint(key string) func(context.Context) ([]module.Hint, error) {
	return func(ctx context.Context) ([]module.Hint, error) {
		address, err := CallbackURL(ctx, key)
		return []module.Hint{{Key: "callback_url", Value: address}}, err
	}
}

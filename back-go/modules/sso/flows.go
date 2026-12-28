package sso

import (
	"context"
	"strings"
	"time"
	"unicode"

	"aphel/clock"
	"aphel/contracts/sso"
	"aphel/fault"
	"aphel/identity"
	"aphel/limit"
	"aphel/module"
	"aphel/oauth"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	loginHint     = "login_hint"
	loginPath     = "/login"
	twoFactorPath = "/login/two-factor"
	purposeLogin  = "login"

	longestRedirect = 512
	longestEmail    = 320
	longestCode     = 4096
	perMinute       = 30
)

var (
	loginScopes = []string{"openid", "email", "profile"}
	documents   = tenant.NewLocal(func() *oauth.Documents { return &oauth.Documents{} })
	shownCodes  = []string{
		sso.CodeNoAccount, sso.CodeInvalidState, sso.CodeInvalidRequest, sso.CodeAccessDenied, sso.CodeDisabled,
		sso.CodeNotConfigured, sso.CodeEmailNotVerified, sso.CodeDomainNotAllowed, sso.CodeRateLimited,
		oauth.CodeExchangeFailed, oauth.CodeInvalidGrant, oauth.CodeInvalidToken, oauth.CodeProviderUnavailable,
	}
)

type flows struct{}

func shownCode(err error) string {
	known := fault.From(err)
	switch {
	case known.Code == module.CodeDisabled:
		return sso.CodeDisabled
	case known.Kind == fault.RateLimited:
		return sso.CodeRateLimited
	case known.Kind == fault.Configuration:
		return oauth.CodeProviderUnavailable
	}
	for _, code := range shownCodes {
		if code == known.Code {
			return code
		}
	}
	return sso.CodeFailed
}

func safeRedirect(written *string) *string {
	if written == nil {
		return nil
	}
	path := strings.TrimSpace(*written)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || len(path) > longestRedirect ||
		strings.ContainsFunc(path, func(letter rune) bool { return unicode.IsControl(letter) || letter == '\\' }) {
		return nil
	}
	return &path
}

func tidyEmail(written string) string {
	email := strings.ToLower(strings.TrimSpace(written))
	if _, ok := sso.EmailDomain(email); !ok || len(email) > longestEmail || strings.ContainsFunc(email, unicode.IsSpace) {
		return ""
	}
	return email
}

func checkRate(ctx context.Context, key, bucket string) error {
	limiter := limit.Limiter{Scope: key + ".sso", Limit: perMinute, Window: time.Minute}
	return limiter.Check(ctx, key+":"+bucket+":"+identity.ClientOf(ctx).Address(), "too many requests, try again later")
}

func (flows) Credentials(ctx context.Context, key string, settings module.Settings) (oauth.Credentials, error) {
	found := oauth.Credentials{ClientID: settings.Text(sso.ClientID)}
	missing := sso.Refused(sso.CodeNotConfigured, "the login provider is not configured")
	if found.ClientID == "" {
		return found, missing
	}
	secret, err := secrets.Reveal(ctx, module.SecretKey(key, sso.ClientSecret))
	if err != nil {
		return found, err
	}
	if secret == nil || strings.TrimSpace(*secret) == "" {
		return found, missing
	}
	found.ClientSecret = *secret
	return found, nil
}

func (flows) Status(ctx context.Context, provider *sso.Provider) (*sso.Status, error) {
	settings, err := module.SettingsOf(ctx, provider.Key)
	if err != nil {
		return nil, err
	}
	secret, err := secrets.Reveal(ctx, module.SecretKey(provider.Key, sso.ClientSecret))
	if err != nil {
		return nil, err
	}
	callback, err := sso.CallbackURL(ctx, provider.Key)
	login := sso.LoginOf(settings)
	return &sso.Status{
		Provider: provider.Key, Label: provider.Label(settings), CallbackURL: callback, Domains: login.Domains, RequireSSO: login.Required,
		Configured: login.ClientID != "" && secret != nil && strings.TrimSpace(*secret) != "",
	}, err
}

type discovery struct{}

func (discovery) Discover(ctx context.Context, written string) ([]identity.SignInOption, error) {
	email := tidyEmail(written)
	if email == "" {
		return nil, nil
	}
	providers, err := module.Extensions[*sso.Provider](ctx)
	if err != nil {
		return nil, err
	}
	var options []identity.SignInOption
	for _, provider := range providers {
		settings, err := module.SettingsOf(ctx, provider.Key)
		if err != nil {
			return options, err
		}
		login := sso.LoginOf(settings)
		if login.ClientID == "" || !login.Covers(email) {
			continue
		}
		options = append(options, identity.SignInOption{
			Provider: provider.Key, Label: provider.Label(settings), Required: login.Required,
			URL: sso.PublicPrefix + provider.Key + "/login?" + oauth.EncodeParameters([]oauth.Parameter{{Name: loginHint, Value: email}}),
		})
	}
	return options, nil
}

func (flows) Exchange(ctx context.Context, provider *sso.Provider, state *sso.State, code string) (*sso.Exchanged, error) {
	settings, err := module.SettingsOf(ctx, provider.Key)
	if err != nil {
		return nil, err
	}
	return exchange(ctx, provider, settings, state, code)
}

func exchange(ctx context.Context, provider *sso.Provider, settings module.Settings, state *sso.State, code string) (*sso.Exchanged, error) {
	credentials, err := flows{}.Credentials(ctx, provider.Key, settings)
	if err != nil {
		return nil, err
	}
	known, err := provider.Endpoints(ctx, settings)
	if err != nil {
		return nil, err
	}
	callback, err := sso.CallbackURL(ctx, provider.Key)
	if err != nil {
		return nil, err
	}
	tokens, err := known.Exchange(ctx, credentials, code, callback, state.Verifier)
	if err != nil || tokens.ID == nil {
		return &sso.Exchanged{Tokens: tokens}, err
	}
	claims, err := oauth.DecodeClaims(*tokens.ID)
	if err != nil {
		return nil, err
	}
	if err := claims.Check(credentials.ClientID, state.Nonce, clock.Now()); err != nil {
		return nil, err
	}
	if !issued(provider, claims.Text("iss"), known, settings) {
		return nil, sso.Refused(oauth.CodeInvalidToken, "the id token was issued by an unexpected issuer")
	}
	return &sso.Exchanged{Tokens: tokens, Claims: claims}, nil
}

func issued(provider *sso.Provider, issuer string, known *oauth.Endpoints, settings module.Settings) bool {
	if provider.Issued != nil {
		return provider.Issued(issuer, known, settings)
	}
	return issuer != "" && issuer == known.Issuer
}

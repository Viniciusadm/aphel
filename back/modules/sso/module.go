package sso

import (
	"context"
	"net/http"
	"slices"

	"aphel/contracts/sso"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/oauth"
)

const (
	key          = "sso"
	discoveryURL = "discovery_url"
	buttonLabel  = "button_label"
	defaultLabel = "Login corporativo"
)

var corporate = &sso.Provider{Key: key, Label: label, Endpoints: endpoints, Email: verifiedEmail}

var Module = module.Module{
	Key:         key,
	Name:        "Single sign-on (OIDC)",
	Description: "Single sign-on with any corporate OpenID Connect provider (Okta, Keycloak, Auth0, Entra ID…)",
	Routes:      routes,
	Tables:      []string{"sso_oauth_states"},
	Contracts:   []module.Contract{sso.Contract},
	Extensions:  []any{sso.Flows(flows{}), discovery{}, corporate},
	Lifecycle:   module.Lifecycle{Validate: validate, Test: test, Hints: sso.CallbackHint(key)},
	Migrations:  []module.Migration{{Version: 1, Description: "create oauth states", File: "0001_oauth_states.sql"}},
	Settings: slices.Concat([]module.Setting{
		{Key: discoveryURL, Label: "Emissor (issuer) ou URL de descoberta", Kind: module.URL, Required: true, Help: "Ex.: https://empresa.okta.com ou https://sso.empresa.com/realms/main/.well-known/openid-configuration"},
		{Key: buttonLabel, Label: "Rótulo do botão", Kind: module.Text, Default: defaultLabel, Help: "Texto exibido no botão da tela de login"},
	}, sso.LoginSettings),
}

func routes(r *httpapi.Group) {
	r.Get("/sso/status", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(flows{}.Status(r.Context(), corporate))
	})
	sso.Mount(r, corporate, nil)
}

func label(settings module.Settings) string {
	if text := settings.Text(buttonLabel); text != "" {
		return text
	}
	return defaultLabel
}

func endpoints(ctx context.Context, settings module.Settings) (*oauth.Endpoints, error) {
	address, ok := oauth.DiscoveryURL(settings.Text(discoveryURL))
	if !ok {
		return nil, sso.Refused(sso.CodeNotConfigured, "the identity provider is not configured")
	}
	known, err := documents.In(ctx)
	if err != nil {
		return nil, err
	}
	return known.Discover(ctx, address)
}

func verifiedEmail(claims oauth.Claims, _ module.Settings) (string, error) {
	if !claims.Flag("email_verified") {
		return "", sso.NotVerified("the identity provider did not confirm the e-mail")
	}
	if email := claims.Text("email"); email != "" {
		return email, nil
	}
	return "", sso.NotVerified("the id token has no e-mail")
}

func validate(settings map[string]any) []fault.Violation {
	found := sso.CheckLogin(settings)
	if address := module.Settings(settings).Text(discoveryURL); address != "" {
		if _, ok := oauth.DiscoveryURL(address); !ok {
			found = append(found, fault.Violation{Field: discoveryURL, Message: "use um endereço https:// do emissor"})
		}
	}
	return found
}

func test(ctx context.Context, settings map[string]any) (*module.TestResult, error) {
	written := module.Settings(settings).Text(discoveryURL)
	if written == "" {
		stored, err := module.SettingsOf(ctx, key)
		if err != nil {
			return nil, err
		}
		written = stored.Text(discoveryURL)
	}
	address, ok := oauth.DiscoveryURL(written)
	if !ok {
		return &module.TestResult{Code: "invalid_address", Message: written}, nil
	}
	found, err := oauth.Discover(ctx, address)
	if err != nil {
		return &module.TestResult{Code: "unreachable", Message: address}, nil
	}
	return &module.TestResult{OK: true, Code: "ok", Message: found.Issuer}, nil
}

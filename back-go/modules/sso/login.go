package sso

import (
	"context"
	"log/slog"
	"net/http"

	"aphel/contracts/sso"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/module"
	"aphel/oauth"
)

type startQuery struct {
	Redirect  *string `query:"redirect"`
	LoginHint *string `query:"login_hint"`
}

type callbackQuery struct {
	State *string `query:"state"`
	Code  *string `query:"code"`
	Error *string `query:"error"`
}

func (flows) Mount(routes *httpapi.Group, provider *sso.Provider) {
	path := "/public/" + provider.Key
	routes.Open(http.MethodGet, path+"/login", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[startQuery](r)
		if err != nil {
			return err
		}
		address, err := begin(r.Context(), provider, query)
		if err != nil {
			return refuse(w, r, provider, err)
		}
		return sso.Redirect(w, address)
	})
	routes.Open(http.MethodGet, path+"/callback", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[callbackQuery](r)
		if err != nil {
			return err
		}
		return callback(w, r, provider, query)
	})
}

func refuse(w http.ResponseWriter, r *http.Request, provider *sso.Provider, err error) error {
	code := sso.ShownCode(err)
	slog.InfoContext(r.Context(), "single sign-on refused", "module", provider.Key, "code", code, "error", err)
	return refuseWith(w, code)
}

func refuseWith(w http.ResponseWriter, code string) error {
	return sso.Redirect(w, loginPath+"?sso_error="+code)
}

func begin(ctx context.Context, provider *sso.Provider, query startQuery) (string, error) {
	if err := checkRate(ctx, provider.Key, "sso_start"); err != nil {
		return "", err
	}
	settings, err := module.SettingsOf(ctx, provider.Key)
	if err != nil {
		return "", err
	}
	login, email := sso.LoginOf(settings), tidyEmail(pointed(query.LoginHint))
	if login.ClientID == "" {
		return "", sso.Refused(sso.CodeNotConfigured, "the login provider is not configured")
	}
	if email != "" && login.Refuses(email) {
		return "", sso.Refused(sso.CodeDomainNotAllowed, "this domain does not sign in here")
	}
	known, err := provider.Endpoints(ctx, settings)
	if err != nil {
		return "", err
	}
	callback, err := sso.CallbackURL(ctx, provider.Key)
	if err != nil {
		return "", err
	}
	fresh, err := flows{}.Remember(ctx, provider.Key, purposeLogin, nil, safeRedirect(query.Redirect))
	if err != nil {
		return "", err
	}
	extra := append([]oauth.Parameter{}, provider.Parameters...)
	if email != "" {
		extra = append(extra, oauth.Parameter{Name: loginHint, Value: email})
	}
	return oauth.Authorization{
		ClientID: login.ClientID, RedirectURI: callback, Scopes: loginScopes,
		State: fresh.State, Nonce: fresh.Nonce, Verifier: fresh.Verifier, Extra: extra,
	}.URL(known.Authorization), nil
}

func callback(w http.ResponseWriter, r *http.Request, provider *sso.Provider, query callbackQuery) error {
	ctx, code := r.Context(), pointed(query.Code)
	if err := checkRate(ctx, provider.Key, "sso_callback"); err != nil {
		return refuse(w, r, provider, err)
	}
	state, err := consume(ctx, provider.Key, pointed(query.State))
	switch {
	case err != nil:
		return refuse(w, r, provider, err)
	case state == nil:
		return refuseWith(w, sso.CodeInvalidState)
	case state.Purpose != purposeLogin && provider.Complete == nil:
		return refuseWith(w, sso.CodeInvalidState)
	case state.Purpose != purposeLogin && query.Error != nil:
		return provider.Complete(w, r, state, "")
	case state.Purpose != purposeLogin:
		return provider.Complete(w, r, state, code)
	case query.Error != nil:
		return refuseWith(w, sso.CodeAccessDenied)
	case code == "" || len(code) > longestCode:
		return refuseWith(w, sso.CodeInvalidRequest)
	}
	signed, err := finish(ctx, provider, state, code)
	if err != nil {
		return refuse(w, r, provider, err)
	}
	if err := signed.WriteCookie(ctx, w); err != nil {
		return refuse(w, r, provider, err)
	}
	return sso.Redirect(w, destination(signed, state.Redirect))
}

func finish(ctx context.Context, provider *sso.Provider, state *sso.State, code string) (*identity.SignedIn, error) {
	settings, err := module.SettingsOf(ctx, provider.Key)
	if err != nil {
		return nil, err
	}
	found, err := exchange(ctx, provider, settings, state, code)
	if err != nil {
		return nil, err
	}
	if found.Claims == nil {
		return nil, sso.Refused(oauth.CodeInvalidToken, "the provider did not return an id token")
	}
	written, err := provider.Email(found.Claims, settings)
	if err != nil {
		return nil, err
	}
	email := tidyEmail(written)
	if email == "" {
		return nil, sso.NotVerified("the provider returned an invalid e-mail")
	}
	if sso.LoginOf(settings).Refuses(email) {
		return nil, sso.Refused(sso.CodeDomainNotAllowed, "this domain does not sign in here")
	}
	signed, err := identity.SignInExternal(ctx, provider.Key, email)
	if err == nil && signed == nil {
		err = sso.Refused(sso.CodeNoAccount, "no active account has this e-mail")
	}
	return signed, err
}

func destination(signed *identity.SignedIn, redirect *string) string {
	switch {
	case signed.Session != nil && redirect != nil:
		return *redirect
	case signed.Session != nil:
		return "/"
	case redirect != nil:
		return twoFactorPath + "?" + oauth.EncodeParameters([]oauth.Parameter{{Name: "redirect", Value: *redirect}})
	}
	return twoFactorPath
}

func pointed(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

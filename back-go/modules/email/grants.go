package email

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/mailboxes"
	"aphel/contracts/sso"
	"aphel/fault"
	"aphel/module"
	"aphel/oauth"
)

const (
	codeNotAuthorized  = "mail_not_authorized"
	codeRevoked        = "mail_authorization_revoked"
	codeNoRefreshToken = "mail_no_refresh_token"
	codeConnectFailed  = "mail_connect_failed"

	accessToken  = "access_token"
	tokenRefresh = "refresh_token"
	expiry       = "expires_at"

	usualLifetime = time.Hour
	expiryMargin  = 2 * time.Minute
	longestCode   = 64
	codeTaken     = "already_connected"
)

type grants struct{}

func shownCode(err error) string {
	known := fault.From(err)
	switch {
	case known.Kind == fault.Unavailable, known.Kind == fault.Configuration && known.Code == "":
		return oauth.CodeProviderUnavailable
	case known.Kind == fault.Conflict:
		return codeTaken
	}
	code := known.CodeName()
	if code == "" || len(code) > longestCode || strings.ContainsFunc(code, func(letter rune) bool { return letter != '_' && (letter < 'a' || letter > 'z') }) {
		return codeConnectFailed
	}
	return code
}

func refuseGrant(w http.ResponseWriter, code string) error {
	return sso.Redirect(w, accountPage("error", code))
}

func (grants) Start(w http.ResponseWriter, r *http.Request, provider *mailboxes.OAuth) error {
	address, err := consentURL(r.Context(), provider)
	if err != nil {
		slog.Info("mailbox connection start refused", "module", provider.Identity.Key, "code", fault.From(err).CodeName())
		return refuseGrant(w, shownCode(err))
	}
	return sso.Redirect(w, address)
}

func consentURL(ctx context.Context, provider *mailboxes.OAuth) (string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	key := provider.Identity.Key
	flows, settings, credentials, err := clientOf(ctx, key)
	if err != nil {
		return "", sso.Refused(sso.CodeNotConfigured, "configure the client id and secret first")
	}
	endpoints, err := provider.Identity.Endpoints(ctx, settings)
	if err != nil {
		return "", err
	}
	fresh, err := flows.Remember(ctx, key, mailboxes.Purpose, &scope.UserID, nil)
	if err != nil {
		return "", err
	}
	callback, err := sso.CallbackURL(ctx, key)
	if err != nil {
		return "", err
	}
	extra := append([]oauth.Parameter{}, provider.Consent...)
	_, address, err := senderOf(ctx, scope.UserID)
	if address != "" {
		extra = append(extra, oauth.Parameter{Name: "login_hint", Value: address})
	}
	return oauth.Authorization{
		ClientID: credentials.ClientID, RedirectURI: callback, Scopes: provider.Scopes, State: fresh.State, Nonce: fresh.Nonce, Verifier: fresh.Verifier, Extra: extra,
	}.URL(endpoints.Authorization), err
}

func clientOf(ctx context.Context, key string) (sso.Flows, module.Settings, oauth.Credentials, error) {
	settings, err := module.SettingsOf(ctx, key)
	if err != nil {
		return nil, nil, oauth.Credentials{}, err
	}
	flows, err := sso.FindFlows(ctx)
	if err != nil {
		return nil, nil, oauth.Credentials{}, err
	}
	credentials, err := flows.Credentials(ctx, key, settings)
	return flows, settings, credentials, err
}

func (grants) Complete(w http.ResponseWriter, r *http.Request, provider *mailboxes.OAuth, state *sso.State, code string) error {
	switch {
	case state.Purpose != mailboxes.Purpose:
		return refuseGrant(w, sso.CodeInvalidState)
	case code == "":
		return refuseGrant(w, sso.CodeAccessDenied)
	}
	if err := connectGranted(r.Context(), provider, state, code); err != nil {
		slog.Info("mailbox connection refused", "module", provider.Identity.Key, "code", fault.From(err).CodeName())
		return refuseGrant(w, shownCode(err))
	}
	return sso.Redirect(w, accountPage("connected", provider.Key))
}

func connectGranted(ctx context.Context, provider *mailboxes.OAuth, state *sso.State, code string) error {
	if state.UserID == nil {
		return sso.Refused(sso.CodeInvalidState, "invalid state")
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	scope, err := app.LoadScope(ctx, *state.UserID)
	if err != nil {
		return err
	}
	if scope == nil {
		return forbidden("not a member")
	}
	ctx = access.With(ctx, scope)
	flows, err := sso.FindFlows(ctx)
	if err != nil {
		return err
	}
	exchanged, err := flows.Exchange(ctx, provider.Identity, state, code)
	if err != nil {
		return err
	}
	if exchanged.Tokens.Refresh == nil || *exchanged.Tokens.Refresh == "" {
		return sso.Refused(codeNoRefreshToken, "the provider did not grant offline access")
	}
	_, err = connectMailbox(ctx, ConnectRequest{Provider: provider.Key, Settings: map[string]any{}, Credentials: grantedBy(exchanged.Tokens, nil)})
	return err
}

func grantedBy(tokens *oauth.Tokens, before mailboxes.Credentials) mailboxes.Credentials {
	granted := mailboxes.Credentials{}
	for key, value := range before {
		granted[key] = value
	}
	granted[accessToken] = tokens.Access
	if tokens.Refresh != nil && *tokens.Refresh != "" {
		granted[tokenRefresh] = *tokens.Refresh
	}
	lifetime := usualLifetime
	if tokens.Expires != nil && *tokens.Expires > 0 {
		lifetime = time.Duration(*tokens.Expires) * time.Second
	}
	granted[expiry] = clock.Now().Add(lifetime).UTC().Format(time.RFC3339)
	return granted
}

func usableToken(credentials mailboxes.Credentials) string {
	var until time.Time
	switch written := credentials[expiry].(type) {
	case string:
		until, _ = time.Parse(time.RFC3339, written)
	case float64:
		until = time.Unix(int64(written), 0)
	case json.Number:
		seconds, _ := written.Int64()
		until = time.Unix(seconds, 0)
	}
	if !until.After(clock.Now().Add(expiryMargin)) {
		return ""
	}
	return credentials.Text(accessToken)
}

func notAuthorized(code, message string) error { return fault.New(fault.Unauthorized, code, message) }

func renew(ctx context.Context, provider *mailboxes.OAuth, credentials mailboxes.Credentials, account *mailboxes.Account) (mailboxes.Credentials, error) {
	token := credentials.Text(tokenRefresh)
	if token == "" {
		return nil, notAuthorized(codeNotAuthorized, "the mailbox has no refresh token; connect it again")
	}
	_, settings, client, err := clientOf(ctx, provider.Identity.Key)
	if err != nil {
		return nil, err
	}
	endpoints, err := provider.Identity.Endpoints(ctx, settings)
	if err != nil {
		return nil, err
	}
	tokens, err := endpoints.Refresh(ctx, client, token, provider.RefreshScopes)
	if fault.Is(err, oauth.CodeInvalidGrant) {
		return nil, notAuthorized(codeRevoked, "the mailbox authorization was revoked or expired; connect it again")
	}
	if err != nil {
		return nil, err
	}
	fresh := grantedBy(tokens, credentials)
	if account != nil && account.Persist != nil {
		if err := account.Persist(ctx, fresh); err != nil {
			slog.Warn("could not persist refreshed mailbox credentials", "mailbox_id", account.MailboxID, "error", err)
		}
	}
	if fresh.Text(accessToken) == "" {
		return nil, notAuthorized(codeNotAuthorized, "the mailbox has no access token")
	}
	return fresh, nil
}

func (grants) Run(ctx context.Context, provider *mailboxes.OAuth, credentials mailboxes.Credentials, account *mailboxes.Account, work func(token string) error) (mailboxes.Credentials, error) {
	if account != nil {
		credentials = account.Credentials
	}
	var refreshed mailboxes.Credentials
	var err error
	token := usableToken(credentials)
	if token == "" {
		if refreshed, err = renew(ctx, provider, credentials, account); err != nil {
			return nil, err
		}
		token = refreshed.Text(accessToken)
	}
	err = work(token)
	if refreshed != nil || !fault.Is(err, mailboxes.CodeTokenRejected) {
		return refreshed, err
	}
	fresh, failure := renew(ctx, provider, credentials, account)
	if failure != nil {
		return nil, failure
	}
	return fresh, work(fresh.Text(accessToken))
}

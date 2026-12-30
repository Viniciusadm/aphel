package mailboxes

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"aphel/contracts/sso"
	"aphel/fault"
	"aphel/module"
	"aphel/oauth"
)

const (
	CodeCursorExpired  = "mail_cursor_expired"
	CodeNotFound       = "mail_not_found"
	CodeTokenRejected  = "mail_token_rejected"
	CodeAPIFailed      = "mail_api_failed"
	CodeAccessDenied   = "mail_access_denied"
	CodeInvalidMessage = "mail_invalid_message"

	Purpose = "mail"
	Page    = "/account/mailboxes"

	accessTime       = 60 * time.Second
	longestDocument  = 40 << 20
	fetchedTogether  = 4
	oauthUnavailable = "mailbox_oauth_unavailable"
	unavailable      = "the mail provider is unavailable, try again later"
)

type OAuth struct {
	Identity      *sso.Provider
	Key           string
	Scopes        []string
	Consent       []oauth.Parameter
	RefreshScopes string
}

func ConnectPath(key string) string { return "/api/v1/" + key + "/mail/connect" }

type Grants interface {
	Start(w http.ResponseWriter, r *http.Request, provider *OAuth) error
	Complete(w http.ResponseWriter, r *http.Request, provider *OAuth, state *sso.State, code string) error
	Run(ctx context.Context, provider *OAuth, credentials Credentials, account *Account, work func(token string) error) (refreshed Credentials, err error)
}

func grants(ctx context.Context) (Grants, error) {
	return module.Require[Grants](ctx, oauthUnavailable, "mailbox OAuth is not enabled")
}

func (o *OAuth) Start(w http.ResponseWriter, r *http.Request) error {
	known, err := grants(r.Context())
	if err != nil {
		return sso.Redirect(w, Page+"?error="+oauthUnavailable)
	}
	return known.Start(w, r, o)
}

func (o *OAuth) Complete(w http.ResponseWriter, r *http.Request, state *sso.State, code string) error {
	known, err := grants(r.Context())
	if err != nil {
		return sso.Redirect(w, Page+"?error="+oauthUnavailable)
	}
	return known.Complete(w, r, o, state, code)
}

func (o *OAuth) Run(ctx context.Context, credentials Credentials, account *Account, work func(token string) error) (Credentials, error) {
	known, err := grants(ctx)
	if err != nil {
		return nil, ProviderFailure(err)
	}
	refreshed, err := known.Run(ctx, o, credentials, account, work)
	return refreshed, ProviderFailure(err)
}

func ProviderFailure(err error) error {
	if err == nil {
		return nil
	}
	known := fault.From(err)
	switch known.Kind {
	case fault.Unauthorized:
		return Fail(Authentication, "%s", known.Message)
	case fault.Unavailable, fault.Configuration, fault.RateLimited:
		return Fail(Unreachable, "%s", known.Message)
	case fault.Internal, fault.Persistence:
		slog.Error("mail provider failed", "error", err)
		return Fail(Unexpected, "internal server error")
	}
	return Fail(Rejected, "%s", known.Message)
}

var client = sync.OnceValue(func() *http.Client { return &http.Client{Timeout: accessTime} })

func refused(status int) error {
	slog.Warn("mail provider request refused", "status", status)
	switch {
	case status == http.StatusUnauthorized:
		return fault.New(fault.Unauthorized, CodeTokenRejected, "the mail provider rejected the access token")
	case status == http.StatusForbidden:
		return fault.New(fault.Forbidden, CodeAccessDenied, "the mail provider refused the access; check the granted permissions")
	case status == http.StatusNotFound:
		return fault.New(fault.NotFound, CodeNotFound, "the mail item no longer exists")
	case status == http.StatusGone:
		return fault.New(fault.Validation, CodeCursorExpired, "the sync cursor expired")
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return fault.New(fault.Unavailable, oauth.CodeProviderUnavailable, unavailable)
	}
	return fault.New(fault.Validation, CodeAPIFailed, "the mail provider refused the request")
}

func Fetch(ctx context.Context, token string, request *http.Request) ([]byte, error) {
	request = request.WithContext(ctx)
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client().Do(request)
	if err != nil {
		return nil, fault.New(fault.Unavailable, oauth.CodeProviderUnavailable, "the mail provider could not be reached")
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, refused(response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, longestDocument+1))
	if err != nil {
		return nil, fault.New(fault.Unavailable, oauth.CodeProviderUnavailable, "the mail provider answered with an unreadable body")
	}
	if len(content) > longestDocument {
		return nil, fault.New(fault.Validation, CodeAPIFailed, "the mail provider answered with a body that is too large")
	}
	return content, nil
}

func FetchJSON[T any](ctx context.Context, token string, request *http.Request) (answer T, err error) {
	content, err := Fetch(ctx, token, request)
	if err != nil || len(content) == 0 {
		return answer, err
	}
	if json.Unmarshal(content, &answer) != nil {
		return answer, fault.New(fault.Validation, CodeAPIFailed, "the mail provider answered with invalid JSON")
	}
	return answer, nil
}

func FetchEach[T any](ctx context.Context, ids []string, fetch func(ctx context.Context, id string) (*T, error)) ([]T, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	found, slots := make([]*T, len(ids)), make(chan struct{}, fetchedTogether)
	var running sync.WaitGroup
	for index, id := range ids {
		slots <- struct{}{}
		running.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			item, err := fetch(ctx, id)
			if err != nil {
				cancel(err)
			}
			found[index] = item
		})
	}
	running.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	items := make([]T, 0, len(found))
	for _, item := range found {
		if item != nil {
			items = append(items, *item)
		}
	}
	return items, nil
}

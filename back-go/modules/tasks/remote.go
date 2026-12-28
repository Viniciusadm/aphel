package tasks

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/sso"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/oauth"
	"aphel/secrets"
	"aphel/tenant"
	"aphel/worktime"
)

const (
	calendarPurpose = "calendar"
	accountField    = "account_email"
	tokenField      = "refresh_token"
	hiddenToken     = "[redacted]"

	syncAllJob = "tasks.calendar_sync_all"
	syncJob    = "tasks.calendar_sync"
	pushJob    = "tasks.calendar_push"
	pushDelay  = 15 * time.Second
)

type remoteCalendars struct{}

type remoteJob struct {
	Provider   string  `json:"provider"`
	UserID     string  `json:"user_id,omitempty"`
	ActivityID string  `json:"activity_id,omitempty"`
	OwnerID    *string `json:"owner_id,omitempty"`
	Deleted    bool    `json:"deleted,omitempty"`
}

func refreshToken(provider *remote_calendar.Provider, userID string) secrets.Key {
	return module.SecretKey(provider.Key(), "user:"+userID+":refresh_token")
}

func notConnected() error {
	return fault.New(fault.NotFound, remote_calendar.CodeNotConnected, "the calendar is not connected")
}

func credentialsOf(ctx context.Context, provider *remote_calendar.Provider) (oauth.Credentials, module.Settings, error) {
	settings, err := module.SettingsOf(ctx, provider.Key())
	if err != nil {
		return oauth.Credentials{}, nil, err
	}
	flows, err := sso.FindFlows(ctx)
	if err != nil {
		return oauth.Credentials{}, nil, err
	}
	found, err := flows.Credentials(ctx, provider.Key(), settings)
	return found, settings, err
}

func (remoteCalendars) Status(ctx context.Context, provider *remote_calendar.Provider) (*remote_calendar.Status, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	_, _, problem := credentialsOf(ctx, provider)
	status := &remote_calendar.Status{CanConnect: scope.Has(provider.Permission), Configured: problem == nil}
	known, err := findConnection(ctx, provider.Key(), scope.UserID)
	if known != nil {
		status.Connection = known.shown()
	}
	return status, err
}

func (c *connection) shown() *remote_calendar.Connection {
	shown := c.Connection
	if shown.ConnectedAt = clock.Offset(c.created); c.synced != nil {
		synced := clock.Offset(*c.synced)
		shown.LastSyncedAt = &synced
	}
	return &shown
}

func (remoteCalendars) ConnectURL(ctx context.Context, provider *remote_calendar.Provider) (*remote_calendar.ConnectURL, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(provider.Permission); err != nil {
		return nil, err
	}
	credentials, settings, err := credentialsOf(ctx, provider)
	if err != nil {
		return nil, sso.Refused(sso.CodeNotConfigured, "configure the client id and secret first")
	}
	endpoints, err := provider.Login.Endpoints(ctx, settings)
	if err != nil {
		return nil, err
	}
	flows, err := sso.FindFlows(ctx)
	if err != nil {
		return nil, err
	}
	fresh, err := flows.Remember(ctx, provider.Key(), calendarPurpose, &scope.UserID, nil)
	if err != nil {
		return nil, err
	}
	callback, err := sso.CallbackURL(ctx, provider.Key())
	if err != nil {
		return nil, err
	}
	extra := append([]oauth.Parameter{}, provider.Parameters...)
	email, err := emailOf(ctx, scope.UserID)
	if email != nil {
		extra = append(extra, oauth.Parameter{Name: "login_hint", Value: *email})
	}
	return &remote_calendar.ConnectURL{URL: oauth.Authorization{
		ClientID: credentials.ClientID, RedirectURI: callback, Scopes: provider.Scopes, State: fresh.State, Nonce: fresh.Nonce, Verifier: fresh.Verifier, Extra: extra,
	}.URL(endpoints.Authorization)}, err
}

func (remoteCalendars) Complete(w http.ResponseWriter, r *http.Request, provider *remote_calendar.Provider, state *sso.State, code string) error {
	refuse := func(code string) error { return sso.Redirect(w, provider.Page("calendar_error="+code)) }
	switch {
	case state.Purpose != calendarPurpose:
		return refuse(sso.CodeInvalidState)
	case code == "":
		return refuse(sso.CodeAccessDenied)
	}
	err := connect(r.Context(), provider, state, code)
	if err == nil {
		return sso.Redirect(w, provider.Page("calendar=connected"))
	}
	slog.Info("calendar connection refused", "module", provider.Key(), "code", failureCode(err))
	for _, known := range []string{remote_calendar.CodeNoRefreshToken, access.CodePermissionDenied} {
		if fault.Is(err, known) {
			return refuse(known)
		}
	}
	return refuse(sso.ShownCode(err))
}

func accountOf(claims oauth.Claims) *string {
	email := claims.Text("email")
	if email == "" {
		email = claims.Text("preferred_username")
	}
	if !strings.Contains(email, "@") {
		return nil
	}
	email = strings.ToLower(email)
	return &email
}

func scopeOf(ctx context.Context, userID string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return app.LoadScope(ctx, userID)
}

func connect(ctx context.Context, provider *remote_calendar.Provider, state *sso.State, code string) error {
	if state.UserID == nil {
		return sso.Refused(sso.CodeInvalidState, "invalid state")
	}
	userID := *state.UserID
	scope, err := scopeOf(ctx, userID)
	if err != nil {
		return err
	}
	if scope == nil {
		return fault.New(fault.Forbidden, access.CodePermissionDenied, "not a member")
	}
	if err := scope.Require(provider.Permission); err != nil {
		return err
	}
	ctx = access.With(ctx, scope)
	flows, err := sso.FindFlows(ctx)
	if err != nil {
		return err
	}
	exchanged, err := flows.Exchange(ctx, provider.Login, state, code)
	if err != nil {
		return err
	}
	if exchanged.Tokens.Refresh == nil || *exchanged.Tokens.Refresh == "" {
		return sso.Refused(remote_calendar.CodeNoRefreshToken, "the provider did not grant offline access")
	}
	email := accountOf(exchanged.Claims)
	before, err := findConnection(ctx, provider.Key(), userID)
	if err != nil {
		return err
	}
	var previous *string
	if before != nil {
		previous = before.AccountEmail
	}
	err = changeConnection(ctx, provider.Connected, userID, email, []change.Field{{Field: accountField, Old: previous, New: email}, {Field: tokenField, New: hiddenToken}},
		func(ctx context.Context, tx *database.Tx) error {
			if err := secrets.Store(ctx, tx, refreshToken(provider, userID), *exchanged.Tokens.Refresh); err != nil {
				return err
			}
			return saveConnection(ctx, tx, provider.Key(), userID, email)
		})
	if err != nil {
		return err
	}
	return enqueueSync(ctx, provider.Key(), userID)
}

func changeConnection(ctx context.Context, event, userID string, email *string, changes []change.Field, apply func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := apply(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Type: event, Payload: map[string]any{"user_id": userID, accountField: email}, Changes: changes})
	})
}

func connected(ctx context.Context, provider *remote_calendar.Provider) (*connection, string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, "", err
	}
	known, err := findConnection(ctx, provider.Key(), scope.UserID)
	if err == nil && known == nil {
		err = notConnected()
	}
	return known, scope.UserID, err
}

func (remoteCalendars) Disconnect(ctx context.Context, provider *remote_calendar.Provider) error {
	known, userID, err := connected(ctx, provider)
	if err != nil {
		return err
	}
	changes := []change.Field{{Field: accountField, Old: known.AccountEmail}, {Field: tokenField, Old: hiddenToken}}
	return changeConnection(ctx, provider.Disconnected, userID, known.AccountEmail, changes, func(ctx context.Context, tx *database.Tx) error {
		if err := secrets.Remove(ctx, tx, refreshToken(provider, userID)); err != nil {
			return err
		}
		return deleteConnection(ctx, tx, provider.Key(), userID)
	})
}

func (remoteCalendars) Sync(ctx context.Context, provider *remote_calendar.Provider) error {
	if err := access.Require(ctx, provider.Permission); err != nil {
		return err
	}
	_, userID, err := connected(ctx, provider)
	if err != nil {
		return err
	}
	return enqueueSync(ctx, provider.Key(), userID)
}

func (remoteCalendars) Busy(ctx context.Context, provider *remote_calendar.Provider, userID string, from, to time.Time) ([]worktime.Span, bool, error) {
	known, err := findConnection(ctx, provider.Key(), userID)
	if err != nil || known == nil || known.Status == remote_calendar.Revoked {
		return nil, false, err
	}
	scope, refusal, err := usableScope(ctx, provider, userID)
	if err != nil || refusal != nil {
		return nil, true, err
	}
	token, err := accessToken(access.With(ctx, scope), provider, userID)
	if err != nil {
		return nil, false, err
	}
	found, err := provider.Busy(ctx, token, from, to)
	busy := []worktime.Span{}
	for _, span := range found {
		if span.To.After(span.From) && span.To.After(from) && span.From.Before(to) {
			busy = append(busy, span)
		}
	}
	return busy, true, err
}

func enqueueSync(ctx context.Context, key, userID string) error {
	_, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: syncJob, Payload: remoteJob{Provider: key, UserID: userID}, UniqueKey: key + ".sync:" + userID, MaxAttempts: 1})
	return err
}

func schedulePush(ctx context.Context, key, id string, owner *string, deleted bool) error {
	later := clock.Now().Add(pushDelay)
	_, err := jobs.EnqueueNow(ctx, jobs.Job{
		Kind: pushJob, UniqueKey: key + ".push:" + id, RunAt: &later,
		Payload: map[string]any{"provider": key, "activity_id": id, "owner_id": owner, "deleted": deleted},
	})
	return err
}

func remoteProviders(ctx context.Context) ([]*remote_calendar.Provider, error) {
	return module.Extensions[*remote_calendar.Provider](ctx)
}

func readRemoteJob(ctx context.Context, content json.RawMessage) (*remote_calendar.Provider, remoteJob, error) {
	var wanted remoteJob
	if json.Unmarshal(content, &wanted) != nil {
		return nil, wanted, nil
	}
	providers, err := remoteProviders(ctx)
	for _, provider := range providers {
		if provider.Key() == wanted.Provider {
			return provider, wanted, nil
		}
	}
	return nil, wanted, err
}

func syncEveryone(ctx context.Context, _ jobs.Reserved) error {
	providers, err := remoteProviders(ctx)
	if err != nil {
		return err
	}
	for _, provider := range providers {
		users, err := connectedUsers(ctx, provider.Key())
		if err != nil {
			return err
		}
		for _, userID := range users {
			if err := enqueueSync(ctx, provider.Key(), userID); err != nil {
				return err
			}
		}
	}
	return nil
}

func syncOne(ctx context.Context, job jobs.Reserved) error {
	provider, wanted, err := readRemoteJob(ctx, job.Payload)
	if err != nil || provider == nil || wanted.UserID == "" {
		return err
	}
	return runSync(ctx, provider, wanted.UserID)
}

func pushOne(ctx context.Context, job jobs.Reserved) error {
	provider, wanted, err := readRemoteJob(ctx, job.Payload)
	if err != nil || provider == nil || wanted.ActivityID == "" {
		return err
	}
	failure := push(ctx, provider, &wanted)
	if failure == nil {
		return nil
	}
	if fault.From(failure).Kind == fault.Configuration && job.Attempt < job.MaxAttempts {
		return failure
	}
	slog.Warn("calendar export failed", "module", provider.Key(), "code", failureCode(failure))
	owner := wanted.OwnerID
	if owner == nil {
		linked, err := linkOf(ctx, provider.Key(), wanted.ActivityID)
		if err != nil || linked == nil {
			return err
		}
		owner = &linked.userID
	}
	return markFailure(ctx, provider.Key(), *owner, failure, "unexpected failure while sending the meeting to the calendar")
}

func exportToCalendars(ctx context.Context, event change.Event) error {
	if event.Record == nil || event.Record.Type != kind {
		return nil
	}
	ctx = access.With(ctx, access.System())
	providers, err := remoteProviders(ctx)
	for _, provider := range providers {
		if failure := export(ctx, provider, &event); err == nil {
			err = failure
		}
	}
	return err
}

func export(ctx context.Context, provider *remote_calendar.Provider, event *change.Event) error {
	key, id, deleted := provider.Key(), event.Record.ID, event.Type == eventDeleted
	linked, err := linkOf(ctx, key, id)
	switch {
	case err != nil:
		return err
	case linked != nil:
		return schedulePush(ctx, key, id, &linked.userID, deleted)
	case deleted:
		return nil
	}
	var written struct {
		TypeKey string  `json:"activity_type_key"`
		OwnerID *string `json:"owner_id"`
	}
	meeting, err := meetingKey(ctx, key)
	if err != nil || json.Unmarshal(event.Payload, &written) != nil || written.TypeKey != meeting || written.OwnerID == nil {
		return err
	}
	known, err := findConnection(ctx, key, *written.OwnerID)
	if err != nil || known == nil || known.Status == remote_calendar.Revoked {
		return err
	}
	return schedulePush(ctx, key, id, written.OwnerID, false)
}

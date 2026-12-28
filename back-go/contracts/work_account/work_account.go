package work_account

import (
	"context"
	"net/http"
	"slices"
	"time"

	"aphel/access"
	"aphel/contracts/mailboxes"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/sso"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
	"aphel/module"
)

type Profile struct {
	Address string
	Name    *string
}

type Mail struct {
	mailboxes.OAuth
	Label   string
	Profile func(ctx context.Context, token string) (*Profile, error)
	Page    func(ctx context.Context, token string, wanted *mailboxes.Sync) (*mailboxes.Batch, error)
	Send    func(ctx context.Context, token string, raw []byte, inReplyTo string) (id *string, err error)
}

var signIns = &limit.Limiter{Scope: "auth.sso", Limit: 30, Window: 5 * time.Minute}

type Account struct {
	Login    *sso.Provider
	Calendar *remote_calendar.Provider
	Mail     *Mail
}

func New(login *sso.Provider, calendar *remote_calendar.Provider, mail *Mail) *Account {
	calendar.Login, mail.Identity = login, login
	calendar.Permission = access.Permission(login.Key + ".calendar_sync")
	calendar.Connected, calendar.Disconnected = login.Key+".calendar_connected", login.Key+".calendar_disconnected"
	login.Complete = func(w http.ResponseWriter, r *http.Request, state *sso.State, code string) error {
		if state.Purpose == mailboxes.Purpose {
			return mail.Complete(w, r, state, code)
		}
		return calendar.Complete(w, r, state, code)
	}
	return &Account{login, calendar, mail}
}

func (a *Account) Module(name, description string, settings []module.Setting, validate func(map[string]any) []fault.Violation) module.Module {
	return module.Module{
		Key: a.Login.Key, Name: name, Description: description, Requires: []string{"sso"}, Routes: a.routes,
		Permissions: []access.Definition{{Permission: a.Calendar.Permission, RecordScoped: true}},
		Settings:    slices.Concat(settings, sso.LoginSettings, remote_calendar.Settings),
		Extensions:  []any{a.Login, a.Calendar, a.Calendar.Availability(), a.Mail.mailbox()},
		Lifecycle:   module.Lifecycle{Validate: validate, Hints: sso.CallbackHint(a.Login.Key)},
	}
}

type status struct {
	Login    *sso.Status             `json:"login"`
	Calendar *remote_calendar.Status `json:"calendar"`
}

func (a *Account) status(ctx context.Context) (*status, error) {
	flows, err := sso.FindFlows(ctx)
	if err != nil {
		return nil, err
	}
	login, err := flows.Status(ctx, a.Login)
	if err != nil {
		return nil, err
	}
	calendar, err := a.Calendar.Status(ctx)
	return &status{login, calendar}, err
}

func (a *Account) routes(r *httpapi.Group) {
	r.Get("/"+a.Login.Key+"/status", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(a.status(r.Context()))
	})
	r.Get("/"+a.Login.Key+"/mail/connect", a.Mail.Start)
	a.Calendar.Mount(r)
	sso.Mount(r, a.Login, signIns)
}

func (m *Mail) mailbox() *mailboxes.Provider {
	path := mailboxes.ConnectPath(m.Identity.Key)
	return &mailboxes.Provider{
		Key: m.Key, Label: m.Label, Connection: mailboxes.Connection{Kind: "oauth", StartPath: &path},
		Connect: m.connect, Test: m.test, Sync: m.sync, Send: m.send,
	}
}

func (m *Mail) connect(ctx context.Context, request *mailboxes.Request) (*mailboxes.Connected, error) {
	var found *Profile
	refreshed, err := m.Run(ctx, request.Credentials, nil, func(token string) (err error) {
		found, err = m.Profile(ctx, token)
		return err
	})
	if err != nil {
		return nil, err
	}
	if refreshed == nil {
		refreshed = request.Credentials
	}
	return &mailboxes.Connected{Address: found.Address, Name: found.Name, Settings: mailboxes.Settings{}, Credentials: refreshed}, nil
}

func (m *Mail) test(ctx context.Context, account *mailboxes.Account) (mailboxes.Credentials, error) {
	return m.Run(ctx, account.Credentials, account, func(token string) error {
		_, err := m.Profile(ctx, token)
		return err
	})
}

func (m *Mail) sync(ctx context.Context, account *mailboxes.Account, wanted *mailboxes.Sync) (*mailboxes.Batch, error) {
	var batch *mailboxes.Batch
	refreshed, err := m.Run(ctx, account.Credentials, account, func(token string) (err error) {
		batch, err = m.Page(ctx, token, wanted)
		return err
	})
	if err != nil {
		return nil, err
	}
	batch.Refreshed = refreshed
	return batch, nil
}

func (m *Mail) send(ctx context.Context, account *mailboxes.Account, message *mailboxes.Outgoing) (*mailboxes.Sent, error) {
	raw, err := message.Build()
	if err != nil {
		return nil, mailboxes.ProviderFailure(err)
	}
	sent := &mailboxes.Sent{MessageID: message.MessageID}
	sent.Refreshed, err = m.Run(ctx, account.Credentials, account, func(token string) (err error) {
		sent.ProviderID, err = m.Send(ctx, token, raw, message.InReplyTo)
		return err
	})
	return sent, err
}

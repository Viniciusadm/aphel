package remote_calendar

import (
	"context"
	"net/http"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/calendar"
	"aphel/contracts/sso"
	"aphel/httpapi"
	"aphel/module"
	"aphel/oauth"
	"aphel/worktime"
)

const (
	CodeCursorExpired       = "calendar_cursor_expired"
	CodeEventNotFound       = "calendar_event_not_found"
	CodeFailed              = "calendar_api_failed"
	CodeNotConnected        = "calendar_not_connected"
	CodeNoRefreshToken      = "calendar_no_refresh_token"
	CodeRevoked             = "calendar_authorization_revoked"
	CodeMemberUnavailable   = "calendar_member_unavailable"
	CodePermissionRevoked   = "calendar_permission_revoked"
	CodeMeetingTypeNotFound = "calendar_meeting_type_not_found"
	CodeEventFailed         = "calendar_event_failed"
	CodeUnavailable         = "remote_calendars_unavailable"

	Active  = "active"
	Error   = "error"
	Revoked = "revoked"

	MeetingType       = "meeting_type"
	ImportScope       = "import_scope"
	ImportAll         = "all"
	ImportContacts    = "with_contacts"
	UsualMeetingType  = "meeting"
	unavailableNotice = "remote task calendars are not enabled"
)

var Settings = []module.Setting{
	{
		Key: MeetingType, Label: "Tipo de atividade das reuniões", Kind: module.Text, Default: UsualMeetingType,
		Help: "Chave do tipo de atividade usado para reuniões sincronizadas (padrão: meeting)",
	},
	{
		Key: ImportScope, Label: "Eventos importados da agenda", Kind: module.Select, Default: ImportContacts,
		Options: []module.Option{
			{Value: ImportContacts, Label: "Só eventos com algum contato do CRM"}, {Value: ImportAll, Label: "Todos os eventos com horário"},
		},
	},
}

type RemoteEvent struct {
	ID          string
	Etag        *string
	UpdatedAt   *time.Time
	Canceled    bool
	AllDay      bool
	Title       string
	Description string
	Start       *time.Time
	End         *time.Time
	Attendees   []string
}

type LocalEvent struct {
	Title       string
	Description *string
	Start       time.Time
	End         time.Time
}

type Changes struct {
	Events []RemoteEvent
	Cursor *string
}

type Window struct{ Start, End time.Time }

func (w Window) Contains(moment time.Time) bool {
	return !moment.Before(w.Start) && !moment.After(w.End)
}

type Provider struct {
	Login         *sso.Provider
	Permission    access.Permission
	Connected     string
	Disconnected  string
	Scopes        []string
	Parameters    []oauth.Parameter
	RefreshScopes string
	Changes       func(ctx context.Context, token, cursor string, window Window) (*Changes, error)
	Create        func(ctx context.Context, token string, event *LocalEvent) (*RemoteEvent, error)
	Update        func(ctx context.Context, token, id string, event *LocalEvent) (*RemoteEvent, error)
	Delete        func(ctx context.Context, token, id string) error
	Busy          func(ctx context.Context, token string, from, to time.Time) ([]worktime.Span, error)
}

func (p *Provider) Key() string { return p.Login.Key }

func (p *Provider) Page(query string) string { return "/" + p.Key() + "?" + query }

type Connection struct {
	AccountEmail     *string `json:"account_email"`
	Status           string  `json:"status"`
	LastSyncedAt     *string `json:"last_synced_at"`
	LastErrorCode    *string `json:"last_error_code"`
	LastErrorMessage *string `json:"last_error_message"`
	ImportedCount    int     `json:"imported_count"`
	ExportedCount    int     `json:"exported_count"`
	ConnectedAt      string  `json:"connected_at"`
}

type Status struct {
	CanConnect bool        `json:"can_connect"`
	Configured bool        `json:"configured"`
	Connection *Connection `json:"connection"`
}

type ConnectURL struct {
	URL string `json:"url"`
}

type Calendars interface {
	Status(ctx context.Context, provider *Provider) (*Status, error)
	ConnectURL(ctx context.Context, provider *Provider) (*ConnectURL, error)
	Complete(w http.ResponseWriter, r *http.Request, provider *Provider, state *sso.State, code string) error
	Disconnect(ctx context.Context, provider *Provider) error
	Sync(ctx context.Context, provider *Provider) error
	Busy(ctx context.Context, provider *Provider, userID string, from, to time.Time) (busy []worktime.Span, known bool, err error)
}

func find(ctx context.Context) (Calendars, error) {
	return module.Require[Calendars](ctx, CodeUnavailable, unavailableNotice)
}

func (p *Provider) Status(ctx context.Context) (*Status, error) {
	calendars, found, err := module.Provider[Calendars](ctx)
	if err != nil || !found {
		return &Status{}, err
	}
	return calendars.Status(ctx, p)
}

func (p *Provider) Complete(w http.ResponseWriter, r *http.Request, state *sso.State, code string) error {
	calendars, found, err := module.Provider[Calendars](r.Context())
	if err != nil || !found {
		return sso.Redirect(w, p.Page("calendar_error="+CodeUnavailable))
	}
	return calendars.Complete(w, r, p, state, code)
}

func (p *Provider) Availability() *calendar.Availability {
	return &calendar.Availability{Key: p.Key() + ".calendar", Busy: func(ctx context.Context, userID string, from, to time.Time) ([]worktime.Span, bool, error) {
		calendars, found, err := module.Provider[Calendars](ctx)
		if err != nil || !found {
			return nil, false, err
		}
		return calendars.Busy(ctx, p, userID, from, to)
	}}
}

func (p *Provider) Mount(r *httpapi.Group) {
	r.Post("/"+p.Key()+"/calendar/connect", func(w http.ResponseWriter, r *http.Request) error {
		calendars, err := find(r.Context())
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(calendars.ConnectURL(r.Context(), p))
	})
	r.Delete("/"+p.Key()+"/calendar/connection", func(w http.ResponseWriter, r *http.Request) error {
		calendars, err := find(r.Context())
		if err != nil {
			return err
		}
		return httpapi.Done(w, calendars.Disconnect(r.Context(), p))
	})
	r.Post("/"+p.Key()+"/calendar/sync", func(w http.ResponseWriter, r *http.Request) error {
		calendars, err := find(r.Context())
		if err == nil {
			err = calendars.Sync(r.Context(), p)
		}
		if err == nil {
			w.WriteHeader(http.StatusAccepted)
		}
		return err
	})
}

func ParseInstant(written string) *time.Time {
	moment, err := time.Parse(time.RFC3339, written)
	if err != nil {
		return nil
	}
	moment = moment.UTC()
	return &moment
}

func Instant(moment time.Time) string { return clock.Text(moment) }

package messaging

import (
	"context"

	"aphel/contracts/party"
	"aphel/fault"
	"aphel/module"
)

const (
	ChannelPoint = "messaging.channel"

	CodeProviderUnavailable = "messaging_provider_unavailable"
	CodeWebhookUnsupported  = "messaging_webhook_unsupported"
	CodeMediaUnsupported    = "messaging_media_unsupported"
	CodeCredentialsMissing  = "messaging_channel_credentials_missing"
	CodeWindowClosed        = "whatsapp_window_closed"

	WhatsApp = "whatsapp"
	Telegram = "telegram"

	whatsAppWindow = 86_400
)

var Contract = module.Contract{Name: "messaging", Version: "1.1.0", Keys: []module.ContractKey{
	{Key: ChannelPoint, Kind: module.ExtensionPointKey, Description: "Transport, validation, threading and delivery policy supplied by channel owners"},
}}

type Failure struct {
	Code      string
	Message   string
	Permanent bool
}

func (f *Failure) Error() string { return f.Code + ": " + f.Message }

func Refused(code, message string) *Failure { return &Failure{code, message, true} }

func Failed(code, message string) *Failure { return &Failure{code, message, false} }

type Credentials map[string]string

func (c Credentials) Require(name string) (string, error) {
	if value := c[name]; value != "" {
		return value, nil
	}
	return "", Refused(CodeCredentialsMissing, "the channel credential "+name+" is not configured")
}

type Connection struct {
	ChannelID   string
	Config      map[string]any
	Credentials Credentials
}

type Window struct {
	Seconds int64
	Code    string
	Message string
}

type Limits struct {
	Window         *Window
	MaxBody        int
	MaxButtons     int
	MaxButtonTitle int
	MaxListOptions int
	Templates      bool
	Media          bool
}

func FamilyLimits(family string) *Limits {
	if family != WhatsApp {
		return nil
	}
	return &Limits{
		Window:  &Window{whatsAppWindow, CodeWindowClosed, "the channel reply window has closed; an approved template is required"},
		MaxBody: 4096, MaxButtons: 3, MaxButtonTitle: 20, MaxListOptions: 10, Templates: true, Media: true,
	}
}

type Option struct {
	Value string            `json:"value"`
	Label map[string]string `json:"label"`
}

type Field struct {
	Key       string            `json:"key"`
	InputType string            `json:"input_type"`
	Required  bool              `json:"required"`
	Label     map[string]string `json:"label"`
	Hint      map[string]string `json:"hint"`
	Options   []Option          `json:"options"`
}

type Rules struct {
	MaxBody        int  `json:"max_body_chars"`
	Media          bool `json:"media,default"`
	MaxButtons     int  `json:"max_buttons,default"`
	MaxButtonTitle int  `json:"max_button_title,default"`
	MaxListOptions int  `json:"max_list_options,default"`
}

type Definition struct {
	Key         string            `json:"key"`
	Family      *string           `json:"family"`
	ContactKind *string           `json:"contact_kind"`
	ReplyWindow *int64            `json:"reply_window_seconds,omitempty"`
	Label       map[string]string `json:"label"`
	Fields      []Field           `json:"fields"`
	Secrets     []Field           `json:"secrets"`
	Defaults    map[string]string `json:"defaults"`
	WebhookPath *string           `json:"webhook_path,omitempty"`
	Rules       *Rules            `json:"rules,omitempty"`
}

type FetchState struct {
	Validity *uint64
	LastUID  *uint64
}

type Fetched struct {
	UID     uint64
	Message *Inbound
}

type FetchBatch struct {
	State    FetchState
	Messages []Fetched
}

type MediaFile struct {
	MimeType string
	Filename *string
	Bytes    []byte
}

type WebhookBatch struct {
	Messages []Inbound
	Statuses []StatusUpdate
}

type Channel struct {
	Definition  Definition
	ContactKind party.PointKind
	References  bool
	Limits      *Limits
	Source      string

	Check   func(config map[string]any) (normalized map[string]any, problems fault.Problems)
	Address func(config map[string]any) string
	Test    func(ctx context.Context, connection *Connection) (string, error)
	Send    func(ctx context.Context, connection *Connection, message *Outgoing) (externalID string, err error)

	Fetch         func(ctx context.Context, connection *Connection, state FetchState, limit int) (*FetchBatch, error)
	FetchMedia    func(ctx context.Context, connection *Connection, ref string) (*MediaFile, error)
	WebhookURL    func(baseURL, channelID string) string
	VerifyWebhook func(connection *Connection, query map[string]string) (string, error)
	ReadWebhook   func(connection *Connection, headers map[string]string, body []byte) (*WebhookBatch, error)
}

const usualBody = 4096

func (c *Channel) Key() string { return c.Definition.Key }

func (c *Channel) Window() *Window {
	if c.Limits == nil {
		return nil
	}
	return c.Limits.Window
}

func (c *Channel) MaxBody() int {
	if c.Limits == nil {
		return usualBody
	}
	return c.Limits.MaxBody
}

func (c *Channel) Family() string {
	if c.Definition.Family == nil {
		return ""
	}
	return *c.Definition.Family
}

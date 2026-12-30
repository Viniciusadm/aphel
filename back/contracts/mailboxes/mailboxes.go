package mailboxes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/contracts/email"
	"aphel/fault"
	"aphel/module"
)

const longestID = 255

type Credentials map[string]any

func (c Credentials) Text(key string) string {
	text, _ := c[key].(string)
	return text
}

type Settings map[string]any

func (s Settings) Text(key string) string {
	text, _ := s[key].(string)
	return strings.TrimSpace(text)
}

type Account struct {
	MailboxID   string
	UserID      string
	Address     string
	Settings    Settings
	Credentials Credentials
	Persist     func(ctx context.Context, credentials Credentials) error
}

type Connection struct {
	Kind      string  `json:"kind"`
	StartPath *string `json:"start_path,omitempty"`
}

var WithCredentials = Connection{Kind: "credentials"}

type Request struct {
	UserID      string
	Settings    Settings
	Credentials Credentials
}

type Connected struct {
	Address     string
	Name        *string
	Settings    Settings
	Credentials Credentials
}

type Attachment struct {
	Name      string
	Type      string
	Content   []byte
	ContentID string
	Inline    bool
}

type Kind string

const CodeProviderUnavailable = "mail_provider_unavailable"

const (
	Message   Kind = "message"
	Bounce    Kind = "bounce"
	AutoReply Kind = "auto_reply"
)

func (k Kind) Automatic() bool { return k != Message }

type Fetched struct {
	ProviderID    *string
	MessageID     string
	InReplyTo     string
	References    []string
	Subject       string
	From          *email.Address
	To            []email.Address
	Cc            []email.Address
	Bcc           []email.Address
	ReplyTo       []email.Address
	Date          *time.Time
	Text          *string
	HTML          *string
	Attachments   []Attachment
	ContentType   string
	AutoSubmitted string
	Bulk          bool
	ReportFor     string
	SentByAccount bool
}

func IsBulk(unsubscribe, precedence string) bool {
	return strings.TrimSpace(unsubscribe) != "" || slices.Contains([]string{"bulk", "list", "junk"}, strings.ToLower(strings.TrimSpace(precedence)))
}

func (f *Fetched) Kind() Kind {
	kind, local := strings.ToLower(f.ContentType), ""
	if f.From != nil {
		local, _, _ = strings.Cut(strings.ToLower(f.From.Address), "@")
	}
	if strings.Contains(kind, "multipart/report") && strings.Contains(kind, "delivery-status") || local == "mailer-daemon" || local == "postmaster" {
		return Bounce
	}
	automatic := strings.ToLower(strings.TrimSpace(f.AutoSubmitted))
	if automatic == "" || automatic == "no" || strings.HasPrefix(automatic, "auto-generated") && f.InReplyTo == "" {
		return Message
	}
	return AutoReply
}

type Sync struct {
	Cursor json.RawMessage
	Since  time.Time
	Limit  int
}

type Batch struct {
	Messages  []Fetched
	Cursor    any
	More      bool
	Refreshed Credentials
}

type Outgoing struct {
	MessageID   string
	From        email.Address
	To          []email.Address
	Cc          []email.Address
	Bcc         []email.Address
	Subject     string
	Text        string
	HTML        *string
	InReplyTo   string
	References  []string
	Attachments []Attachment
}

type Sent struct {
	MessageID  string
	ProviderID *string
	Refreshed  Credentials
}

type Provider struct {
	Key        string
	Label      string
	Connection Connection
	Connect    func(ctx context.Context, request *Request) (*Connected, error)
	Test       func(ctx context.Context, account *Account) (refreshed Credentials, err error)
	Sync       func(ctx context.Context, account *Account, wanted *Sync) (*Batch, error)
	Fetch      func(ctx context.Context, account *Account, id string) (*Fetched, error)
	Send       func(ctx context.Context, account *Account, message *Outgoing) (*Sent, error)
}

func Find(ctx context.Context, key string) (*Provider, error) {
	known, err := module.Extensions[*Provider](ctx)
	if err != nil {
		return nil, err
	}
	matching := slices.DeleteFunc(known, func(provider *Provider) bool { return provider.Key != key })
	switch len(matching) {
	case 0:
		return nil, nil
	case 1:
		return matching[0], nil
	}
	return nil, fault.Newf(fault.Configuration, "", "multiple mailbox providers for %s", key)
}

func Require(ctx context.Context, key string) (*Provider, error) {
	found, err := Find(ctx, key)
	if err == nil && found == nil {
		err = fault.Newf(fault.Validation, "", "mail provider %s is not available", key)
	}
	return found, err
}

type Reason string

const (
	Authentication Reason = "authentication"
	Unreachable    Reason = "connection"
	Rejected       Reason = "rejected"
	Unsupported    Reason = "unsupported"
	Unexpected     Reason = "internal"
)

type Failure struct {
	Reason  Reason
	Message string
}

func Fail(reason Reason, format string, arguments ...any) *Failure {
	return &Failure{reason, fmt.Sprintf(format, arguments...)}
}

func (f *Failure) Error() string { return string(f.Reason) + ": " + f.Message }

func (f *Failure) Retryable() bool { return f.Reason == Unreachable || f.Reason == Unexpected }

func (f *Failure) Unwrap() error {
	code, kind := "", fault.Validation
	switch f.Reason {
	case Authentication:
		code = "mail_provider_authentication"
	case Unreachable:
		code = CodeProviderUnavailable
	case Rejected:
		code = "mail_provider_rejected"
	case Unsupported:
		code = "mail_provider_unsupported"
	default:
		kind = fault.Internal
	}
	return fault.New(kind, code, f.Message)
}

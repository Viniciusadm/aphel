package notifications

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"aphel/change"
	"aphel/files"
	"aphel/mail"
	"aphel/module"
	"aphel/record"
)

const CodeUnavailable = "notification_delivery_unavailable"

type View struct {
	ID        string
	Kind      string
	Title     string
	Body      *string
	Record    *change.Ref
	Actor     *files.User
	Link      *string
	Data      map[string]any
	ReadAt    *time.Time
	CreatedAt time.Time
}

func (v *View) Text(key string) string {
	text, _ := v.Data[key].(string)
	return text
}

type Digest struct {
	Count int
	Lines []string
	More  int
}

type Localized struct {
	RecordType      *string
	DefaultReminder bool
	Digest          *Digest
}

type Intent struct {
	Recipient string
	Kind      string
	Title     string
	Body      *string
	Record    *change.Ref
	ActorID   *string
	Link      *string
	Data      map[string]any
	DedupeKey string
	Localized *Localized
}

type Result string

const (
	Delivered Result = "delivered"
	Duplicate Result = "duplicate"
	Muted     Result = "muted"
	Skipped   Result = "skipped"
)

type Outcome struct {
	Result Result
	ID     string
	InApp  bool
	Email  bool
	Push   bool
}

type Recipient struct {
	ID     string
	Name   string
	Email  string
	Locale *string
}

type RecordSummary struct {
	Title   string
	OwnerID *string
}

type DueTask struct {
	ID      string
	OwnerID string
	Title   string
	DueAt   time.Time
}

type Directory interface {
	VisibleTitle(ctx context.Context, userID string, record change.Ref) (*string, error)
	Recipient(ctx context.Context, userID string) (*Recipient, error)
	RecordSummary(ctx context.Context, record change.Ref) (*RecordSummary, error)
	CanRead(ctx context.Context, userID string, record change.Ref) (bool, error)
	Followers(ctx context.Context, record change.Ref) ([]string, error)
	Zone(ctx context.Context) (*time.Location, error)
	UserZone(ctx context.Context, userID string) (*time.Location, error)
	TokenOwner(ctx context.Context, tokenID string) (*string, error)
	OpenTasksDue(ctx context.Context, ownerID *string, from, to time.Time) ([]DueTask, error)
}

type Circumstances struct {
	Directory Directory
	Actor     *string
	Notified  []string
}

type Source struct {
	Key     string
	Order   int
	Accepts func(event string) bool
	When    func(ctx context.Context, event string) bool
	Intents func(ctx context.Context, circumstances *Circumstances, event *change.Event) ([]Intent, error)
}

func (s *Source) Wants(ctx context.Context, event string) bool {
	return s.Accepts != nil && s.Accepts(event) || s.When != nil && s.When(ctx, event)
}

type Texts struct {
	Headline    func(view *View, actor string, locale mail.Locale) (string, bool)
	Notice      func(view *View, locale mail.Locale) (string, bool)
	ActionLabel func(view *View, locale mail.Locale) (string, bool)
	DefaultPath func(view *View) (string, bool)
}

type FollowerSource func(ctx context.Context, record change.Ref) ([]string, error)

type DigestSource func(ctx context.Context, ownerID *string, from, to time.Time, limit int) ([]DueTask, error)

type Messenger interface {
	Ready(ctx context.Context) (bool, error)
	Send(ctx context.Context, to, title string, body, link *string) error
}

type UserPhone func(ctx context.Context, userID string) (*string, error)

type Delivery interface {
	Directory(ctx context.Context) (Directory, error)
	Dispatch(ctx context.Context, intent Intent) (Outcome, error)
}

func delivery(ctx context.Context) (Delivery, error) {
	return module.Require[Delivery](ctx, CodeUnavailable, "notification delivery is not enabled")
}

func Dispatch(ctx context.Context, intent Intent) (Outcome, error) {
	provider, err := delivery(ctx)
	if err != nil {
		return Outcome{}, err
	}
	return provider.Dispatch(ctx, intent)
}

func FindDirectory(ctx context.Context) (Directory, error) {
	provider, err := delivery(ctx)
	if err != nil {
		return nil, err
	}
	return provider.Directory(ctx)
}

func EventKey(event *change.Event, kind string) string { return "event:" + event.ID + ":" + kind }

func RecordPath(ctx context.Context, subject *change.Ref) (*string, error) {
	if subject == nil {
		return nil, nil
	}
	var base string
	if key, custom := strings.CutPrefix(subject.Type, "custom."); custom {
		base = "objects/" + key
	} else {
		registry, err := module.Registry(ctx)
		if err != nil {
			return nil, err
		}
		entity := registry.Find(subject.Type)
		if entity == nil {
			return nil, nil
		}
		if base, _ = entity.Traits[record.WebPath].(string); base == "" {
			return nil, nil
		}
	}
	path := "/" + base + "/" + subject.ID
	return &path, nil
}

func RecordTypeLabel(ctx context.Context, kind string, locale mail.Locale) (string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return "", err
	}
	if entity := registry.Find(kind); entity != nil {
		return entity.Plural(locale.Tag()), nil
	}
	return kind, nil
}

func PayloadText(payload json.RawMessage, key string) string {
	var members map[string]json.RawMessage
	var text string
	if json.Unmarshal(payload, &members) == nil && json.Unmarshal(members[key], &text) == nil {
		return text
	}
	return ""
}

func JobIntents(ctx context.Context, event *change.Event, kind, link string, data map[string]any) ([]Intent, error) {
	requester := PayloadText(event.Payload, "requested_by")
	if requester == "" {
		return nil, nil
	}
	recordType := PayloadText(event.Payload, "record_type")
	title, err := RecordTypeLabel(ctx, recordType, mail.Portuguese)
	if err != nil {
		return nil, err
	}
	intent := Intent{Recipient: requester, Kind: kind, Title: title, Data: data, DedupeKey: EventKey(event, kind), Localized: &Localized{RecordType: &recordType}}
	if link != "" {
		intent.Link = &link
	}
	return []Intent{intent}, nil
}

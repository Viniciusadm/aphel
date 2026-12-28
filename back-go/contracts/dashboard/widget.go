package dashboard

import (
	"context"
	"strconv"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
	"aphel/payload"
	"aphel/period"
	"aphel/query"

	"github.com/google/uuid"
)

type Size string

const (
	Small  Size = "small"
	Medium Size = "medium"
	Large  Size = "large"
)

func (Size) Choices() []string { return []string{"small", "medium", "large"} }

type ReferenceSetting struct {
	Field        string
	PackageField string
	Kind         string
}

type Widget struct {
	Key           string
	Title         string
	Category      string
	Permissions   []access.Permission
	Order         *int
	Size          Size
	IgnoresPeriod bool
	DisplaySafe   bool
	Defaults      map[string]any
	References    []ReferenceSetting
	Normalize     func(settings *Settings)
	Data          func(ctx context.Context, view *View, settings map[string]any) (any, error)
}

type WidgetSource func(ctx context.Context) ([]*Widget, error)

type View struct {
	Now      time.Time
	Zone     *time.Location
	Period   period.Period
	Previous *period.Period
	Subject  *Subject
}

func (v *View) Filters(conditions ...query.Filter) []query.Filter {
	if v.Subject != nil {
		conditions = append(conditions, *v.Subject.Filter())
	}
	return conditions
}

func (v *View) Within(field string) *query.AggregatePeriod {
	preset, from, to := string(period.Custom), v.Period.From.Format(period.DayLayout), v.Period.To.Format(period.DayLayout)
	return &query.AggregatePeriod{Field: field, Preset: &preset, From: &from, To: &to}
}

func (v *View) Totals(ctx context.Context, recordType string, conditions []query.Filter, metrics []query.Metric, field string) (*query.Aggregated, error) {
	return query.RunAggregate(ctx, &query.Aggregate{
		Type: recordType, Filter: query.And(v.Filters(conditions...)...), Metrics: &metrics, Period: v.Within(field), Compare: v.Previous != nil,
	})
}

func Currency(ctx context.Context) (string, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return "", err
	}
	return profile.Currency, nil
}

type Settings struct {
	written  map[string]any
	known    map[string]bool
	values   map[string]any
	Problems fault.Problems
}

func ReadSettings(written any) *Settings {
	read := &Settings{known: map[string]bool{}, values: map[string]any{}}
	content, ok := written.(map[string]any)
	if written != nil && !ok {
		read.Problems.Check("settings", "must be an object")
	}
	read.written = content
	return read
}

func (s *Settings) Set(key string, value any) { s.values[key] = value }

func (s *Settings) Read(key string) any {
	s.known[key] = true
	return s.written[key]
}

func (s *Settings) Refuse(key, problem string) { s.Problems.Check("settings."+key, problem) }

func (s *Settings) Keep(largest int, otherwise map[string]any) {
	for key := range s.written {
		s.known[key] = true
	}
	content, err := payload.Encode(s.written)
	if len(s.Problems) > 0 || err != nil || len(content) > largest {
		s.Problems = nil
		s.Problems.Check("settings", "must be an object of at most "+strconv.Itoa(largest>>10)+" KB")
		return
	}
	s.values = s.written
	if s.written == nil {
		s.values = otherwise
	}
}

func (s *Settings) Integer(key string, otherwise, least, most int64) int64 {
	value := otherwise
	switch written := s.Read(key).(type) {
	case nil:
	case int64:
		value = written
	default:
		value = least - 1
	}
	if value < least || value > most {
		s.Refuse(key, "must be an integer between "+strconv.FormatInt(least, 10)+" and "+strconv.FormatInt(most, 10))
		value = otherwise
	}
	s.values[key] = value
	return value
}

func (s *Settings) Boolean(key string, otherwise bool) bool {
	value := otherwise
	switch written := s.Read(key).(type) {
	case nil:
	case bool:
		value = written
	default:
		s.Refuse(key, "must be a boolean")
	}
	s.values[key] = value
	return value
}

func (s *Settings) UUID(key string) *string {
	written := s.Read(key)
	if written == nil {
		return nil
	}
	text, _ := written.(string)
	parsed, err := uuid.Parse(text)
	if err != nil {
		s.Refuse(key, "must be a UUID")
		return nil
	}
	id := parsed.String()
	s.values[key] = id
	return &id
}

func (s *Settings) Finish() (map[string]any, fault.Problems) {
	for key := range s.written {
		if !s.known[key] {
			s.Refuse(key, "is not a setting of this widget")
		}
	}
	return s.values, s.Problems
}

type Source struct {
	Key        string
	Collection string
	Available  func(scope *access.Scope) bool
	Data       func(ctx context.Context, view *View, settings map[string]any) (any, error)
}

type EventExclusion interface {
	Exclude(s *database.Statement)
}

type EventScope interface {
	RecordType() string
	Restrict(ctx context.Context, s *database.Statement, records []*query.Plan) error
	Targets(ctx context.Context, ids []string) (map[string]Target, error)
}

type Target struct {
	RecordType string
	RecordID   string
}

type ActivityScope interface {
	Followed(ctx context.Context, userID string, records []Target) (map[Target]bool, error)
}

type ReferenceCatalog interface {
	Kind() string
	PackageKeys(sections map[string]any) []string
	Keys(ctx context.Context) (map[string]string, error)
}

package automation

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
)

type Moment struct {
	Trigger    string          `json:"trigger_type"`
	EventID    *string         `json:"event_id,omitempty"`
	EventType  *string         `json:"event_type,omitempty"`
	OccurredAt *time.Time      `json:"occurred_at,omitempty"`
	ActorType  *string         `json:"actor_type,omitempty"`
	ActorID    *string         `json:"actor_id,omitempty"`
	Changed    []string        `json:"changed_fields"`
	Previous   map[string]any  `json:"previous"`
	Payload    json.RawMessage `json:"payload"`
}

func (m Moment) MarshalJSON() ([]byte, error) {
	type written Moment
	m.Changed, m.Previous = append([]string{}, m.Changed...), m.previous()
	return json.Marshal(struct {
		written
		OccurredAt *clock.Exact `json:"occurred_at,omitempty"`
	}{written(m), clock.OptionalExact(m.OccurredAt)})
}

func (m *Moment) Shown() map[string]any {
	return map[string]any{
		"type": m.Trigger, "event_id": m.EventID, "event_type": m.EventType, "occurred_at": clock.OptionalText(m.OccurredAt),
		"actor":          map[string]any{"type": m.ActorType, "id": m.ActorID},
		"changed_fields": append([]string{}, m.Changed...), "previous": m.previous(), "payload": m.Payload,
	}
}

func (m *Moment) previous() map[string]any {
	if m.Previous == nil {
		return map[string]any{}
	}
	return m.Previous
}

type Candidate struct {
	Record change.Ref
	Moment Moment
}

type TriggerSpec struct {
	Type    string
	Options map[string]any
}

func (s *TriggerSpec) Text(key string) string { return Text(s.Options, key) }

func (s *TriggerSpec) Texts(key string) []string {
	items, _ := s.Options[key].([]any)
	var texts []string
	for _, item := range items {
		if text, _ := item.(string); strings.TrimSpace(text) != "" {
			texts = append(texts, strings.TrimSpace(text))
		}
	}
	return texts
}

func (s TriggerSpec) MarshalJSON() ([]byte, error) {
	shown := map[string]any{"type": s.Type}
	for key, value := range s.Options {
		shown[key] = value
	}
	return json.Marshal(shown)
}

func ParseTrigger(written any) (*TriggerSpec, error) {
	type TriggerSpec struct {
		Type    string `json:"type"`
		Options payload.Rest
	}
	var parsed TriggerSpec
	if err := payload.Convert(written, &parsed); err != nil {
		return nil, err
	}
	return newSpec(parsed.Type, parsed.Options), nil
}

func newSpec(kind string, options map[string]any) *TriggerSpec {
	return &TriggerSpec{Type: kind, Options: options}
}

func (s *TriggerSpec) UnmarshalJSON(written []byte) error {
	parsed, err := ParseTrigger(json.RawMessage(written))
	if err == nil {
		*s = *parsed
	}
	return err
}

type SpecReference struct {
	Path string
	Kind string
	ID   string
}

type RecordFilter struct {
	Path   string
	Filter *query.Filter
}

type Trigger struct {
	Key         string
	Label       string
	Description string
	Options     any
	TimeBased   bool

	Supports   func(entity *record.Entity) bool
	Listens    func(event string) bool
	Candidates func(ctx context.Context, event *change.Event) ([]Candidate, error)
	Accepts    func(spec *TriggerSpec, candidate *Candidate) bool
	Check      func(spec *TriggerSpec, set *fields.Set) fault.Problems
	References func(spec *TriggerSpec) []SpecReference
	Filters    func(spec *TriggerSpec) []RecordFilter
}

func (t *Trigger) Schema() any {
	if t.Options != nil {
		return t.Options
	}
	return map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
}

type (
	TriggerSource func(ctx context.Context) ([]*Trigger, error)
	ActionSource  func(ctx context.Context) ([]*Action, error)
)

func latest[T any](declared []T, key func(T) string) []T {
	var kept []T
	for _, item := range declared {
		kept = append(slices.DeleteFunc(kept, func(earlier T) bool { return key(earlier) == key(item) }), item)
	}
	return kept
}

func gathered[T any, S ~func(context.Context) ([]T, error)](ctx context.Context, key func(T) string) ([]T, error) {
	declared, err := module.Extensions[T](ctx)
	if err != nil {
		return nil, err
	}
	sources, err := module.Extensions[S](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		more, err := source(ctx)
		if err != nil {
			return nil, err
		}
		declared = append(declared, more...)
	}
	return latest(declared, key), nil
}

func Triggers(ctx context.Context) ([]*Trigger, error) {
	return gathered[*Trigger, TriggerSource](ctx, func(trigger *Trigger) string { return trigger.Key })
}

func MomentOf(trigger string, event *change.Event) Moment {
	occurred := event.OccurredAt
	return Moment{
		Trigger: trigger, EventID: &event.ID, EventType: &event.Type, OccurredAt: &occurred,
		ActorType: &event.Actor.Kind, ActorID: event.Actor.ID, Payload: event.Payload,
	}
}

func Single(trigger string, event *change.Event, subject change.Ref) []Candidate {
	return []Candidate{{subject, MomentOf(trigger, event)}}
}

func EventRecord(ctx context.Context, event *change.Event, action string) (*change.Ref, error) {
	if event.Record == nil {
		return nil, nil
	}
	at := strings.LastIndex(event.Type, ".")
	if at < 0 || event.Type[at+1:] != action {
		return nil, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(event.Record.Type)
	if !Automatable(entity) || event.Type != entity.Type+"."+action && event.Type != entity.Events(action) {
		return nil, nil
	}
	return event.Record, nil
}

type identified struct {
	ID any `json:"id"`
}

func Changes(payload json.RawMessage) (changed []string, previous map[string]any) {
	var written struct {
		Changes []struct {
			Field *string `json:"field"`
			Old   any     `json:"old"`
		} `json:"changes"`
	}
	previous = map[string]any{}
	if json.Unmarshal(payload, &written) != nil {
		return nil, previous
	}
	for _, item := range written.Changes {
		if item.Field != nil {
			name := strings.TrimPrefix(*item.Field, "custom_fields.")
			changed, previous[name] = append(changed, name), item.Old
		}
	}
	return changed, previous
}

func StageChange(payload json.RawMessage) (changed []string, previous map[string]any) {
	var written struct {
		From map[string]any `json:"from"`
	}
	previous = map[string]any{}
	if json.Unmarshal(payload, &written) == nil && written.From != nil {
		previous["stage_id"], previous["stage"] = written.From["id"], written.From
	}
	return []string{"stage_id"}, previous
}

func PipelineChange(payload json.RawMessage) (changed []string, previous map[string]any) {
	var written struct {
		From  *identified `json:"from"`
		Stage *identified `json:"from_stage"`
	}
	previous = map[string]any{}
	if json.Unmarshal(payload, &written) == nil {
		if written.From != nil {
			previous["pipeline_id"] = written.From.ID
		}
		if written.Stage != nil {
			previous["stage_id"] = written.Stage.ID
		}
	}
	return []string{"pipeline_id", "stage_id"}, previous
}

func ParentRecords(ctx context.Context, payload json.RawMessage, withLinks bool) ([]change.Ref, error) {
	type link struct {
		Type string `json:"record_type"`
		ID   string `json:"record_id"`
	}
	var written struct {
		link
		Links []link `json:"links"`
	}
	if json.Unmarshal(payload, &written) != nil {
		return nil, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	links := []link{written.link}
	if withLinks {
		links = append(links, written.Links...)
	}
	var parents []change.Ref
	for _, wanted := range links {
		id, valid := clock.ParseID(wanted.ID)
		entity := registry.Find(wanted.Type)
		parent := change.Ref{Type: wanted.Type, ID: id}
		if valid && Automatable(entity) && !Attached(entity) && !slices.Contains(parents, parent) {
			parents = append(parents, parent)
		}
	}
	return parents, nil
}

func OnRecordEvent(event, label, description string, supports func(*record.Entity) bool) *Trigger {
	return &Trigger{
		Key: event, Label: label, Description: description, Supports: supports,
		Listens: func(written string) bool { return written == event },
		Candidates: func(ctx context.Context, happened *change.Event) ([]Candidate, error) {
			if happened.Record == nil {
				return nil, nil
			}
			registry, err := module.Registry(ctx)
			if err != nil {
				return nil, err
			}
			if entity := registry.Find(happened.Record.Type); entity == nil || !supports(entity) {
				return nil, nil
			}
			return Single(event, happened, *happened.Record), nil
		},
	}
}

func Of(kinds ...string) func(*record.Entity) bool {
	return func(entity *record.Entity) bool { return slices.Contains(kinds, entity.Type) }
}

func Text(config map[string]any, key string) string {
	text, _ := config[key].(string)
	return strings.TrimSpace(text)
}

func OnEvent(event, label, description string) *Trigger {
	return &Trigger{
		Key: event, Label: label, Description: description,
		Supports: func(*record.Entity) bool { return true },
		Listens:  func(happened string) bool { return happened == event },
		Candidates: func(_ context.Context, happened *change.Event) ([]Candidate, error) {
			if happened.Record == nil {
				return nil, nil
			}
			return Single(event, happened, *happened.Record), nil
		},
	}
}

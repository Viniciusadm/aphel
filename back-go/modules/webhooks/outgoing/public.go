package outgoing

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/webhooks"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const changesKey = "changes"

var (
	internalKeys  = []string{changesKey, "requested_by"}
	secretMarkers = []string{"secret", "password", "token", "credential", "api_key"}
)

type public struct {
	event    *change.Event
	resource change.PublicResource
	kind     string
	data     any
	previous map[string]any
	context  map[string]any
}

func members(written json.RawMessage) map[string]any {
	var content any
	if payload.Decode(written, &content) != nil {
		return nil
	}
	found, _ := content.(map[string]any)
	return found
}

func shared(key string) bool {
	lowered := strings.ToLower(key)
	return !slices.Contains(internalKeys, lowered) &&
		!slices.ContainsFunc(secretMarkers, func(marker string) bool { return strings.Contains(lowered, marker) })
}

func ownPayload(event *change.Event, content map[string]any) map[string]any {
	data := map[string]any{}
	for key, value := range content {
		if shared(key) {
			data[key] = value
		}
	}
	if _, given := data["id"]; !given && event.Record != nil {
		data["id"] = event.Record.ID
	}
	return data
}

func previousOf(declared *change.Previous, content map[string]any) map[string]any {
	previous := map[string]any{}
	switch {
	case declared == nil:
	case declared.Changes:
		changes, _ := content[changesKey].([]any)
		for _, item := range changes {
			written, _ := item.(map[string]any)
			if field, named := written["field"].(string); named {
				previous[field] = written["old"]
			}
		}
	default:
		if declared.Field != "" {
			previous[declared.Field] = content[cmp.Or(declared.From, "old")]
		}
		for field, from := range declared.Fields {
			previous[field] = content[from]
		}
	}
	return previous
}

func render(ctx context.Context, event *change.Event) (*public, error) {
	declared, known, err := module.FindPublicEvent(ctx, event.Type)
	if err != nil || !known {
		return nil, err
	}
	content := members(event.Payload)
	shown := &public{event: event, resource: declared.Resource, kind: declared.Resource.Key, previous: previousOf(declared.Previous, content), context: map[string]any{}}
	for _, key := range declared.Context {
		if value, given := content[key]; given {
			shown.context[key] = value
		}
	}
	if !declared.Resource.Payload {
		if declared.Resource.Key == change.CustomEvents[0].Resource.Key {
			shown.kind = event.Type[:strings.LastIndexByte(event.Type, '.')]
		}
		if event.Record == nil || event.Record.Type != shown.kind {
			return nil, nil
		}
	}
	switch {
	case declared.Verbatim:
		shown.data = event.Payload
	case declared.Resource.Payload:
		shown.data = ownPayload(event, content)
	case declared.Deleted:
		shown.data = map[string]any{"id": event.Record.ID}
	default:
		if shown.data, err = current(ctx, declared.Resource.Key, *event.Record); err != nil || shown.data == nil {
			return nil, err
		}
	}
	written, err := payload.Encode(shown.data)
	if err != nil {
		return nil, err
	}
	shown.data = json.RawMessage(written)
	return shown, nil
}

func current(ctx context.Context, resource string, subject change.Ref) (any, error) {
	ctx = access.With(ctx, access.System())
	loader, err := webhooks.LoaderOf(ctx, resource)
	if err != nil {
		return nil, err
	}
	if loader != nil {
		return found(loader.Load(ctx, subject.ID))
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(subject.Type)
	if entity == nil || !records.Changeable(entity) {
		return map[string]any{"id": subject.ID}, nil
	}
	values, err := records.Load(ctx, entity, subject.ID)
	if values == nil {
		return found(nil, err)
	}
	return found(values, err)
}

func found(loaded any, err error) (any, error) {
	if err != nil && fault.From(err).Kind == fault.NotFound {
		return nil, nil
	}
	return loaded, err
}

func redactionOf(ctx context.Context, role *string, entity *record.Entity) (*fields.Redaction, error) {
	var policy *fields.Policy
	var err error
	switch {
	case role == nil:
		policy, err = fields.StrictestPolicy(ctx, entity)
	case *role == access.AdminRole:
		return nil, nil
	default:
		policy, err = fields.PolicyOfRole(ctx, *role, entity)
	}
	if err != nil {
		return nil, err
	}
	if redaction := policy.Redaction(); !redaction.Empty() {
		return redaction, nil
	}
	return nil, nil
}

func (p *public) restricted(ctx context.Context, viewer *string) (string, error) {
	if p.resource.Payload {
		return p.body(p.data, p.previous)
	}
	role, err := roleOf(ctx, viewer)
	if err != nil {
		return "", err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return "", err
	}
	data, previous := p.data, maps.Clone(p.previous)
	if entity := registry.Find(p.kind); entity != nil {
		redaction, err := redactionOf(ctx, role, entity)
		if err != nil {
			return "", err
		}
		if redaction != nil {
			visible := members(p.data.(json.RawMessage))
			redaction.Apply(visible)
			data = visible
			maps.DeleteFunc(previous, func(field string, _ any) bool { return redaction.Hides(field) })
		}
	}
	for _, field := range slices.Sorted(maps.Keys(p.resource.Nested)) {
		entity := registry.Find(p.resource.Nested[field])
		if entity == nil {
			continue
		}
		redaction, err := redactionOf(ctx, role, entity)
		if err != nil {
			return "", err
		}
		if redaction == nil {
			continue
		}
		visible, whole := data.(map[string]any)
		if !whole {
			visible = members(data.(json.RawMessage))
		}
		if inner, _ := visible[field].(map[string]any); inner != nil {
			redaction.Apply(inner)
		}
		data = visible
	}
	return p.body(data, previous)
}

func (p *public) body(data any, previous map[string]any) (string, error) {
	envelope := map[string]any{
		"id": p.event.ID, "type": p.event.Type, "actor": map[string]any{"type": p.event.Actor.Kind, "id": p.event.Actor.ID},
		"occurred_at": clock.Millis(p.event.OccurredAt), "data": data,
	}
	if len(previous) > 0 {
		envelope["previous"] = previous
	}
	if len(p.context) > 0 {
		envelope["context"] = p.context
	}
	written, err := payload.Encode(envelope)
	return string(written), err
}

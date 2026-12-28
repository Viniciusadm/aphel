package automation

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/secrets"
)

const (
	secretOwner = "automation"
	customKey   = "custom_fields"
)

type Action struct {
	Key         string
	Label       string
	Description string
	Config      any
	Secrets     []string

	Supports    func(entity *record.Entity) bool
	Permissions func(entity *record.Entity, config map[string]any) []access.Permission
	Creates     func(config map[string]any) string
	RetrySafe   func(config map[string]any) bool
	Check       func(ctx context.Context, validation *Validation, config map[string]any) error
	Describe    func(ctx context.Context, step *Step, config map[string]any) (any, error)
	Execute     func(ctx context.Context, step *Step, config map[string]any) (any, error)
}

func Actions(ctx context.Context) ([]*Action, error) {
	return gathered[*Action, ActionSource](ctx, func(action *Action) string { return action.Key })
}

type Step struct {
	AutomationID string
	RunID        string
	ID           string
	Record       change.Ref
	Data         record.Values
	Fields       *fields.Set
	Now          time.Time
}

func (s *Step) Value(key string) any {
	if value := s.Data[key]; value != nil {
		return value
	}
	custom, _ := s.Data[customKey].(map[string]any)
	return custom[key]
}

func SecretKey(automationID, stepID, name string) secrets.Key {
	return secrets.Key{OwnerType: secretOwner, OwnerID: automationID, Name: stepID + "." + name}
}

func (s *Step) SecretKey(name string) secrets.Key { return SecretKey(s.AutomationID, s.ID, name) }

func (s *Step) Parent(ctx context.Context) (*change.Ref, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	if !Attached(registry.Find(s.Record.Type)) {
		return &s.Record, nil
	}
	kind, _ := s.Data["record_type"].(string)
	written, _ := s.Data["record_id"].(string)
	id, valid := clock.ParseID(written)
	if kind == "" || !valid {
		return nil, nil
	}
	return &change.Ref{Type: kind, ID: id}, nil
}

type Validation struct {
	Entity   *record.Entity
	Fields   *fields.Set
	Path     string
	Problems fault.Problems
}

func (v *Validation) Problem(key, message string) {
	path := v.Path
	if key != "" {
		path += "." + key
	}
	v.Problems.Check(path, message)
}

func (v *Validation) Reference(ctx context.Context, key, kind, id string) error {
	known, err := module.FindReference(ctx, kind)
	if err != nil {
		return err
	}
	found := false
	if known != nil {
		if found, err = known.Exists(ctx, id); err != nil {
			return err
		}
	}
	if !found {
		v.Problem(key, "was not found")
	}
	return nil
}

func (v *Validation) length(key, text string, most int) {
	if utf8.RuneCountInString(text) > most {
		v.Problem(key, fmt.Sprintf("must have at most %d characters", most))
	}
}

func (v *Validation) RequiredText(config map[string]any, key string, most int) {
	text, _ := config[key].(string)
	if strings.TrimSpace(text) == "" {
		v.Problem(key, "is required")
		return
	}
	v.length(key, text, most)
}

func (v *Validation) OptionalText(config map[string]any, key string, most int) {
	switch value := config[key].(type) {
	case nil:
	case string:
		v.length(key, value, most)
	default:
		v.Problem(key, "must be a text")
	}
}

func (v *Validation) OnlyKeys(config map[string]any, allowed ...string) {
	for _, key := range slices.Sorted(maps.Keys(config)) {
		if !slices.Contains(allowed, key) {
			v.Problem(key, "is not a known option")
		}
	}
}

func (v *Validation) Values(values any, key string, set *fields.Set) {
	written, ok := values.(map[string]any)
	if !ok {
		v.Problem(key, "must be an object of field keys and values")
		return
	}
	if len(written) == 0 || len(written) > MostFields {
		v.Problem(key, fmt.Sprintf("must have 1 to %d fields", MostFields))
	}
	for _, name := range slices.Sorted(maps.Keys(written)) {
		switch known := set.Find(name); {
		case known == nil:
			v.Problem(key+"."+name, "is not a field of this record type")
		case known.Access != fields.Editable:
			v.Problem(key+"."+name, "cannot be changed by this user")
		}
	}
}

func variant(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func UserSchema() any {
	kind := func(name string) map[string]any { return map[string]any{"const": name} }
	return map[string]any{"oneOf": []any{
		variant(map[string]any{"type": kind("record_owner")}, "type"),
		variant(map[string]any{"type": kind("user"), "user_id": map[string]any{"type": "string", "format": "uuid"}}, "type", "user_id"),
		variant(map[string]any{"type": kind("field"), "field": map[string]any{"type": "string"}}, "type", "field"),
	}}
}

func activeUser(ctx context.Context, id string) (bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return false, err
	}
	scope, err := app.LoadScope(ctx, id)
	return scope != nil, err
}

func (v *Validation) User(ctx context.Context, written any, key string) error {
	if written == nil {
		return nil
	}
	spec, _ := written.(map[string]any)
	switch spec["type"] {
	case "record_owner":
		if v.Fields.Find("owner_id") == nil {
			v.Problem(key, "this record type has no owner")
		}
	case "user":
		id, ok := spec["user_id"].(string)
		switch {
		case !ok:
			v.Problem(key+".user_id", "is required")
		case !strings.Contains(id, "{{"):
			known, err := activeUser(ctx, id)
			if err == nil && !known {
				v.Problem(key+".user_id", "was not found")
			}
			return err
		}
	case "field":
		name, ok := spec["field"].(string)
		known := v.Fields.Find(name)
		switch {
		case !ok:
			v.Problem(key+".field", "is required")
		case known == nil:
			v.Problem(key+".field", "is not a field of this record type")
		case known.Definition.Type != field.User:
			v.Problem(key+".field", "must be a user field")
		}
	default:
		v.Problem(key+".type", "must be record_owner, user or field")
	}
	return nil
}

func (s *Step) User(written any) (string, error) {
	spec, _ := written.(map[string]any)
	switch spec["type"] {
	case "record_owner":
		return textValue(s.Value("owner_id")), nil
	case "user":
		return Text(spec, "user_id"), nil
	case "field":
		name, _ := spec["field"].(string)
		return textValue(s.Value(name)), nil
	}
	return "", fault.New(fault.Validation, "", "the user must be record_owner, user or field")
}

func textValue(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case *string:
		if value != nil {
			return *value
		}
	}
	return ""
}

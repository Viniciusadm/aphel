package records

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
)

const (
	CodeUnsupported = "record_operation_not_supported"
	CodeNotFound    = "record_not_found"

	createdVerb    = "created"
	updatedVerb    = "updated"
	deletedVerb    = "deleted"
	archivedVerb   = "archived"
	unarchivedVerb = "unarchived"
)

type Kind struct {
	Invalid  string
	Together bool
	Stamped  bool
	Missing  func() error
	Denied   func(permission access.Permission) error
	Wording  map[string]string
	Parsers  map[string]Parser
	Kept     []string
	Resolved []string
	Computed []string
	Order    []string
	Beside   *Beside
	Guard    func(scope *access.Scope, permission access.Permission) error
	Search   func(term string) string
	Prepare  func(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (stored record.WriteHook, err error)
	Columns  func(ctx context.Context, draft *record.Draft, custom []change.Field) map[string]any
	Storing  func(ctx context.Context, tx *database.Tx, draft *record.Draft) error
	Removed  record.WriteHook
	Payload  func(verb string, write *record.Write) any
	Announce record.WriteHook
	Moment   func(time.Time) string
	Body     func(entity *record.Entity, content json.RawMessage) (*Input, error)
	Show     Presenter
	Routed   Presenter
}

type Presenter func(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error)

type Parser func(text string) (any, error)

func (k *Kind) parse(known *fields.Resolved, value any) (any, error) {
	parser := k.Parsers[known.Key]
	if parser == nil {
		parsed, err := known.Parse(value)
		return known.JSON(parsed), err
	}
	if field.Empty(value) {
		return nil, nil
	}
	written, ok := value.(string)
	if !ok {
		content, err := payload.Encode(value)
		if err != nil {
			return nil, err
		}
		written = string(content)
	}
	return parser(strings.TrimSpace(written))
}

func (k *Kind) require(scope *access.Scope, permission access.Permission) error {
	if k.Guard != nil {
		return k.Guard(scope, permission)
	}
	return scope.Require(permission)
}

func keeps(entity *record.Entity, key string) bool {
	kind, native := entity.Handler.(*Kind)
	if !native {
		return false
	}
	known := entity.Field(key)
	return known != nil && known.Computed != "" && known.Contributed() || slices.Contains(kind.Kept, key)
}

func kindOf(entity *record.Entity) (*Kind, error) {
	if known, ok := entity.Handler.(*Kind); ok {
		return known, nil
	}
	if entity.Generic {
		return &generic, nil
	}
	return nil, Unsupported(entity, "generic mutations require an entity migration")
}

func Changeable(entity *record.Entity) bool {
	_, err := kindOf(entity)
	return err == nil
}

var generic = Kind{Invalid: "invalid record values", Moment: field.MomentText}

func Unsupported(entity *record.Entity, operation string) error {
	return fault.Newf(fault.Validation, CodeUnsupported, "%s records do not support %s", entity.Type, operation)
}

func (k *Kind) missing() error {
	if k.Missing != nil {
		return k.Missing()
	}
	return Missing()
}

func (k *Kind) denied(entity *record.Entity, permission access.Permission) error {
	if k.Denied != nil {
		return k.Denied(permission)
	}
	return outside(entity)
}

func rootOf(path string) string {
	root, _, _ := strings.Cut(path, ".")
	return root
}

func (k *Kind) sort(problems fault.Problems) {
	if len(k.Order) == 0 {
		slices.SortStableFunc(problems, func(left, right fault.Violation) int { return strings.Compare(rootOf(left.Field), rootOf(right.Field)) })
		return
	}
	rank := func(key string) int {
		if place := slices.Index(k.Order, key); place >= 0 {
			return place
		}
		return len(k.Order)
	}
	slices.SortStableFunc(problems, func(left, right fault.Violation) int { return rank(left.Field) - rank(right.Field) })
}

func (k *Kind) worded(problems fault.Problems) fault.Problems {
	for index, known := range problems {
		if written, found := k.Wording[known.Field+": "+known.Message]; found {
			problems[index].Message = written
		}
	}
	return problems
}

func (k *Kind) payload(verb string, write *record.Write) any {
	if k.Payload != nil {
		if content := k.Payload(verb, write); content != nil {
			return content
		}
	}
	if verb == createdVerb || verb == updatedVerb {
		return ChangesPayload(write.Changes)
	}
	return struct{}{}
}

func (k *Kind) moment(at *time.Time) any {
	switch {
	case at == nil:
		return nil
	case k.Moment != nil:
		return k.Moment(*at)
	}
	return clock.Text(*at)
}

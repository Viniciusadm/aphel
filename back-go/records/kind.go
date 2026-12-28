package records

import (
	"context"
	"encoding/json"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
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
	Invalid string
	Missing func() error
	Denied  func(permission access.Permission) error
	Wording map[string]string
	Prepare func(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (stored record.WriteHook, err error)
	Columns func(ctx context.Context, draft *record.Draft, custom []change.Field) map[string]any
	Storing func(ctx context.Context, tx *database.Tx, draft *record.Draft) error
	Removed record.WriteHook
	Payload func(verb string, write *record.Write) any
	Moment  func(time.Time) string
	Body    func(entity *record.Entity, content json.RawMessage) (*Input, error)
	Show    func(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error)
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

package files

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
)

func ParseRecord(kind, id string) (change.Ref, error) {
	known, valid := clock.ParseID(id)
	if !valid {
		return change.Ref{}, fault.New(fault.Validation, "", "record id must be a UUID")
	}
	if !record.ValidType(kind) {
		return change.Ref{}, fault.New(fault.Validation, "", "record type must be lowercase letters, digits, dots or underscores and start with a letter (max 64)")
	}
	return change.Ref{Type: kind, ID: known}, nil
}

func entityOf(ctx context.Context, kind string) (*record.Entity, error) {
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err == nil && (entity == nil || !enabled) {
		return nil, fault.Newf(fault.Validation, CodeUnsupportedRecord, "records of type %s are not supported", kind)
	}
	return entity, err
}

func CanRead(ctx context.Context, target change.Ref) (bool, error) {
	entity, err := entityOf(ctx, target.Type)
	if err != nil {
		return false, err
	}
	return allowed(ctx, entity, entity.Read, target)
}

func canUpdate(ctx context.Context, target change.Ref) (bool, error) {
	entity, err := entityOf(ctx, target.Type)
	if err != nil {
		return false, err
	}
	return allowed(ctx, entity, entity.Update, target)
}

func allowed(ctx context.Context, entity *record.Entity, permission access.Permission, target change.Ref) (bool, error) {
	if permission == "" {
		return false, nil
	}
	return query.Allows(ctx, entity, permission, target.ID)
}

func requireAccess(ctx context.Context, target change.Ref, check func(context.Context, change.Ref) (bool, error)) error {
	granted, err := check(ctx, target)
	if err == nil && !granted {
		return fault.Newf(fault.Forbidden, access.CodePermissionDenied, "missing permission to access %s records", target.Type)
	}
	return err
}

func RequireReadable(ctx context.Context, target change.Ref) error {
	return requireAccess(ctx, target, CanRead)
}

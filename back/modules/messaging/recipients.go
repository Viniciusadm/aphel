package messaging

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/records"
)

func entityOf(ctx context.Context, kind string) (*record.Entity, error) {
	known, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return known.Require(kind)
}

func fieldsOf(ctx context.Context, kind string) (*fields.Set, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return fields.Visible(ctx, entity)
}

type readerField struct {
	kind   field.Type
	target string
}

func readerFieldOf(set *fields.Set, key string) *readerField {
	known := set.Find(key)
	if known == nil {
		return nil
	}
	switch known.Type {
	case field.User, field.Phone:
		return &readerField{kind: known.Type}
	case field.Record:
		if known.Config.Target != "" {
			return &readerField{field.Record, known.Config.Target}
		}
	}
	return nil
}

func pointsToReader(ctx context.Context, set *fields.Set, path string) (bool, error) {
	first, second, nested := strings.Cut(path, ".")
	found := readerFieldOf(set, first)
	if found == nil || !nested {
		return found != nil, nil
	}
	if found.kind != field.Record {
		return false, nil
	}
	set, err := fieldsOf(ctx, found.target)
	return err == nil && readerFieldOf(set, second) != nil, err
}

func (f *readerField) reader(value string) (recipient, error) {
	switch f.kind {
	case field.User:
		return recipient{userID: value}, nil
	case field.Phone:
		return recipient{phone: value}, nil
	}
	id, valid := clock.ParseID(value)
	if !valid {
		return recipient{}, withoutPhone(noReader)
	}
	return recipient{record: &change.Ref{Type: f.target, ID: id}}, nil
}

func readerInField(ctx context.Context, step *automation.Step, path string) (recipient, error) {
	first, second, nested := strings.Cut(path, ".")
	value, _ := step.Value(first).(string)
	found := readerFieldOf(step.Fields, first)
	if path == "" || value == "" || found == nil {
		return recipient{}, withoutPhone(noReader)
	}
	if !nested {
		return found.reader(value)
	}
	if found.kind != field.Record {
		return recipient{}, withoutPhone(noReader)
	}
	subject, err := records.Accessible(ctx, found.target, value, records.Reading)
	if err != nil {
		return recipient{}, withoutPhone(noReader)
	}
	entity, err := entityOf(ctx, subject.Type)
	if err != nil {
		return recipient{}, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return recipient{}, err
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	if err != nil {
		return recipient{}, err
	}
	data, err := records.Load(ctx, entity, subject.ID)
	if err != nil {
		return recipient{}, err
	}
	written, _ := (&automation.Step{Data: data}).Value(second).(string)
	target := readerFieldOf(set, second)
	if written == "" || target == nil || set.Hides(second) {
		return recipient{}, withoutPhone(noReader)
	}
	return target.reader(written)
}

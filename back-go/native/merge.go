package native

import (
	"context"
	"maps"
	"time"

	"aphel/contracts/merges"
	"aphel/database"
	"aphel/field"
	"aphel/record"
	"aphel/records"
)

type Merge struct {
	Entity             *record.Entity
	Primary, Duplicate *record.Snapshot
	Merged             record.Values
	Now                time.Time
}

type Merging struct {
	Kind       string
	Keys       []string
	Kept       string
	NotFound   func() error
	Name       func(values record.Values) string
	Preparing  func(ctx context.Context, merge *Merge) error
	Applying   func(ctx context.Context, tx *database.Tx, merge *Merge) error
	Persisting func(ctx context.Context, tx *database.Tx, merge *Merge) error
}

type prepared struct {
	*Merging
	merge *Merge
}

func (m *Merging) RecordType() string { return m.Kind }

func (m *Merging) Missing() error { return m.NotFound() }

func (m *Merging) Fields() []string { return m.Keys }

func (m *Merging) Prepare(ctx context.Context, primary, duplicate string, choices map[string]bool) (merges.Prepared, error) {
	entity, err := EntityOf(ctx, m.Kind)
	if err != nil {
		return nil, err
	}
	merge := &Merge{Entity: entity}
	if merge.Primary, err = Changeable(ctx, entity, entity.Update, primary, m.NotFound); err != nil {
		return nil, err
	}
	if merge.Duplicate, err = Changeable(ctx, entity, entity.Delete, duplicate, m.NotFound); err != nil {
		return nil, err
	}
	merge.Merged = maps.Clone(merge.Primary.Values)
	for _, key := range m.Keys {
		mine, theirs := merge.Primary.Values[key], merge.Duplicate.Values[key]
		if merges.UseDuplicate(choices, key, field.Empty(mine), field.Empty(theirs)) {
			merge.Merged[key] = theirs
		}
	}
	if field.Empty(merge.Merged[m.Kept]) {
		merge.Merged[m.Kept] = merge.Primary.Values[m.Kept]
	}
	if m.Preparing != nil {
		err = m.Preparing(ctx, merge)
	}
	return &prepared{m, merge}, err
}

func (m *Merging) Retire(ctx context.Context, tx *database.Tx, duplicate string, _ time.Time) error {
	entity, err := EntityOf(ctx, m.Kind)
	if err != nil {
		return err
	}
	return records.SoftDelete(ctx, tx, entity, duplicate)
}

func (p *prepared) Before() any { return records.Own(p.merge.Entity, p.merge.Primary.Values) }

func (p *prepared) DuplicateName() string { return p.Name(p.merge.Duplicate.Values) }

func (p *prepared) Apply(ctx context.Context, tx *database.Tx, now time.Time) (any, error) {
	p.merge.Now = now
	if p.Applying != nil {
		if err := p.Applying(ctx, tx, p.merge); err != nil {
			return nil, err
		}
	}
	return records.Own(p.merge.Entity, p.merge.Merged), nil
}

func (p *prepared) Persist(ctx context.Context, tx *database.Tx, now time.Time) error {
	p.merge.Now = now
	if len(records.Between(p.merge.Entity, p.merge.Primary.Values, p.merge.Merged)) > 0 {
		if err := records.Replace(ctx, tx, p.merge.Entity, p.merge.Primary, p.merge.Merged); err != nil {
			return err
		}
	}
	if p.Persisting == nil {
		return nil
	}
	return p.Persisting(ctx, tx, p.merge)
}

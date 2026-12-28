package objects

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/objects"
	"aphel/objects/settings"
	"aphel/portable"
	"aphel/record"
)

func relatable(ctx context.Context, custom map[string]bool) (func(string) bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return func(kind string) bool {
		entity, known := app.Entity(kind)
		return known && entity.Has(settings.Relatable) || custom[kind]
	}, nil
}

type sideKeys struct {
	registry *record.Registry
	declared []portable.Field
	stored   []objects.Relationship
	entries  []portable.Relationship
}

func (s *sideKeys) related(own, kind, key string) bool {
	taken := func(otherKey, from, to, inverse string) bool {
		return otherKey != own && (from == kind && otherKey == key || to == kind && inverse == key)
	}
	return slices.ContainsFunc(s.stored, func(other objects.Relationship) bool {
		return taken(other.Key, other.FromType, other.ToType, other.InverseKey)
	}) || slices.ContainsFunc(s.entries, func(other portable.Relationship) bool {
		return taken(other.Key, other.FromType, other.ToType, other.InverseKey)
	})
}

func (s *sideKeys) taken(ctx context.Context, own, kind, key string) (bool, error) {
	definitions, err := fields.Definitions(ctx, kind)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(definitions, func(known field.Definition) bool { return known.Key == key }) ||
		slices.ContainsFunc(s.declared, func(known portable.Field) bool { return known.RecordType == kind && known.Key == key }) ||
		s.related(own, kind, key) {
		return true, nil
	}
	entity := s.registry.Find(kind)
	if entity == nil {
		return false, nil
	}
	relation := entity.Relation(key)
	return entity.Field(key) != nil || relation != nil &&
		!slices.ContainsFunc(relation.Paths, func(path record.Path) bool { return path.Kind == record.Relationship }), nil
}

func (s *sideKeys) collision(ctx context.Context, entry *portable.Relationship) (string, error) {
	for _, side := range [][2]string{{entry.FromType, entry.Key}, {entry.ToType, entry.InverseKey}} {
		taken, err := s.taken(ctx, entry.Key, side[0], side[1])
		if err != nil {
			return "", err
		}
		if taken {
			return side[1] + " is already used by a field or relation of " + side[0], nil
		}
	}
	return "", nil
}

func relationshipSteps(ctx context.Context, whole *configuration.Package, entries []portable.Relationship, stored []objects.Relationship, at time.Time) ([]portable.Step, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := portable.Registry(ctx, whole)
	if err != nil {
		return nil, err
	}
	sides := &sideKeys{registry, portable.Fields(whole), stored, entries}
	var steps []portable.Step
	for index := range entries {
		entry := &entries[index]
		proposed := &objects.Relationship{
			ID: clock.NewID(), Key: entry.Key, InverseKey: entry.InverseKey, FromType: entry.FromType, ToType: entry.ToType,
			Cardinality: objects.Cardinality(entry.Cardinality), FromLabel: strings.TrimSpace(entry.FromLabel), ToLabel: strings.TrimSpace(entry.ToLabel),
			Required: entry.Required, OnDelete: objects.OnDelete(entry.OnDelete), CreatedBy: &scope.UserID,
		}
		if !proposed.Cardinality.Known() || !proposed.OnDelete.Known() {
			continue
		}
		collision, err := sides.collision(ctx, entry)
		if err != nil {
			return nil, err
		}
		steps = append(steps, sides.step(proposed, collision, at))
	}
	return steps, nil
}

func (s *sideKeys) step(proposed *objects.Relationship, collision string, at time.Time) portable.Step {
	item := configuration.NewItem(portable.ObjectsSection, relationshipItem, proposed.Key, proposed.FromType+" → "+proposed.ToType)
	place := slices.IndexFunc(s.stored, func(known objects.Relationship) bool { return known.Key == proposed.Key })
	isNew := place < 0
	var current configuration.Snapshot
	if !isNew {
		current = relationshipSnapshot(&s.stored[place])
	}
	changes := configuration.Diff(current, relationshipSnapshot(proposed))
	if collision != "" {
		return portable.Step{Item: item.Conflicting(changes, "relationship_key_collision", collision, false)}
	}
	if isNew {
		return portable.Step{Item: item.Created(changes), Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			objects.Relationships.Touch(proposed, at, true)
			return objects.Relationships.Insert(ctx, tx, proposed)
		}}
	}
	updated := s.stored[place]
	if updated.InverseKey != proposed.InverseKey || updated.FromType != proposed.FromType || updated.ToType != proposed.ToType || updated.Cardinality != proposed.Cardinality {
		return portable.Step{Item: item.Conflicting(changes, "relationship_incompatible", "the relationship exists with other types, inverse key or cardinality", false)}
	}
	updated.FromLabel, updated.ToLabel, updated.Required, updated.OnDelete = proposed.FromLabel, proposed.ToLabel, proposed.Required, proposed.OnDelete
	return portable.Step{Item: item.Compared(changes), Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		objects.Relationships.Touch(&updated, at, false)
		return objects.Relationships.Update(ctx, tx, &updated)
	}}
}

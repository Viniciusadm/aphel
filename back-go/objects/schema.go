package objects

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/field"
	"aphel/module"
	"aphel/record"
	"aphel/table"
	"aphel/tenant"
)

const versionLifetime = time.Second

var (
	Objects       = table.New[Object]("custom_objects")
	Relationships = table.New[Relationship]("relationship_definitions")
)

type Schema struct {
	Objects       []Object
	Relationships []Relationship

	version int64
	checked time.Time
}

type schemaCache struct {
	sync.Mutex
	current *Schema
}

func (c *schemaCache) usable() bool {
	return c.current != nil && time.Since(c.current.checked) < versionLifetime
}

var schemas = tenant.NewLocal(func() *schemaCache { return &schemaCache{} })

func Changed(ctx context.Context) {
	if cache, err := schemas.In(ctx); err == nil {
		cache.Lock()
		cache.current = nil
		cache.Unlock()
	}
	module.Changed(ctx)
}

func Bump(ctx context.Context, tx *database.Tx) error {
	tx.AfterCommit(Changed)
	_, err := database.Exec(ctx, tx, "UPDATE organization_settings SET custom_schema_version = custom_schema_version + 1 WHERE id = 1")
	return err
}

func SchemaOf(ctx context.Context) (*Schema, error) {
	cache, err := tenant.Hold(ctx, schemas, (*schemaCache).usable)
	if err != nil {
		return nil, err
	}
	defer cache.Unlock()
	if cache.usable() {
		return cache.current, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	version, err := database.First(ctx, db, database.Value[int64], "SELECT custom_schema_version FROM organization_settings WHERE id = 1")
	if err != nil {
		return nil, err
	}
	loaded := &Schema{checked: time.Now()}
	if version != nil {
		loaded.version = *version
	}
	if cache.current != nil && cache.current.version == loaded.version {
		loaded.Objects, loaded.Relationships = cache.current.Objects, cache.current.Relationships
	} else if err := loaded.load(ctx, db); err != nil {
		return nil, err
	}
	cache.current = loaded
	return loaded, nil
}

func (s *Schema) load(ctx context.Context, q database.Querier) (err error) {
	if s.Objects, err = List(ctx, q); err != nil {
		return err
	}
	s.Relationships, err = Relationships.Select(ctx, q, "ORDER BY created_at, id")
	return err
}

func List(ctx context.Context, q database.Querier) ([]Object, error) {
	return Objects.Select(ctx, q, "ORDER BY position, label_plural, id")
}

func (s *Schema) active(matches func(*Object) bool) *Object {
	index := slices.IndexFunc(s.Objects, func(known Object) bool { return known.Active && matches(&known) })
	if index < 0 {
		return nil
	}
	return &s.Objects[index]
}

func (s *Schema) relationship(id string) *Relationship {
	index := slices.IndexFunc(s.Relationships, func(known Relationship) bool { return known.ID == id })
	if index < 0 {
		return nil
	}
	return &s.Relationships[index]
}

func Permissions(ctx context.Context, _ *database.DB) ([]access.Definition, error) {
	schema, err := SchemaOf(ctx)
	if err != nil {
		return nil, err
	}
	known := slices.DeleteFunc(slices.Clone(schema.Objects), func(object Object) bool { return !object.Active })
	slices.SortStableFunc(known, func(left, right Object) int { return compareObjects(&left, &right) })
	var definitions []access.Definition
	for index := range known {
		needs := known[index].Declared.needs()
		for _, action := range Actions {
			definitions = append(definitions, access.Definition{Permission: known[index].Permission(action), RecordScoped: true, Needs: needs})
		}
	}
	return definitions, nil
}

func Register(ctx context.Context, registry *record.Registry) error {
	schema, err := SchemaOf(ctx)
	if err != nil {
		return err
	}
	for index := range schema.Objects {
		object := &schema.Objects[index]
		if !object.Active {
			continue
		}
		entity, err := Entity(object, schema)
		if err == nil {
			err = registry.Register(entity)
		}
		if err != nil {
			slog.WarnContext(ctx, "custom object skipped from the registry", "object", object.Key, "error", err)
		}
	}
	for index := range schema.Relationships {
		schema.Relationships[index].register(ctx, registry)
	}
	return nil
}

func (r *Relationship) register(ctx context.Context, registry *record.Registry) {
	if registry.Find(r.FromType) == nil || registry.Find(r.ToType) == nil {
		return
	}
	for _, end := range r.sides() {
		err := registry.Extend(record.Addition{Type: end.source(), Relations: []record.Relation{{
			Key: end.key(), Labels: field.Label(end.label()), Target: end.target(),
			Paths: []record.Path{{Kind: record.Relationship, Relationship: r.ID, Inverse: end.inverse, Single: end.single()}},
		}}})
		if err != nil {
			slog.WarnContext(ctx, "relationship side skipped from the registry", "relationship", r.Key, "error", err)
		}
	}
}

package fields

import (
	"context"
	"sync"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/field"
	"aphel/record"
	"aphel/tenant"
)

const catalogLifetime = 2 * time.Second

type cached[T any] struct {
	value  T
	loaded time.Time
}

type catalog struct {
	mutex       sync.Mutex
	generation  int
	definitions map[string]cached[[]field.Definition]
	rules       map[string]cached[map[string][]rule]
	changing    bool
	founded     map[string]bool
}

var catalogs = tenant.NewLocal(newCatalog)

func newCatalog() *catalog {
	return &catalog{definitions: map[string]cached[[]field.Definition]{}, rules: map[string]cached[map[string][]rule]{}, founded: map[string]bool{}}
}

func Changed(ctx context.Context) {
	known, err := catalogs.In(ctx)
	if err != nil {
		return
	}
	known.mutex.Lock()
	defer known.mutex.Unlock()
	known.generation++
	clear(known.definitions)
	clear(known.rules)
}

func Changing(tx *database.Tx) {
	database.Attached(tx, catalogs, newCatalog).changing = true
	tx.AfterCommit(Changed)
}

func Founding(tx *database.Tx, kind string) {
	database.Attached(tx, catalogs, newCatalog).founded[kind] = true
}

func Founded(ctx context.Context, kind string) bool {
	tx := database.Inside(ctx)
	return tx != nil && database.Attached(tx, catalogs, newCatalog).founded[kind]
}

func remembered[T any](ctx context.Context, kind string, place func(*catalog) map[string]cached[T], load func(context.Context, database.Querier, string) (T, error)) (none T, err error) {
	known, err := catalogs.In(ctx)
	if err != nil {
		return none, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return none, err
	}
	var own *catalog
	if tx := database.Inside(ctx); tx != nil {
		own = database.Attached(tx, catalogs, newCatalog)
		if own.changing {
			return load(ctx, db, kind)
		}
	}
	known.mutex.Lock()
	found, ok := place(known)[kind]
	generation := known.generation
	known.mutex.Unlock()
	if ok && time.Since(found.loaded) < catalogLifetime {
		return found.value, nil
	}
	if own != nil {
		if found, ok := place(own)[kind]; ok {
			return found.value, nil
		}
		known, generation = own, own.generation
	}
	loaded, err := load(ctx, db, kind)
	if err != nil {
		return none, err
	}
	known.mutex.Lock()
	defer known.mutex.Unlock()
	if known.generation == generation {
		place(known)[kind] = cached[T]{loaded, time.Now()}
	}
	return loaded, nil
}

func Definitions(ctx context.Context, kind string) ([]field.Definition, error) {
	return remembered(ctx, kind, func(known *catalog) map[string]cached[[]field.Definition] { return known.definitions }, loadDefinitions)
}

const definitionColumns = "id, record_type, `key`, label, field_type, is_system, column_name, is_required, is_unique, " +
	"is_searchable, is_personal, is_sensitive, is_active, position, config, module_key, updated_at"

func scanDefinition(row database.Row) (found field.Definition, err error) {
	var config []byte
	var kind string
	if err := row.Scan(&found.ID, &found.RecordType, &found.Key, &found.Label, &kind, &found.System, &found.ColumnName,
		&found.Required, &found.Unique, &found.Searchable, &found.Personal, &found.Sensitive, &found.Active, &found.Position,
		&config, &found.Module, &found.UpdatedAt); err != nil {
		return found, err
	}
	found.Config, err = field.ReadConfig(config)
	found.Type = field.Type(kind)
	if kind == field.Formula {
		found.Type = found.Config.Result
	}
	return found, err
}

func loadDefinitions(ctx context.Context, q database.Querier, kind string) ([]field.Definition, error) {
	return selectDefinitions(ctx, q, " WHERE record_type = ?", " WHERE f.record_type = ?", kind)
}

func selectDefinitions(ctx context.Context, q database.Querier, where, whereOptions string, arguments ...any) ([]field.Definition, error) {
	found, err := database.All(ctx, q, scanDefinition,
		"SELECT "+definitionColumns+" FROM field_definitions"+where+" ORDER BY position, created_at, id", arguments...)
	if err != nil || len(found) == 0 {
		return found, err
	}
	places := make(map[string]*field.Definition, len(found))
	for index := range found {
		places[found[index].ID] = &found[index]
	}
	_, err = database.All(ctx, q, func(row database.Row) (option field.Option, err error) {
		var owner string
		err = row.Scan(&option.ID, &owner, &option.Value, &option.Label, &option.Color, &option.Position, &option.Active)
		if place := places[owner]; place != nil {
			place.Options = append(place.Options, option)
		}
		return option, err
	}, "SELECT o.id, o.field_id, o.value, o.label, o.color, o.position, o.is_active FROM field_options o "+
		"JOIN field_definitions f ON f.id = o.field_id"+whereOptions+" ORDER BY o.position, o.created_at, o.id", arguments...)
	return found, err
}

func CustomDefinitions(ctx context.Context) (map[string][]field.Definition, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := selectDefinitions(ctx, db, " WHERE NOT is_system", " WHERE NOT f.is_system")
	byType := map[string][]field.Definition{}
	for _, known := range found {
		byType[known.RecordType] = append(byType[known.RecordType], known)
	}
	return byType, err
}

type Resolved struct {
	*field.Definition
	Labels field.Labels
	System *record.Field
	Access Access
}

func (r *Resolved) Filterable() bool { return r.System == nil || !r.System.Unfilterable }

func (r *Resolved) Sortable() bool {
	if r.System != nil {
		return r.System.Sortable()
	}
	return r.Type.Sortable()
}

type Set struct {
	Entity *record.Entity
	Fields []Resolved
}

func All(ctx context.Context, entity *record.Entity) (*Set, error) {
	definitions, err := Definitions(ctx, entity.Type)
	return newSet(entity, definitions), err
}

func Current(ctx context.Context, q database.Querier, entity *record.Entity) (*Set, error) {
	definitions, err := loadDefinitions(ctx, q, entity.Type)
	return newSet(entity, definitions), err
}

func Fresh(ctx context.Context, kind string) ([]field.Definition, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return loadDefinitions(ctx, db, kind)
}

func SetOf(entity *record.Entity, definitions []field.Definition) *Set {
	return newSet(entity, definitions)
}

func newSet(entity *record.Entity, definitions []field.Definition) *Set {
	set := &Set{Entity: entity, Fields: make([]Resolved, 0, len(definitions))}
	for index := range definitions {
		if resolved, ok := resolve(entity, &definitions[index]); ok {
			set.Fields = append(set.Fields, resolved)
		}
	}
	return set
}

func Visible(ctx context.Context, entity *record.Entity) (*Set, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return VisibleTo(ctx, scope, entity)
}

func VisibleTo(ctx context.Context, scope *access.Scope, entity *record.Entity) (*Set, error) {
	policy, err := PolicyFor(ctx, scope, entity)
	if err != nil {
		return nil, err
	}
	set, err := All(ctx, entity)
	if err != nil {
		return nil, err
	}
	for index := range set.Fields {
		set.Fields[index].Access = policy.For(ctx, &set.Fields[index])
	}
	return set, nil
}

func resolve(entity *record.Entity, known *field.Definition) (Resolved, bool) {
	if !known.System {
		resolved := Resolved{Definition: known, Labels: field.Label(known.Label), Access: Editable}
		if known.IsFormula() {
			resolved.Access = ReadOnly
		}
		if spec := entity.Specified(known.Key); spec != nil && spec.Labels.Text() == known.Label {
			resolved.Labels = spec.Labels
		}
		return resolved, true
	}
	system := entity.Field(known.Key)
	if system == nil {
		return Resolved{}, false
	}
	own := *known
	column := system.StoredIn()
	own.Type, own.ColumnName, own.Required, own.Active = system.Type, &column, system.Required, !system.Unavailable
	resolved := Resolved{Definition: &own, Labels: field.Label(own.Label), System: system, Access: Editable}
	if system.Labels.Text() == own.Label || system.Labels.Holds(own.Label) {
		own.Label, resolved.Labels = system.Labels.Text(), system.Labels
	}
	if system.Computed != "" || system.ReadOnly {
		resolved.Access = ReadOnly
	}
	return resolved, true
}

func (s *Set) Find(key string) *Resolved {
	for index := range s.Fields {
		if s.Fields[index].Key == key {
			return &s.Fields[index]
		}
	}
	return nil
}

func (s *Set) Active(key string) *Resolved {
	if found := s.Find(key); found != nil && found.Usable() {
		return found
	}
	return nil
}

func (r *Resolved) Usable() bool { return r.Definition.Active && r.Access != Hidden }

func (r *Resolved) Custom() bool { return r.System == nil }

func (s *Set) Hides(key string) bool {
	found := s.Find(key)
	return found != nil && found.Definition.Active && found.Access == Hidden
}

func (s *Set) CustomFields() []*Resolved {
	var custom []*Resolved
	for index := range s.Fields {
		if known := &s.Fields[index]; known.Custom() && known.Usable() {
			custom = append(custom, known)
		}
	}
	return custom
}

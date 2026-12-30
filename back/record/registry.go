package record

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/field"
)

const CodeUnknownType = "record_type_not_found"

type Registry struct {
	types []*Entity
	known map[string]*Entity
}

type Addition struct {
	Type      string
	Trait     string
	Derive    func(*Entity) ([]Field, error)
	Module    string
	SideTable *Extension
	Fields    []Field
	Relations []Relation
	Items     []ItemTable
	Parent    string
	Members   *Members
	Managed   []field.Spec
	Handler   any
}

func NewRegistry(entities ...*Entity) (*Registry, error) {
	registry := &Registry{known: map[string]*Entity{}}
	for _, entity := range entities {
		if err := registry.Register(entity); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *Registry) Register(declared *Entity) error {
	entity := declared.own()
	if r.known[entity.Type] != nil || r.known[entity.Name()] != nil {
		return fmt.Errorf("record type %s is already registered", entity.Type)
	}
	if err := entity.check(); err != nil {
		return err
	}
	r.known[entity.Type], r.known[entity.Name()] = entity, entity
	at, _ := slices.BinarySearchFunc(r.types, entity.Type, func(known *Entity, kind string) int { return cmp.Compare(known.Type, kind) })
	r.types = slices.Insert(r.types, at, entity)
	return nil
}

func (e *Entity) own() *Entity {
	copied := *e
	copied.Fields, copied.Items, copied.Contracted = slices.Clone(e.Fields), slices.Clone(e.Items), slices.Clone(e.Contracted)
	copied.Storage = cmp.Or(e.Storage, Native)
	copied.Relations = slices.Clip(e.Relations)
	return &copied
}

func (r *Registry) Including(entities ...*Entity) *Registry {
	extended := &Registry{types: slices.Clone(r.types), known: maps.Clone(r.known)}
	for _, entity := range entities {
		if err := extended.Register(entity); err == nil {
			extended.known[entity.Type].reaches = r.reaches()
		}
	}
	return extended
}

func (r *Registry) reaches() []TeamReach {
	if len(r.types) == 0 {
		return nil
	}
	return r.types[0].reaches
}

func (r *Registry) All() []*Entity { return r.types }

func (r *Registry) Find(kind string) *Entity { return r.known[kind] }

func (r *Registry) Require(kind string) (*Entity, error) {
	if entity := r.known[kind]; entity != nil {
		return entity, nil
	}
	return nil, fault.Newf(fault.NotFound, CodeUnknownType, "record type %q is not registered", kind)
}

func (r *Registry) With(trait string) []*Entity {
	return slices.DeleteFunc(slices.Clone(r.types), func(entity *Entity) bool { return !entity.Has(trait) })
}

func (r *Registry) Seen(enabled func(module string) bool, reaches []TeamReach) *Registry {
	seen := &Registry{types: make([]*Entity, len(r.types)), known: make(map[string]*Entity, len(r.known))}
	for index, entity := range r.types {
		view := entity.seen(enabled)
		view.reaches = reaches
		seen.types[index] = view
		seen.known[view.Type], seen.known[view.Name()] = view, view
	}
	return seen
}

func (e *Entity) seen(enabled func(string) bool) *Entity {
	hidden := func(module string) bool { return module != "" && !enabled(module) }
	view := e.own()
	for index := range view.Fields {
		view.Fields[index].Unavailable = hidden(view.Fields[index].Module)
	}
	for index := range view.Items {
		view.Items[index].Unavailable = hidden(view.Items[index].Module)
	}
	if e.Hierarchy != nil {
		view.Hierarchy = &Hierarchy{e.Hierarchy.ParentColumn, e.Hierarchy.Module, hidden(e.Hierarchy.Module)}
	}
	return view
}

func (r *Registry) extendEach(addition Addition) error {
	for _, entity := range r.With(addition.Trait) {
		derived, err := addition.Derive(entity)
		if err == nil {
			err = r.Extend(Addition{Type: entity.Type, Module: addition.Module, Fields: derived})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) Extend(addition Addition) error {
	if addition.Derive != nil {
		return r.extendEach(addition)
	}
	entity := r.known[addition.Type]
	if entity == nil {
		return fmt.Errorf("module %s extends the unknown record type %s", addition.Module, addition.Type)
	}
	if addition.SideTable != nil && !strings.HasPrefix(addition.SideTable.Table, addition.Module+"_") {
		return fmt.Errorf("module %s: extension table %s must belong to the extender", addition.Module, addition.SideTable.Table)
	}
	for _, added := range addition.Fields {
		added.Module = addition.Module
		if added.Computed == "" {
			added.Extension = addition.SideTable
		}
		entity.Fields = append(entity.Fields, added)
	}
	for _, added := range addition.Items {
		added.Module = addition.Module
		entity.Items = append(entity.Items, added)
	}
	for _, spec := range addition.Managed {
		if entity.Field(spec.Key) != nil || entity.Specified(spec.Key) != nil {
			return fmt.Errorf("module %s manages the field %s of %s, which already exists", addition.Module, spec.Key, entity.Type)
		}
		spec.Module = addition.Module
		entity.Contracted = append(entity.Contracted, spec)
	}
	entity.Relations = append(entity.Relations, addition.Relations...)
	if addition.Parent != "" {
		entity.Hierarchy = &Hierarchy{ParentColumn: addition.Parent, Module: addition.Module}
	}
	entity.Members = cmp.Or(addition.Members, entity.Members)
	if addition.Handler != nil {
		entity.Handler = addition.Handler
	}
	return entity.check()
}

func (e *Entity) Specified(key string) *field.Spec {
	return find(e.Contracted, func(spec *field.Spec) bool { return spec.Key == key })
}

func (r *Registry) CheckRelations() error {
	for _, entity := range r.types {
		for _, reference := range entity.References {
			if reference.Trait == "" && r.known[reference.Target] == nil {
				return fmt.Errorf("entity %s references unknown entity %s", entity.Name(), reference.Target)
			}
		}
		for _, relation := range entity.Relations {
			if r.known[relation.Target] == nil {
				return fmt.Errorf("record type %s: relation %s targets unknown record type %s", entity.Type, relation.Key, relation.Target)
			}
		}
	}
	return nil
}

package record

import (
	"cmp"
	"encoding/json"

	"aphel/field"
)

const CustomPrefix = "custom."

type PathKind int

const (
	BelongsTo PathKind = iota
	HasMany
	Polymorphic
	PolymorphicMany
	Linked
	Relationship
)

type Path struct {
	Kind         PathKind
	Table        string
	TypeColumn   string
	IDColumn     string
	TargetType   string
	TargetID     string
	Relationship string
	Inverse      bool
	Single       bool
}

type Relation struct {
	Key    string
	Labels field.Labels
	Target string
	Paths  []Path
	Module string
}

func One(key string, labels field.Labels, target, column string) Relation {
	return Relation{Key: key, Labels: labels, Target: target, Paths: []Path{{Kind: BelongsTo, IDColumn: column}}}
}

func Many(key string, labels field.Labels, target, column string) Relation {
	return Relation{Key: key, Labels: labels, Target: target, Paths: []Path{{Kind: HasMany, IDColumn: column}}}
}

func (r *Relation) Join() *Path {
	if len(r.Paths) != 1 {
		return nil
	}
	path := &r.Paths[0]
	if path.Kind == BelongsTo || path.Kind == Relationship && path.Single {
		return path
	}
	return nil
}

func (r *Relation) Link() *Path {
	return find(r.Paths, func(path *Path) bool { return path.Kind == Relationship })
}

func (p *Path) LinkColumns() (source, target string) {
	if p.Inverse {
		return "to_id", "from_id"
	}
	return "from_id", "to_id"
}

type OnDelete string

const (
	Restrict OnDelete = "restrict"
	Clear    OnDelete = "clear"
	Cascade  OnDelete = "cascade"
)

type Reference struct {
	Field     string
	Target    string
	Trait     string
	TypeField string
	OnDelete  OnDelete
}

func (r *Reference) Reaches(registry *Registry, target *Entity) bool {
	if r.Trait != "" {
		return target.Has(r.Trait)
	}
	named := registry.Find(r.Target)
	return named != nil && named.Type == target.Type
}

type ItemTable struct {
	Key          string
	Labels       field.Labels
	Table        string
	ParentColumn string
	Columns      []ItemColumn
	Partition    *Partition
	Module       string
	Unavailable  bool
}

type ItemColumn struct {
	Column string
	Labels field.Labels
}

type writtenReference struct {
	Field  string `json:"field"`
	Target struct {
		Kind      string `json:"kind"`
		Entity    string `json:"entity,omitempty"`
		Trait     string `json:"trait_key,omitempty"`
		TypeField string `json:"type_field,omitempty"`
	} `json:"target"`
	OnDelete OnDelete `json:"on_delete"`
}

func (r Reference) MarshalJSON() ([]byte, error) {
	written := writtenReference{Field: r.Field, OnDelete: cmp.Or(r.OnDelete, Restrict)}
	written.Target.Kind, written.Target.Entity = "entity", r.Target
	if r.Trait != "" {
		written.Target.Kind, written.Target.Trait, written.Target.TypeField = "trait", r.Trait, r.TypeField
	}
	return json.Marshal(written)
}

func (r *Reference) UnmarshalJSON(content []byte) error {
	var written writtenReference
	if err := json.Unmarshal(content, &written); err != nil {
		return err
	}
	*r = Reference{written.Field, written.Target.Entity, written.Target.Trait, written.Target.TypeField, cmp.Or(written.OnDelete, Restrict)}
	return nil
}

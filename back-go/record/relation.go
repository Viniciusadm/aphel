package record

import "aphel/field"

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

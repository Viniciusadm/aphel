package objects

import (
	"aphel/record"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/field"
)

const (
	Prefix          = record.CustomPrefix
	RecordsTable    = "custom_records"
	DefaultTitleKey = "name"

	longestKey   = 40
	longestTitle = 255
)

var Actions = []string{"read", "create", "update", "delete", "export", "archive"}

type Object struct {
	ID          string       `db:"id,key"`
	Key         string       `db:"key,fixed,audit"`
	Singular    string       `db:"label_singular,audit"`
	Plural      string       `db:"label_plural,audit"`
	Description *string      `db:"description,audit"`
	Icon        *string      `db:"icon,audit"`
	Color       *string      `db:"color,audit"`
	TitleKey    string       `db:"title_field_key,audit"`
	Owned       bool         `db:"owner_enabled,audit"`
	Active      bool         `db:"is_active,audit"`
	Position    int          `db:"position,fixed"`
	Module      *string      `db:"module_key,fixed"`
	Declared    *Declaration `db:"entity_definition"`
	Internal    bool         `db:"is_internal,fixed"`
	CreatedBy   *string      `db:"created_by,fixed"`
	CreatedAt   clock.Moment `db:"created_at"`
	UpdatedAt   clock.Moment `db:"updated_at"`
}

type Declaration map[string]any

func ValidKey(key string) bool {
	return field.Identifier(key, longestKey) && !strings.ContainsAny(key, "0123456789")
}

func (o *Object) RecordType() string {
	if o.Module == nil {
		return Prefix + o.Key
	}
	return *o.Module + "." + strings.TrimPrefix(o.Key, *o.Module+"_")
}

func (o *Object) Permission(action string) access.Permission {
	return access.Permission(o.RecordType() + "." + action)
}

func (d *Declaration) member(name string) any {
	if d == nil {
		return nil
	}
	return (*d)[name]
}

func (d *Declaration) Traits() map[string]any {
	traits, _ := d.member("traits").(map[string]any)
	return traits
}

func (d *Declaration) texts(name string) []string {
	listed, _ := d.member(name).([]any)
	var found []string
	for _, item := range listed {
		if text, ok := item.(string); ok {
			found = append(found, text)
		}
	}
	return found
}

func (d *Declaration) needs() []access.Permission {
	var needs []access.Permission
	for _, name := range d.texts("needs") {
		if needed := access.Permission(name); needed.Valid() {
			needs = append(needs, needed)
		}
	}
	return needs
}

type Cardinality string

const (
	OneToOne   Cardinality = "one_to_one"
	OneToMany  Cardinality = "one_to_many"
	ManyToMany Cardinality = "many_to_many"
)

func (c Cardinality) Known() bool {
	return slices.Contains([]Cardinality{OneToOne, OneToMany, ManyToMany}, c)
}

type OnDelete string

const (
	Restrict OnDelete = "restrict"
	Unlink   OnDelete = "unlink"
)

func (o OnDelete) Known() bool { return o == Restrict || o == Unlink }

type Relationship struct {
	ID          string       `db:"id,key"`
	Key         string       `db:"key,fixed,audit"`
	InverseKey  string       `db:"inverse_key,fixed,audit"`
	FromType    string       `db:"from_type,fixed,audit"`
	ToType      string       `db:"to_type,fixed,audit"`
	Cardinality Cardinality  `db:"cardinality,fixed,audit"`
	FromLabel   string       `db:"from_label,audit"`
	ToLabel     string       `db:"to_label,audit"`
	Required    bool         `db:"is_required,audit=required"`
	OnDelete    OnDelete     `db:"on_delete,audit"`
	CreatedBy   *string      `db:"created_by,fixed"`
	CreatedAt   clock.Moment `db:"created_at"`
	UpdatedAt   clock.Moment `db:"updated_at"`
}

type side struct {
	*Relationship
	inverse bool
}

func (r *Relationship) sides() []side { return []side{{r, false}, {r, true}} }

func (r *Relationship) Touches(kind string) bool { return r.FromType == kind || r.ToType == kind }

func (s side) source() string {
	if s.inverse {
		return s.ToType
	}
	return s.FromType
}

func (s side) target() string {
	if s.inverse {
		return s.FromType
	}
	return s.ToType
}

func (s side) key() string {
	if s.inverse {
		return s.InverseKey
	}
	return s.Key
}

func (s side) label() string {
	if s.inverse {
		return s.ToLabel
	}
	return s.FromLabel
}

func (s side) name() string {
	if s.inverse {
		return "to"
	}
	return "from"
}

func (s side) single() bool {
	if s.inverse {
		return s.Cardinality != ManyToMany
	}
	return s.Cardinality == OneToOne
}

func (s side) ends(source, target string) (from, to string) {
	if s.inverse {
		return target, source
	}
	return source, target
}

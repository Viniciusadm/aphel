package record

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/field"
)

type Storage string

const (
	Native  Storage = "table"
	Managed Storage = "managed"
	Dynamic Storage = "dynamic"
)

const (
	Global             = "records.global"
	TeamAccess         = "records.team_access"
	OwnerAssignedLater = "records.owner_assigned_later"
	WebPath            = "ui.web_path"
	PluralLabels       = "ui.plural_labels"
	SingularLabels     = "ui.singular_labels"
	PrimaryType        = "ui.primary_type"
)

type Traits map[string]any

func Flags(names ...string) Traits {
	traits := make(Traits, len(names))
	for _, name := range names {
		traits[name] = nil
	}
	return traits
}

func (t Traits) With(more Traits) Traits {
	joined := maps.Clone(t)
	maps.Copy(joined, more)
	return joined
}

type Entity struct {
	Type    string
	Key     string
	Event   string
	Table   string
	Storage Storage
	Module  string
	Grants  func(access.Permission) bool

	OwnerColumn    string
	TeamColumn     string
	DeletedColumn  string
	ArchivedColumn string
	Partition      *Partition
	Members        *Members
	Hierarchy      *Hierarchy

	Read, Create, Update, Delete access.Permission

	Fields     []Field
	Relations  []Relation
	Items      []ItemTable
	References []Reference
	Indexes    []Index
	Contracted []field.Spec

	Title        string
	Traits       Traits
	Bulk         []string
	Aliases      []Alias
	Related      []Related
	FreeText     []string
	Locked       []string
	RestoreOrder int

	Generic bool
	Custom  *CustomLabels
	Handler any

	reaches []TeamReach
}

type Partition struct {
	Column string
	Value  string
}

type Members struct {
	Table        string
	RecordColumn string
	UserColumn   string
	RecordKey    string
}

type Hierarchy struct {
	ParentColumn string
	Module       string
	Unavailable  bool
}

type CustomLabels struct {
	Singular string
	Plural   string
	Icon     *string
	Color    *string
}

type Index struct {
	Key    string   `json:"key"`
	Fields []string `json:"fields"`
	Unique bool     `json:"unique"`
}

type Normalization int

const (
	Exact Normalization = iota
	Lowercase
	Domain
)

type Alias struct {
	Column string
	As     Normalization
}

type Related struct {
	Column string
	Type   string
}

const (
	RestoredFirst       = -1
	defaultRestoreOrder = 6
)

func (e *Entity) Name() string { return cmp.Or(e.Key, e.Type) }

func (e *Entity) Events(verb string) string { return cmp.Or(e.Event, e.Type) + "." + verb }

func (e *Entity) Restores() int { return max(0, cmp.Or(e.RestoreOrder, defaultRestoreOrder)) }

func (e *Entity) Has(trait string) bool {
	_, found := e.Traits[trait]
	return found
}

func TraitOf[T any](entity *Entity, name string) (found T, declared bool, err error) {
	switch value := entity.Traits[name].(type) {
	case nil:
		return found, false, nil
	case T:
		return value, true, nil
	default:
		written, err := json.Marshal(value)
		if err == nil {
			err = json.Unmarshal(written, &found)
		}
		return found, err == nil, err
	}
}

func (e *Entity) Ref(id string) change.Ref { return change.Ref{Type: e.Type, ID: id} }

func (e *Entity) Field(key string) *Field {
	return find(e.Fields, func(known *Field) bool { return known.Key == key })
}

func (e *Entity) Relation(key string) *Relation {
	return find(e.Relations, func(known *Relation) bool { return known.Key == key })
}

func (e *Entity) OwnerKey() string {
	owner := find(e.Fields, func(known *Field) bool { return known.StoredIn() == e.OwnerColumn && known.Extension == nil })
	if owner == nil {
		return e.OwnerColumn
	}
	return owner.Key
}

func find[T any](known []T, matches func(*T) bool) *T {
	for index := range known {
		if matches(&known[index]) {
			return &known[index]
		}
	}
	return nil
}

func (e *Entity) Action(action string) access.Permission {
	resource, readable := strings.CutSuffix(string(e.Read), ".read")
	if !readable {
		return ""
	}
	permission := access.Permission(resource + "." + action)
	if e.Custom == nil && e.Grants != nil && !e.Grants(permission) {
		return ""
	}
	return permission
}

func (e *Entity) IsLocked(key string) bool {
	return slices.Contains([]string{"owner_id", "created_at", "updated_at"}, key) || slices.Contains(e.Locked, key)
}

func (e *Entity) Grouped() bool { return e.Hierarchy != nil && !e.Hierarchy.Unavailable }

func (e *Entity) labels(trait string) field.Labels {
	labels, _ := e.Traits[trait].(field.Labels)
	return labels
}

func (e *Entity) Plural(locale string) string {
	if e.Custom != nil {
		return e.Custom.Plural
	}
	return cmp.Or(e.labels(PluralLabels).In(locale), e.Type)
}

func (e *Entity) Singular(locale string) string {
	if e.Custom != nil {
		return e.Custom.Singular
	}
	return cmp.Or(e.labels(SingularLabels).In(locale), e.Plural(locale))
}

func (e *Entity) PluralLabels() field.Labels {
	if e.Custom != nil && e.labels(PluralLabels) == nil {
		return field.Label(e.Custom.Plural)
	}
	if labels := e.labels(PluralLabels); labels != nil {
		return labels
	}
	return field.Label(e.Type)
}

func (e *Entity) SingularLabels() field.Labels {
	if e.Custom != nil {
		return field.Label(e.Custom.Singular)
	}
	return e.labels(SingularLabels)
}

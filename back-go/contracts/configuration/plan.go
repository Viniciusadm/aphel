package configuration

import (
	"reflect"
	"slices"

	"aphel/payload"
)

type Action string

const (
	Create       Action = "create"
	Update       Action = "update"
	SkipConflict Action = "skip_conflict"
	Unchanged    Action = "unchanged"
)

type Change struct {
	Property string `json:"property"`
	Current  any    `json:"current"`
	Proposed any    `json:"proposed"`
}

type Conflict struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Resolvable bool   `json:"resolvable"`
}

type Item struct {
	ID       string    `json:"id"`
	Section  string    `json:"section"`
	Kind     string    `json:"kind"`
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Action   Action    `json:"action"`
	Changes  []Change  `json:"changes"`
	Conflict *Conflict `json:"conflict"`
}

func NewItem(section, kind, key, label string) Item {
	return Item{ID: section + ":" + kind + ":" + key, Section: section, Kind: kind, Key: key, Label: label, Action: Create, Changes: []Change{}}
}

func (i Item) with(action Action, changes []Change) Item {
	i.Action, i.Changes = action, append([]Change{}, changes...)
	return i
}

func (i Item) Created(changes []Change) Item { return i.with(Create, changes) }

func (i Item) Compared(changes []Change) Item {
	if len(changes) == 0 {
		return i.with(Unchanged, nil)
	}
	return i.with(Update, changes)
}

func (i Item) Conflicting(changes []Change, code, message string, resolvable bool) Item {
	i = i.with(SkipConflict, changes)
	i.Conflict = &Conflict{code, message, resolvable}
	return i
}

func (i *Item) Resolvable() bool {
	return i.Action == SkipConflict && i.Conflict != nil && i.Conflict.Resolvable
}

func ItemsOf[P any](plans []P, item func(plan *P) Item) []Item {
	items := make([]Item, len(plans))
	for index := range plans {
		items[index] = item(&plans[index])
	}
	return items
}

type Property struct {
	Name  string
	Value any
}

type Snapshot []Property

func (s Snapshot) value(name string) any {
	for _, property := range s {
		if property.Name == name {
			return property.Value
		}
	}
	return nil
}

func (s Snapshot) New() []Change {
	changes := make([]Change, len(s))
	for index, property := range s {
		changes[index] = Change{property.Name, nil, plain(property.Value)}
	}
	return changes
}

func Diff(current, proposed Snapshot) []Change {
	var changes []Change
	for _, property := range proposed {
		before, after := plain(current.value(property.Name)), plain(property.Value)
		if !reflect.DeepEqual(before, after) {
			changes = append(changes, Change{property.Name, before, after})
		}
	}
	return changes
}

type Decision string

const (
	ApplyConflict Decision = "apply"
	Skip          Decision = "skip"
)

func (Decision) Choices() []string { return []string{"apply", "skip"} }

type Decisions map[string]Decision

func (d Decisions) Executes(item *Item) bool {
	switch item.Action {
	case Create, Update:
		return true
	case SkipConflict:
		return item.Resolvable() && d[item.ID] == ApplyConflict
	}
	return false
}

type Summary struct {
	Create       int `json:"create"`
	Update       int `json:"update"`
	SkipConflict int `json:"skip_conflict"`
	Unchanged    int `json:"unchanged"`
}

func Summarize(items []Item) (summary Summary) {
	for _, item := range items {
		switch item.Action {
		case Create:
			summary.Create++
		case Update:
			summary.Update++
		case SkipConflict:
			summary.SkipConflict++
		case Unchanged:
			summary.Unchanged++
		}
	}
	return summary
}

func (d Decisions) Outcome(items []Item) (applied []Item, summary Summary) {
	for index := range items {
		item := &items[index]
		executes := d.Executes(item)
		if executes {
			applied = append(applied, *item)
		}
		switch {
		case item.Action == Unchanged:
			summary.Unchanged++
		case !executes:
			summary.SkipConflict++
		case item.Action == Create:
			summary.Create++
		default:
			summary.Update++
		}
	}
	return applied, summary
}

type Plan struct {
	Valid           bool      `json:"valid"`
	Package         *Metadata `json:"package"`
	TemplateKey     *string   `json:"template_key"`
	Sections        []string  `json:"sections"`
	SkippedSections []string  `json:"skipped_sections"`
	SkippedFields   []string  `json:"skipped_fields"`
	Issues          []Issue   `json:"issues"`
	Items           []Item    `json:"items"`
	Fingerprint     string    `json:"fingerprint"`
	Summary         Summary   `json:"summary"`
}

type UnavailableFields map[string]bool

func FieldReference(recordType, key string) string { return recordType + "." + key }

func (u UnavailableFields) Holds(recordType, key string) bool {
	return u[FieldReference(recordType, key)]
}

func (u UnavailableFields) ReferencedIn(recordType string, value any) string {
	if len(u) == 0 {
		return ""
	}
	switch written := value.(type) {
	case map[string]any:
		names := make([]string, 0, len(written))
		for name := range written {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if key, ok := written[name].(string); ok && name == "field" && u.Holds(recordType, key) {
				return key
			}
			if found := u.ReferencedIn(recordType, written[name]); found != "" {
				return found
			}
		}
	case []any:
		for _, item := range written {
			if found := u.ReferencedIn(recordType, item); found != "" {
				return found
			}
		}
	}
	return ""
}

func plain(value any) any {
	switch value.(type) {
	case nil, string, bool, int64, float64:
		return value
	}
	var converted any
	if payload.Convert(value, &converted) != nil {
		return value
	}
	return converted
}

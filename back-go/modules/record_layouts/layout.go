package record_layouts

import (
	"iter"

	"aphel/fields"
	"aphel/payload"
	"aphel/query"
)

type Context string

const (
	creating Context = "create"
	editing  Context = "edit"
	viewing  Context = "view"
)

func (Context) Choices() []string {
	return []string{string(creating), string(editing), string(viewing)}
}

type FormLayout struct {
	_    payload.Strict
	Tabs []Tab `json:"tabs"`
}

type Tab struct {
	_        payload.Strict
	ID       string    `json:"id"`
	Label    string    `json:"label,default"`
	Sections []Section `json:"sections"`
}

type Section struct {
	_       payload.Strict
	ID      string   `json:"id"`
	Label   string   `json:"label,default"`
	Columns []Column `json:"columns"`
}

type Column struct {
	_      payload.Strict
	Fields []Field `json:"fields,default"`
}

type Field struct {
	_        payload.Strict
	Key      string        `json:"key"`
	Visible  *query.Filter `json:"visible_when,omitempty"`
	Required *query.Filter `json:"required_when,omitempty"`
}

func (l *FormLayout) columns() iter.Seq[*Column] {
	return func(yield func(*Column) bool) {
		for _, tab := range l.Tabs {
			for _, section := range tab.Sections {
				for index := range section.Columns {
					if !yield(&section.Columns[index]) {
						return
					}
				}
			}
		}
	}
}

func (l *FormLayout) fields() iter.Seq[*Field] {
	return func(yield func(*Field) bool) {
		for column := range l.columns() {
			for index := range column.Fields {
				if !yield(&column.Fields[index]) {
					return
				}
			}
		}
	}
}

func (l *FormLayout) normalized() {
	for column := range l.columns() {
		if column.Fields == nil {
			column.Fields = []Field{}
		}
	}
}

func (l *FormLayout) complete(set *fields.Set) {
	if len(l.Tabs) == 0 || len(l.Tabs[0].Sections) == 0 || len(l.Tabs[0].Sections[0].Columns) == 0 {
		return
	}
	placed := map[string]bool{}
	for field := range l.fields() {
		placed[field.Key] = true
	}
	first := &l.Tabs[0].Sections[0].Columns[0]
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Definition.Active && known.Definition.Required && !placed[known.Key] {
			first.Fields = append(first.Fields, Field{Key: known.Key})
		}
	}
}

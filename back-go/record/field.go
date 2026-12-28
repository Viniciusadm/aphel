package record

import (
	"cmp"
	"strings"

	"aphel/database"
	"aphel/field"
)

type Field struct {
	Key           string
	Labels        field.Labels
	Type          field.Type
	Column        string
	Config        field.Config
	Options       []field.Choice
	Extension     *Extension
	Computed      string
	Module        string
	Unavailable   bool
	ReadOnly      bool
	Required      bool
	Searchable    bool
	Personal      bool
	Sensitive     bool
	Unfilterable  bool
	Unsortable    bool
	OwnerManaged  bool
	Writers       []string
	TranslationOf string
}

type Extension struct {
	Table        string
	RecordColumn string
}

const computedRecord = "{record}"

func DaysSince(column string) string {
	return "TIMESTAMPDIFF(DAY, " + computedRecord + "." + database.Quote(column) + ", UTC_TIMESTAMP(6))"
}

func (f *Field) StoredIn() string { return cmp.Or(f.Column, f.Key) }

func (f *Field) Sortable() bool { return !f.Unsortable && f.Type.Sortable() }

func (f *Field) Writable() bool { return !f.ReadOnly && f.Computed == "" && !f.Unavailable }

func (f *Field) Contributed() bool { return f.Module != "" }

func (f *Field) Expression(alias string) string {
	if f.Extension != nil {
		return "(SELECT e." + database.Quote(f.StoredIn()) + " FROM " + database.Quote(f.Extension.Table) +
			" e WHERE e." + database.Quote(f.Extension.RecordColumn) + " = " + alias + ".id)"
	}
	if f.Computed != "" {
		return "(" + strings.ReplaceAll(f.Computed, computedRecord, alias) + ")"
	}
	return database.Column(alias, f.StoredIn())
}

func Lookup(key string, labels field.Labels, target string) Field {
	return Field{Key: key, Labels: labels, Type: field.Record, Config: field.Config{Target: target}}
}

func Timestamps() []Field {
	return []Field{
		{Key: "created_at", Labels: field.Localized("Created at", "Criado em"), Type: field.DateTime, ReadOnly: true},
		{Key: "updated_at", Labels: field.Localized("Updated at", "Atualizado em"), Type: field.DateTime, ReadOnly: true},
	}
}

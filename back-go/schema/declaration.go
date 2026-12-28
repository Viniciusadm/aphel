package schema

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/fault"
	"aphel/field"
	"aphel/payload"
	"aphel/record"
)

const (
	draftPrefix        = "draft_"
	translationsSuffix = "_translations"
	longestTranslation = 1_000_000
	publishedAt        = "published_at"
	revisedAt          = "revised_at"
	ownerField         = "owner_id"
	customRecords      = "custom_records"
)

func invalid(format string, arguments ...any) error {
	return fault.Newf(fault.Configuration, "", format, arguments...)
}

type Declaration struct {
	Storage    record.Storage     `json:"storage"`
	Indexes    []record.Index     `json:"indexes"`
	References []record.Reference `json:"references"`
	Traits     record.Traits      `json:"traits"`
	Bulk       []string           `json:"bulk_fields"`
	Owned      *bool              `json:"owner_enabled"`
	Title      *string            `json:"title_field"`
	Fields     []Field            `json:"fields"`
	Relations  []Relation         `json:"relations"`
}

type Relation struct {
	Key   string `json:"key"`
	Field string `json:"field"`
}

type Option struct {
	Value string  `json:"value"`
	Label string  `json:"label"`
	Color *string `json:"color"`
}

type Field struct {
	Key          string     `json:"key"`
	Label        string     `json:"label"`
	Type         field.Type `json:"type"`
	Required     bool       `json:"required"`
	Searchable   bool       `json:"searchable"`
	Unique       bool       `json:"unique"`
	Personal     bool       `json:"personal"`
	Sensitive    bool       `json:"sensitive"`
	Min          any        `json:"min"`
	Max          any        `json:"max"`
	Decimals     *int       `json:"decimals"`
	MaxLength    *int       `json:"max_length"`
	Pattern      *string    `json:"pattern"`
	Mask         *string    `json:"mask"`
	Currency     *string    `json:"currency"`
	Default      any        `json:"default"`
	Target       *string    `json:"target"`
	ReadOnly     bool       `json:"read_only"`
	Writers      []string   `json:"writers"`
	PublishedBy  string     `json:"published_by"`
	Translatable bool       `json:"translatable"`
	TitleCode    bool       `json:"title_code"`
	Options      []Option   `json:"options"`

	translationOf string
}

func Read(content []byte) (*Declaration, error) {
	reader := json.NewDecoder(bytes.NewReader(content))
	reader.UseNumber()
	declared := &Declaration{}
	if err := reader.Decode(declared); err != nil {
		return nil, invalid("invalid entity declaration: %s", err)
	}
	for _, known := range declared.Fields {
		if known.Key == "" || known.Type == "" {
			return nil, invalid("invalid entity declaration: every field needs a key and a type")
		}
	}
	return declared, nil
}

func (d *Declaration) Entity(key string, read access.Permission) (*record.Entity, error) {
	resource, readable := strings.CutSuffix(string(read), ".read")
	if !readable {
		resource = key
	}
	action := func(name string) access.Permission { return access.Permission(resource + "." + name) }
	entity := &record.Entity{
		Type: key, Table: customRecords, Storage: cmp.Or(d.Storage, record.Dynamic), References: d.References, Bulk: d.Bulk,
		Read: read, Create: action("create"), Update: action("update"), Delete: action("delete"),
		Traits: record.Flags("imports.importable", "exports.exportable", "privacy.personal_data").With(d.Traits),
	}
	if entity.Storage == record.Native {
		return nil, invalid("declarative entities cannot select native tables")
	}
	if err := d.connect(entity); err != nil {
		return nil, err
	}
	if entity.Storage == record.Managed {
		if err := d.store(entity); err != nil {
			return nil, err
		}
	}
	if _, err := record.NewRegistry(entity); err != nil {
		return nil, invalid("%s", err)
	}
	return entity, nil
}

func (d *Declaration) field(key string) *Field {
	position := slices.IndexFunc(d.Fields, func(known Field) bool { return known.Key == key })
	if position < 0 {
		return nil
	}
	return &d.Fields[position]
}

func (d *Declaration) connect(entity *record.Entity) error {
	for _, reference := range d.References {
		known := d.field(reference.Field)
		if known == nil {
			return invalid("unknown reference field")
		}
		clears := reference.OnDelete == record.Clear
		if clears && known.Required {
			return invalid("required references cannot be cleared")
		}
		if reference.Trait == "" {
			continue
		}
		if known = d.field(reference.TypeField); known == nil {
			return invalid("unknown reference type field")
		}
		if clears && known.Required {
			return invalid("required reference types cannot be cleared")
		}
	}
	for _, relation := range d.Relations {
		position := slices.IndexFunc(d.References, func(reference record.Reference) bool { return reference.Field == relation.Field })
		if position < 0 || d.References[position].Target == "" {
			return invalid("relation %s needs a reference to an entity in field %s", relation.Key, relation.Field)
		}
		label := field.Label(d.field(relation.Field).Label)
		entity.Relations = append(entity.Relations, record.One(relation.Key, label, d.References[position].Target, relation.Field))
	}
	return nil
}

func (d *Declaration) store(entity *record.Entity) error {
	entity.Table = Table(entity.Type)
	entity.DeletedColumn, entity.ArchivedColumn = "deleted_at", "archived_at"
	fields, publisher, err := d.expanded()
	if err != nil {
		return err
	}
	taken := append([]string{ownerField}, reserved...)
	if publisher != "" {
		taken = append(taken, publisher+"_state", publishedAt, revisedAt)
	}
	for _, known := range fields {
		if slices.Contains(taken, known.Key) {
			return invalid("reserved entity field %s", known.Key)
		}
		added, err := known.stored()
		if err != nil {
			return err
		}
		entity.Fields = append(entity.Fields, *added)
		if known.Unique {
			entity.Indexes = append(entity.Indexes, record.Index{Key: known.Key + "_unique", Fields: []string{known.Key}, Unique: true})
		}
	}
	if publisher != "" {
		entity.Fields = append(entity.Fields, publicationFields(publisher)...)
	}
	if d.Owned == nil || *d.Owned {
		entity.OwnerColumn = ownerField
		entity.Fields = append(entity.Fields, record.Field{Key: ownerField, Labels: field.Localized("Owner", "Responsável"), Type: field.User})
	}
	entity.Fields = append(entity.Fields, record.Timestamps()...)
	entity.Fields = append(entity.Fields, record.Field{Key: "created_by", Labels: field.Localized("Created by", "Criado por"), Type: field.User, ReadOnly: true})
	entity.Indexes = append(entity.Indexes, d.Indexes...)
	return d.name(entity, fields)
}

func (d *Declaration) name(entity *record.Entity, fields []Field) error {
	var titled *Field
	if d.Title != nil {
		if !slices.ContainsFunc(fields, func(known Field) bool { return known.Key == *d.Title }) {
			return invalid("unknown title field %s", *d.Title)
		}
		entity.Title, titled = *d.Title, d.field(*d.Title)
	} else if titled = d.field("name"); titled == nil {
		position := slices.IndexFunc(d.Fields, func(known Field) bool { return known.Type.Among(field.Text, field.Email) })
		if position >= 0 {
			titled = &d.Fields[position]
		}
	}
	if titled != nil {
		entity.Title = titled.Key
		if titled.PublishedBy != "" {
			entity.Title = draftPrefix + titled.Key
		}
	}
	return nil
}

func (f *Field) Settings() (field.Config, error) {
	written := map[string]any{
		"min": f.Min, "max": f.Max, "decimals": f.Decimals, "max_length": f.MaxLength, "pattern": f.Pattern, "mask": f.Mask,
		"currency": f.Currency, "default_value": f.Default, "target_record_type": f.Target,
	}
	if f.TitleCode {
		written["title_code"] = true
	}
	content, err := json.Marshal(written)
	if err != nil {
		return field.Config{}, err
	}
	present := map[string]any{}
	if err := payload.Decode(content, &present); err != nil {
		return field.Config{}, err
	}
	for name, value := range present {
		if value == nil {
			delete(present, name)
		}
	}
	config, problems := field.ParseConfig(present)
	return config, problems.Failure("invalid field configuration")
}

func validWriter(writer string) bool {
	return writer != "" && strings.Trim(writer, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

func (f *Field) stored() (*record.Field, error) {
	if !f.Type.Known() {
		return nil, invalid("unknown field type %s", f.Type)
	}
	if len(f.Writers) > 0 && !f.ReadOnly {
		return nil, invalid("field %s declares writers but is not read_only", f.Key)
	}
	for _, writer := range f.Writers {
		if !validWriter(writer) {
			return nil, invalid("invalid writer %q on field %s", writer, f.Key)
		}
	}
	config, err := f.Settings()
	if err != nil || len(config.Problems(f.Type)) > 0 {
		return nil, invalid("invalid configuration for %s", f.Key)
	}
	known := &record.Field{
		Key: f.Key, Labels: field.Label(f.Label), Type: f.Type, Config: config, Required: f.Required, Searchable: f.Searchable,
		Personal: f.Personal, Sensitive: f.Sensitive, OwnerManaged: f.ReadOnly, Writers: f.Writers, TranslationOf: f.translationOf,
	}
	for _, option := range f.Options {
		choice := field.Choice{Value: option.Value, Labels: field.Label(option.Label)}
		if option.Color != nil {
			choice.Color = *option.Color
		}
		known.Options = append(known.Options, choice)
	}
	return known, nil
}

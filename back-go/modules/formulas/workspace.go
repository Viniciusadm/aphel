package formulas

import (
	"context"
	"slices"

	"aphel/field"
	"aphel/fields"
	"aphel/formula"
	"aphel/module"
	"aphel/record"
)

func kindOf(known field.Type) formula.Kind {
	switch known {
	case field.Number, field.Currency:
		return formula.Number
	case field.Date, field.DateTime:
		return formula.Date
	case field.Text, field.LongText, field.URL, field.Email, field.Phone, field.Select:
		return formula.Text
	case field.Checkbox:
		return formula.Boolean
	}
	return formula.Null
}

type relatedField struct {
	key     string
	label   string
	column  string
	custom  string
	formula bool
}

type relation struct {
	key    string
	label  string
	items  *record.ItemTable
	target *record.Entity
	path   *record.Path
	fields []relatedField
}

func (r *relation) field(key string) *relatedField {
	index := slices.IndexFunc(r.fields, func(known relatedField) bool { return known.key == key })
	if index < 0 {
		return nil
	}
	return &r.fields[index]
}

func (r *relation) reaches(kind string) bool { return r.target != nil && r.target.Type == kind }

type subject struct {
	entity    *record.Entity
	fields    []*fields.Resolved
	relations []relation
}

func (s *subject) find(key string) *fields.Resolved {
	for _, known := range s.fields {
		if known.Key == key {
			return known
		}
	}
	return nil
}

func (s *subject) relation(key string) *relation {
	index := slices.IndexFunc(s.relations, func(known relation) bool { return known.key == key })
	if index < 0 {
		return nil
	}
	return &s.relations[index]
}

func (s *subject) Field(key string) (formula.Kind, string, bool) {
	known := s.find(key)
	if known == nil {
		return formula.Null, "", false
	}
	return kindOf(known.Type), known.TypeName(), true
}

func (s *subject) Relation(key string) bool { return s.relation(key) != nil }

func (s *subject) RelatedField(relation, key string) bool {
	return s.relation(relation).field(key) != nil
}

type workspace struct {
	registry *record.Registry
	listed   map[string][]field.Definition
	subjects map[string]*subject
	replaced []*field.Definition
	load     func(ctx context.Context, kind string) ([]field.Definition, error)
}

func newWorkspace(ctx context.Context, replaced ...*field.Definition) (*workspace, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return &workspace{registry, map[string][]field.Definition{}, map[string]*subject{}, replaced, fields.Definitions}, nil
}

func (w *workspace) replacing(replaced ...*field.Definition) *workspace {
	return &workspace{w.registry, w.listed, map[string]*subject{}, replaced, w.load}
}

func (w *workspace) set(ctx context.Context, entity *record.Entity) (*fields.Set, error) {
	if _, known := w.listed[entity.Type]; !known {
		var err error
		if w.listed[entity.Type], err = w.load(ctx, entity.Type); err != nil {
			return nil, err
		}
	}
	definitions := slices.Clone(w.listed[entity.Type])
	for _, replaced := range w.replaced {
		if replaced.RecordType != entity.Type {
			continue
		}
		place := slices.IndexFunc(definitions, func(known field.Definition) bool { return known.ID == replaced.ID })
		if place < 0 {
			definitions = append(definitions, *replaced)
		} else {
			definitions[place] = *replaced
		}
	}
	return fields.SetOf(entity, definitions), nil
}

func (w *workspace) subject(ctx context.Context, entity *record.Entity) (*subject, error) {
	if known := w.subjects[entity.Type]; known != nil {
		return known, nil
	}
	set, err := w.set(ctx, entity)
	if err != nil {
		return nil, err
	}
	described := &subject{entity: entity}
	for index := range set.Fields {
		if set.Fields[index].Definition.Active {
			described.fields = append(described.fields, &set.Fields[index])
		}
	}
	for index := range entity.Items {
		if table := &entity.Items[index]; !table.Unavailable {
			described.relations = append(described.relations, itemsOf(table))
		}
	}
	for index := range entity.Relations {
		if err := w.relate(ctx, described, &entity.Relations[index]); err != nil {
			return nil, err
		}
	}
	w.subjects[entity.Type] = described
	return described, nil
}

func itemsOf(table *record.ItemTable) relation {
	items := relation{key: table.Key, label: table.Labels.Text(), items: table}
	for _, column := range table.Columns {
		items.fields = append(items.fields, relatedField{key: column.Column, label: column.Labels.Text(), column: column.Column})
	}
	return items
}

func (w *workspace) relate(ctx context.Context, described *subject, declared *record.Relation) error {
	if len(declared.Paths) != 1 || described.relation(declared.Key) != nil {
		return nil
	}
	path, target := &declared.Paths[0], w.registry.Find(declared.Target)
	if target == nil || path.Kind != record.HasMany && path.Kind != record.Relationship {
		return nil
	}
	set, err := w.set(ctx, target)
	if err != nil {
		return err
	}
	related := relation{key: declared.Key, label: declared.Labels.Text(), target: target, path: path}
	for index := range set.Fields {
		known := &set.Fields[index]
		if !known.Definition.Active || kindOf(known.Type) != formula.Number || known.System != nil && known.System.Computed != "" {
			continue
		}
		found := relatedField{key: known.Key, label: known.Label, formula: known.IsFormula()}
		if known.System != nil {
			found.column = known.System.StoredIn()
		} else {
			found.custom = known.ID
		}
		related.fields = append(related.fields, found)
	}
	described.relations = append(described.relations, related)
	return nil
}

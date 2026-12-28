package schema

import (
	"slices"

	"aphel/field"
	"aphel/record"
)

func (d *Declaration) Expanded() []Field {
	fields, _, err := d.expanded()
	if err != nil {
		return d.Fields
	}
	return fields
}

func (d *Declaration) FieldKeys() []string {
	var keys []string
	for _, known := range d.Expanded() {
		keys = append(keys, known.Key)
	}
	if at := slices.IndexFunc(d.Fields, func(known Field) bool { return known.PublishedBy != "" }); at >= 0 {
		keys = append(keys, d.Fields[at].PublishedBy+"_state", publishedAt, revisedAt)
	}
	return keys
}

func (d *Declaration) expanded() (fields []Field, publisher string, err error) {
	translated, err := d.translated()
	if err != nil {
		return nil, "", err
	}
	for _, known := range translated {
		if known.PublishedBy == "" {
			fields = append(fields, known)
			continue
		}
		if problem := known.publicationProblem(publisher); problem != "" {
			return nil, "", invalid("published field %s %s", known.Key, problem)
		}
		publisher = known.PublishedBy
		draft, published := known, known
		draft.Key, draft.PublishedBy = draftPrefix+known.Key, ""
		if known.translationOf != "" {
			draft.translationOf = draftPrefix + known.translationOf
		}
		published.PublishedBy, published.Required, published.Searchable, published.Default = "", false, false, nil
		published.ReadOnly, published.Writers = true, []string{publisher}
		fields = append(fields, draft, published)
	}
	return fields, publisher, nil
}

func (f *Field) publicationProblem(publisher string) string {
	switch {
	case !validWriter(f.PublishedBy):
		return "names an invalid module"
	case f.ReadOnly || len(f.Writers) > 0:
		return "cannot also be read_only or declare writers"
	case f.Unique:
		return "cannot be unique"
	case publisher != "" && publisher != f.PublishedBy:
		return "uses a different module than the other published fields"
	}
	return ""
}

func (d *Declaration) translated() ([]Field, error) {
	fields := slices.Clone(d.Fields)
	for position := len(fields) - 1; position >= 0; position-- {
		known := fields[position]
		if !known.Translatable {
			continue
		}
		if !known.Type.Among(field.Text, field.LongText, field.Document) {
			return nil, invalid("translatable field %s must be text, long_text or document", known.Key)
		}
		longest := longestTranslation
		translations := known
		translations.Key, translations.Type, translations.translationOf = known.Key+translationsSuffix, field.Document, known.Key
		translations.Translatable, translations.Required, translations.Searchable, translations.Unique = false, false, false, false
		translations.Default, translations.Pattern, translations.Mask, translations.MaxLength = nil, nil, nil, &longest
		fields = slices.Insert(fields, position+1, translations)
	}
	return fields, nil
}

func publicationFields(writer string) []record.Field {
	state := record.Field{
		Key: writer + "_state", Labels: field.Localized("Publication status", "Situação da publicação"), Type: field.Select, Required: true,
		Config: field.Config{Default: "draft"},
		Options: []field.Choice{
			{Value: "draft", Labels: field.Localized("Draft", "Rascunho"), Color: "gray"},
			{Value: "published", Labels: field.Localized("Published", "Publicado"), Color: "green"},
			{Value: "withdrawn", Labels: field.Localized("Withdrawn", "Fora do ar"), Color: "gray"},
		},
	}
	fields := []record.Field{
		state,
		{Key: publishedAt, Labels: field.Localized("Published at", "Publicado em"), Type: field.DateTime},
		{Key: revisedAt, Labels: field.Localized("Revised at", "Atualizado em"), Type: field.DateTime},
	}
	for position := range fields {
		fields[position].OwnerManaged, fields[position].Writers = true, []string{writer}
	}
	return fields
}

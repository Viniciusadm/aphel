package objects

import (
	"cmp"
	"encoding/json"

	"aphel/field"
	"aphel/record"
)

const (
	titleField = "title"
	ownerField = "owner_id"
)

func compareObjects(left, right *Object) int {
	return cmp.Or(cmp.Compare(left.Position, right.Position), cmp.Compare(left.Key, right.Key))
}

func Entity(object *Object, schema *Schema) *record.Entity {
	kind := object.RecordType()
	traits := record.Flags("imports.importable", "exports.exportable", "privacy.personal_data")
	fields := []record.Field{{Key: titleField, Labels: field.Localized("Title", "Título"), Type: field.Text, Searchable: true}}
	entity := &record.Entity{
		Type: kind, Key: object.name(), Table: RecordsTable, Storage: record.Dynamic,
		DeletedColumn: "deleted_at", ArchivedColumn: "archived_at", Partition: &record.Partition{Column: "object_id", Value: object.ID},
		Read: object.Permission("read"), Create: object.Permission("create"), Update: object.Permission("update"), Delete: object.Permission("delete"),
		Title: titleField, Traits: traits.With(object.Declared.Traits()), Bulk: object.Declared.texts("bulk_fields"), RestoreOrder: 3,
		Custom:     &record.CustomLabels{Singular: object.Singular, Plural: object.Plural, Icon: object.Icon, Color: object.Color},
		References: object.Declared.references(),
		Handler:    kindOf(object, schema),
	}
	if object.Owned {
		entity.OwnerColumn = ownerField
		fields = append(fields, record.Field{Key: ownerField, Labels: field.Localized("Owner", "Responsável"), Type: field.User})
	}
	entity.Fields = append(fields,
		record.Field{Key: "created_by", Labels: field.Localized("Created by", "Criado por"), Type: field.User},
		record.Field{Key: "created_at", Labels: field.Localized("Created at", "Criado em"), Type: field.DateTime},
		record.Field{Key: "updated_at", Labels: field.Localized("Updated at", "Atualizado em"), Type: field.DateTime},
	)
	return entity
}

func (o *Object) name() string {
	if o.Module == nil {
		return Prefix + o.Key
	}
	return o.RecordType()
}

func (d *Declaration) references() []record.Reference {
	written, err := json.Marshal(d.member("references"))
	if err != nil {
		return nil
	}
	var declared []struct {
		Field     string          `json:"field"`
		Target    string          `json:"target"`
		Trait     string          `json:"trait"`
		TypeField string          `json:"type_field"`
		OnDelete  record.OnDelete `json:"on_delete"`
	}
	if json.Unmarshal(written, &declared) != nil {
		return nil
	}
	references := make([]record.Reference, len(declared))
	for index, known := range declared {
		references[index] = record.Reference(known)
	}
	return references
}

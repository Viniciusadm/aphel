package objects

import (
	"cmp"
	"encoding/json"

	"aphel/fault"
	"aphel/field"
	"aphel/record"
	"aphel/schema"
)

const (
	titleField = "title"
	ownerField = "owner_id"
)

func compareObjects(left, right *Object) int {
	return cmp.Or(cmp.Compare(left.Position, right.Position), cmp.Compare(left.Key, right.Key))
}

func Entity(object *Object, known *Schema) (*record.Entity, error) {
	if object.Declared.member("storage") == string(record.Managed) {
		return object.managed()
	}
	return object.dynamic(known), nil
}

func (o *Object) managed() (*record.Entity, error) {
	if o.Module == nil {
		return nil, fault.New(fault.Configuration, "", "managed entities need an owner")
	}
	written, err := json.Marshal(o.Declared)
	if err != nil {
		return nil, err
	}
	declared, err := schema.Read(written)
	if err != nil {
		return nil, err
	}
	entity, err := declared.Entity(o.RecordType(), o.Permission("read"))
	if err != nil {
		return nil, err
	}
	entity.Generic, entity.Custom = true, o.labels()
	return entity, nil
}

func (o *Object) labels() *record.CustomLabels {
	return &record.CustomLabels{Singular: o.Singular, Plural: o.Plural, Icon: o.Icon, Color: o.Color}
}

func (o *Object) dynamic(known *Schema) *record.Entity {
	kind := o.RecordType()
	traits := record.Flags("imports.importable", "exports.exportable", "privacy.personal_data")
	fields := []record.Field{{Key: titleField, Labels: field.Localized("Title", "Título"), Type: field.Text, Searchable: true}}
	entity := &record.Entity{
		Type: kind, Key: o.name(), Table: RecordsTable, Storage: record.Dynamic,
		DeletedColumn: "deleted_at", ArchivedColumn: "archived_at", Partition: &record.Partition{Column: "object_id", Value: o.ID},
		Read: o.Permission("read"), Create: o.Permission("create"), Update: o.Permission("update"), Delete: o.Permission("delete"),
		Title: titleField, Traits: traits.With(o.Declared.Traits()), Bulk: o.Declared.texts("bulk_fields"), RestoreOrder: 3,
		Custom:     o.labels(),
		References: o.Declared.references(),
		Handler:    kindOf(o, known),
	}
	if o.Owned {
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

func (o *Object) traits() record.Traits {
	entity, err := Entity(o, &Schema{})
	if err != nil {
		return record.Traits{}
	}
	return entity.Traits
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
	var declared []record.Reference
	if json.Unmarshal(written, &declared) != nil {
		return nil
	}
	return declared
}

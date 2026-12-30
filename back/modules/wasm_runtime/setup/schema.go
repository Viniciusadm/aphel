package setup

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/objects"
	"aphel/record"
	"aphel/schema"
	"aphel/tenant"
)

const (
	codeFieldTaken  = "plugin_field_conflict"
	codeObjectTaken = "plugin_object_conflict"
	codeTypeChanged = "plugin_field_type_changed"
	codeNotUnique   = "plugin_field_unique_conflict"
	mostDuplicates  = 20
)

var managedReserved = []string{"id", "created_at", "updated_at", "created_by", "owner_id", "deleted_at", "archived_at"}

func invalid(format string, arguments ...any) error {
	return fault.Newf(fault.Validation, "", format, arguments...)
}

func fieldTaken(key, recordType string) error {
	return fault.Newf(fault.Conflict, codeFieldTaken, "the field %s already exists on %s", key, recordType)
}

func objectTaken(key string) error {
	return fault.Newf(fault.Conflict, codeObjectTaken, "a custom object with the key %s already exists", key)
}

func managedStorage(entity *manifest.Entity) bool {
	return entity.Storage == manifest.Storage(record.Managed)
}

type declaredField struct {
	recordType string
	entity     *manifest.Entity
	schema.Field
}

func declaredFields(plugin *manifest.Manifest) ([]declaredField, error) {
	var found []declaredField
	for index := range plugin.Entities {
		entity := &plugin.Entities[index]
		declared, err := entity.Declaration()
		if err != nil {
			return nil, err
		}
		for _, known := range declared.Expanded() {
			found = append(found, declaredField{plugin.RecordType(entity.Key), entity, known})
		}
	}
	for index := range plugin.Fields {
		added := &plugin.Fields[index]
		declared, err := (&manifest.Entity{Storage: manifest.Storage(record.Dynamic), Fields: []manifest.Field{added.Field}}).Declaration()
		if err != nil {
			return nil, err
		}
		found = append(found, declaredField{added.RecordType, plugin.Entity(added.RecordType), declared.Fields[0]})
	}
	return found, nil
}

func (f *declaredField) stored() bool { return f.entity != nil && managedStorage(f.entity) }

func Check(ctx context.Context, plugin *manifest.Manifest, pack []*manifest.Manifest, pending []string) error {
	for index := range plugin.Entities {
		if err := checkEntity(plugin, &plugin.Entities[index]); err != nil {
			return err
		}
	}
	if len(plugin.Entities) > 0 {
		if err := checkAdministration(ctx, pending); err != nil {
			return err
		}
	}
	if err := CheckDependencies(ctx, plugin, pack, pending); err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	declared, err := declaredFields(plugin)
	if err != nil {
		return err
	}
	if err := checkTypes(ctx, db, plugin, declared); err != nil {
		return err
	}
	if err := checkClaims(ctx, db, plugin, declared); err != nil {
		return err
	}
	return checkUnique(ctx, db, declared)
}

func checkEntity(plugin *manifest.Manifest, entity *manifest.Entity) error {
	switch record.Storage(entity.Storage) {
	case record.Dynamic:
		if len(entity.Indexes) > 0 {
			return invalid("entity indexes require managed storage")
		}
	case record.Native:
		return invalid("runtime entities cannot use native table storage")
	}
	known, err := entityOf(plugin, entity)
	if err == nil && managedStorage(entity) {
		_, err = schema.Statements(known)
	}
	return err
}

func entityOf(plugin *manifest.Manifest, entity *manifest.Entity) (*record.Entity, error) {
	declared, err := entity.Declaration()
	if err != nil {
		return nil, err
	}
	key := plugin.RecordType(entity.Key)
	return declared.Entity(key, access.Permission(key+".read"))
}

func checkTypes(ctx context.Context, db *database.DB, plugin *manifest.Manifest, declared []declaredField) error {
	existing, err := fieldsOf(ctx, db, plugin.Key, false)
	if err != nil {
		return err
	}
	for index := range declared {
		wanted := &declared[index]
		at := slices.IndexFunc(existing, func(known ownedField) bool { return known.recordType == wanted.recordType && known.key == wanted.Key })
		if at < 0 || !wanted.Type.Known() || existing[at].kind == string(wanted.Type) {
			continue
		}
		return fault.Newf(fault.Conflict, codeTypeChanged,
			"the field %s on %s is %s and the new version declares it as %s; the type of a field cannot change, declare a field with a new key",
			wanted.Key, wanted.recordType, existing[at].kind, wanted.Type)
	}
	return nil
}

func reservedKeys(plugin *manifest.Manifest, entity *manifest.Entity) ([]string, error) {
	if managedStorage(entity) {
		return managedReserved, nil
	}
	known, err := objects.Entity(&objects.Object{Key: plugin.ObjectKey(entity.Key), Module: &plugin.Key, Owned: entity.OwnerEnabled}, &objects.Schema{})
	if err != nil {
		return nil, err
	}
	keys := []string{objects.DefaultTitleKey}
	for index := range known.Fields {
		keys = append(keys, known.Fields[index].Key)
	}
	return keys, nil
}

func checkClaims(ctx context.Context, db *database.DB, plugin *manifest.Manifest, declared []declaredField) error {
	reserved := map[string][]string{}
	for index := range plugin.Entities {
		entity := &plugin.Entities[index]
		key := plugin.ObjectKey(entity.Key)
		known, err := objectWith(ctx, db, key)
		if err != nil {
			return err
		}
		if known == nil {
			if reserved[plugin.RecordType(entity.Key)], err = reservedKeys(plugin, entity); err != nil {
				return err
			}
		} else if known.owner == nil || *known.owner != plugin.Key {
			return objectTaken(key)
		}
	}
	for index := range declared {
		wanted := &declared[index]
		taken := false
		if keys, added := reserved[wanted.recordType]; added {
			taken = slices.Contains(keys, wanted.Key)
		} else {
			known, err := claimOf(ctx, db, wanted.recordType, wanted.Key)
			if err != nil {
				return err
			}
			taken = known != nil && !known.ownedBy(plugin.Key) &&
				(!wanted.stored() || known.owner != nil || !known.system || known.column == nil || *known.column != wanted.Key)
		}
		if taken {
			return fieldTaken(wanted.Key, wanted.recordType)
		}
	}
	return nil
}

type duplicated struct {
	RecordType string   `json:"record_type"`
	Field      string   `json:"field"`
	Records    []string `json:"record_ids"`
}

func checkUnique(ctx context.Context, db *database.DB, declared []declaredField) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	var conflicts []duplicated
	for index := range declared {
		wanted := &declared[index]
		entity := registry.Find(wanted.recordType)
		if !wanted.Unique || entity == nil {
			continue
		}
		set, err := fields.Current(ctx, db, entity)
		if err != nil {
			return err
		}
		known := set.Find(wanted.Key)
		if known == nil || known.Unique {
			continue
		}
		found, err := fields.DuplicatedRecords(ctx, db, entity, known.Definition, mostDuplicates)
		if err != nil {
			return err
		}
		if len(found) > 0 {
			conflicts = append(conflicts, duplicated{wanted.recordType, wanted.Key, found})
		}
	}
	if len(conflicts) == 0 {
		return nil
	}
	return fault.New(fault.Conflict, codeNotUnique, "existing records share values of fields the plugin declares as unique; resolve the duplicates before installing").
		WithDetails(map[string]any{"conflicts": conflicts})
}

func (f *declaredField) definition(registry *record.Registry, position int) (*field.Definition, error) {
	refuse := func(problem string) error {
		return fault.Field("invalid plugin field", f.recordType+"."+f.Key, problem)
	}
	if registry.Find(f.recordType) == nil {
		return nil, refuse(f.recordType + " is not a record type")
	}
	if !f.Type.Known() {
		return nil, refuse(fmt.Sprintf("%s is not a field type", f.Type))
	}
	config, err := f.Settings()
	if err != nil {
		return nil, refuse(problemsOf(err))
	}
	if f.Target != nil && registry.Find(*f.Target) == nil {
		return nil, refuse("the target " + *f.Target + " is not a record type")
	}
	if problems := config.Problems(f.Type); len(problems) > 0 {
		return nil, refuse(problems[0].Message)
	}
	return f.build(config, position), nil
}

func problemsOf(err error) string {
	var messages []string
	for _, problem := range fault.From(err).Fields {
		messages = append(messages, problem.Field+": "+problem.Message)
	}
	return strings.Join(messages, "; ")
}

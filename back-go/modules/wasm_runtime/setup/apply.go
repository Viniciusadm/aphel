package setup

import (
	"context"
	"encoding/json"
	"slices"

	"aphel/access"
	"aphel/clock"
	contract "aphel/contracts/objects"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/files"
	"aphel/module"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/objects"
	"aphel/payload"
	"aphel/permissions"
	"aphel/record"
	"aphel/schema"
	"aphel/tenant"
)

const firstPosition = 20_000

func (f *declaredField) build(config field.Config, position int) *field.Definition {
	built := &field.Definition{
		ID: clock.NewID(), RecordType: f.recordType, Key: f.Key, Label: f.Label, Type: f.Type, System: f.stored(), Required: f.Required, Unique: f.Unique,
		Searchable: f.Searchable, Personal: f.Personal || f.Sensitive, Sensitive: f.Sensitive, Active: true, Position: firstPosition + position, Config: config,
	}
	if built.System {
		built.ColumnName = &f.Key
	}
	for index, option := range f.Options {
		built.Options = append(built.Options, field.Option{ID: clock.NewID(), Value: option.Value, Label: option.Label, Color: option.Color, Position: index, Active: true})
	}
	return built
}

func Apply(ctx context.Context, plugin *manifest.Manifest) error {
	if err := Check(ctx, plugin, nil, nil); err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for index := range plugin.Entities {
		if err := applyEntity(ctx, db, plugin, &plugin.Entities[index]); err != nil {
			return err
		}
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for index := range plugin.Entities {
			entity := &plugin.Entities[index]
			if err := declareObject(ctx, tx, plugin.ObjectKey(entity.Key), plugin.Key, entity); err != nil {
				return err
			}
		}
		return objects.Bump(ctx, tx)
	})
	if err != nil {
		return err
	}
	return applyFields(ctx, db, plugin)
}

func applyEntity(ctx context.Context, db *database.DB, plugin *manifest.Manifest, entity *manifest.Entity) error {
	key := plugin.ObjectKey(entity.Key)
	known, err := objectWith(ctx, db, key)
	if err != nil {
		return err
	}
	if known != nil {
		previous := manifest.Storage(record.Dynamic)
		if known.declared != nil && known.declared.Storage != "" {
			previous = manifest.Storage(known.declared.Storage)
		}
		if previous != entity.Storage {
			return fault.New(fault.Configuration, "", "changing entity storage needs a data migration")
		}
	}
	if managedStorage(entity) {
		declared, err := entityOf(plugin, entity)
		if err != nil {
			return err
		}
		if err := schema.Ensure(ctx, db, declared); err != nil {
			return err
		}
	}
	switch {
	case known == nil:
		return createObject(ctx, db, plugin, entity)
	case known.owner == nil || *known.owner != plugin.Key:
		return objectTaken(key)
	}
	return updateObject(ctx, db, key, entity)
}

func createObject(ctx context.Context, db *database.DB, plugin *manifest.Manifest, entity *manifest.Entity) error {
	writer, err := contract.FindWriter(ctx)
	if err != nil {
		return err
	}
	content, err := json.Marshal(entity)
	if err != nil {
		return err
	}
	var declared map[string]any
	if err := payload.Decode(content, &declared); err != nil {
		return err
	}
	created := &contract.Object{
		Key: plugin.ObjectKey(entity.Key), Singular: entity.Label, Plural: entity.LabelPlural, Description: entity.Description, Icon: entity.Icon,
		OwnerEnabled: &entity.OwnerEnabled, Declared: declared, Module: plugin.Key, Internal: entity.Internal, Reach: entityReach(entity),
	}
	if err := writer.Create(ctx, created); err != nil || entity.Follows == nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, action := range manifest.EntityActions {
			if err := permissions.GrantWhereHeld(ctx, tx, plugin.RecordType(entity.Key)+"."+action, *entity.Follows+"."+action); err != nil {
				return err
			}
		}
		return nil
	})
}

func entityReach(entity *manifest.Entity) *access.Reach {
	if entity.PermissionScope == nil {
		return nil
	}
	reach, known := access.ParseReach(*entity.PermissionScope)
	if !known {
		return nil
	}
	return &reach
}

func applyFields(ctx context.Context, db *database.DB, plugin *manifest.Manifest) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	declared, err := declaredFields(plugin)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		tx.AfterCommit(fields.Changed)
		for index := range declared {
			built, err := declared[index].definition(registry, index)
			if err != nil {
				return err
			}
			if err := applyField(ctx, tx, registry, plugin.Key, built); err != nil {
				return err
			}
		}
		if err := retire(ctx, tx, plugin, declared); err != nil {
			return err
		}
		return objects.Bump(ctx, tx)
	})
}

func applyField(ctx context.Context, tx *database.Tx, registry *record.Registry, plugin string, built *field.Definition) error {
	known, err := claimOf(ctx, tx, built.RecordType, built.Key)
	if err != nil {
		return err
	}
	if known == nil {
		return insertField(ctx, tx, plugin, built)
	}
	if !known.ownedBy(plugin) && (known.owner != nil || !built.System) {
		return fieldTaken(built.Key, built.RecordType)
	}
	built.ID = known.id
	if err := updateField(ctx, tx, plugin, built); err != nil || !built.Type.Unique() {
		return err
	}
	err = fields.RebuildUnique(ctx, tx, registry.Find(built.RecordType), built)
	if fault.Is(err, fields.CodeDuplicated) {
		err = fault.Newf(fault.Conflict, codeNotUnique, "existing records share values of %s on %s", built.Key, built.RecordType)
	}
	return err
}

func retire(ctx context.Context, tx *database.Tx, plugin *manifest.Manifest, declared []declaredField) error {
	existing, err := fieldsOf(ctx, tx, plugin.Key, true)
	if err != nil {
		return err
	}
	var lost []string
	for _, known := range existing {
		if !slices.ContainsFunc(declared, func(wanted declaredField) bool {
			return wanted.recordType == known.recordType && wanted.Key == known.key
		}) {
			lost = append(lost, known.id)
		}
	}
	if err := deactivateFields(ctx, tx, lost); err != nil {
		return err
	}
	kept := make([]string, len(plugin.Entities))
	for index := range plugin.Entities {
		kept[index] = plugin.ObjectKey(plugin.Entities[index].Key)
	}
	return deactivateObjects(ctx, tx, plugin.Key, kept)
}

func setActive(ctx context.Context, tx *database.Tx, plugin *manifest.Manifest, active bool) error {
	tx.AfterCommit(fields.Changed)
	if err := setSchemaActive(ctx, tx, plugin.Key, active); err != nil {
		return err
	}
	if active {
		declared, err := declaredFields(plugin)
		if err != nil {
			return err
		}
		if err := retire(ctx, tx, plugin, declared); err != nil {
			return err
		}
	}
	return objects.Bump(ctx, tx)
}

func deactivate(ctx context.Context, plugin *manifest.Manifest) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return setActive(ctx, tx, plugin, false) })
}

func Purge(ctx context.Context, plugin *manifest.Manifest) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		tx.AfterCommit(fields.Changed)
		var attached []string
		for _, recordType := range plugin.RecordTypes() {
			found, err := purgeKind(ctx, tx, recordType)
			if err != nil {
				return err
			}
			attached = append(attached, found...)
		}
		if err := deleteSchema(ctx, tx, plugin.Key); err != nil {
			return err
		}
		if err := files.DeleteUnreferenced(ctx, tx, attached); err != nil {
			return err
		}
		return objects.Bump(ctx, tx)
	})
	if err != nil {
		return err
	}
	for index := range plugin.Entities {
		if entity := &plugin.Entities[index]; managedStorage(entity) {
			if err := dropTable(ctx, db, schema.Table(plugin.RecordType(entity.Key))); err != nil {
				return err
			}
		}
	}
	return nil
}

package modadmin

import (
	"context"
	"maps"
	"slices"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/secrets"
)

func Configure(ctx context.Context, key string, input settings) (*View, error) {
	view, err := managed(ctx, key)
	if err != nil {
		return nil, err
	}
	kept := view.current()
	parsed, violations := parse(view.declared.Settings, kept.Settings, input)
	if len(violations) == 0 {
		violations = view.refusals(parsed)
	}
	if len(violations) > 0 {
		return nil, fault.Fields("invalid settings", violations...)
	}
	changes, err := differences(view.declared.Settings, kept.Settings, parsed)
	if err != nil {
		return nil, err
	}
	fields := make([]string, len(changes))
	for index, changed := range changes {
		fields[index] = changed.Field
	}
	kept.Settings = parsed.values
	payload := map[string]any{"key": key, "fields": fields}
	err = kept.save(ctx, "module.settings_updated", payload, changes, func(ctx context.Context, tx *database.Tx) error {
		return storeSecrets(ctx, tx, key, parsed.secrets)
	})
	if err != nil {
		return nil, err
	}
	return Find(ctx, key)
}

func (v *View) refusals(parsed settingsChange) []fault.Violation {
	var violations []fault.Violation
	if v.declared.Lifecycle.Validate != nil {
		violations = v.declared.Lifecycle.Validate(Resolved(v.declared.Settings, parsed.values))
	}
	if !v.Enabled {
		return violations
	}
	configured := slices.DeleteFunc(slices.Clone(v.Secrets), func(name string) bool {
		_, changed := parsed.secrets[name]
		return changed
	})
	for name, value := range parsed.secrets {
		if value != nil {
			configured = append(configured, name)
		}
	}
	return append(violations, missing(v.declared.Settings, parsed.values, configured)...)
}

func differences(declared []module.Setting, before settings, parsed settingsChange) ([]change.Field, error) {
	var changes []change.Field
	for _, setting := range declared {
		if setting.Secret() {
			continue
		}
		former, err := database.JSON(before[setting.Key])
		if err != nil {
			return nil, err
		}
		current, err := database.JSON(parsed.values[setting.Key])
		if err != nil {
			return nil, err
		}
		if former != current {
			changes = append(changes, change.Field{Field: fieldPrefix + setting.Key, Old: before[setting.Key], New: parsed.values[setting.Key]})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(parsed.secrets)) {
		changes = append(changes, change.Redacted(fieldPrefix+name))
	}
	return changes, nil
}

func storeSecrets(ctx context.Context, tx *database.Tx, key string, values map[string]*string) error {
	for _, name := range slices.Sorted(maps.Keys(values)) {
		target := secrets.Key{OwnerType: secretOwner, OwnerID: key, Name: name}
		err := error(nil)
		if value := values[name]; value != nil {
			err = secrets.Store(ctx, tx, target, *value)
		} else {
			err = secrets.Remove(ctx, tx, target)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

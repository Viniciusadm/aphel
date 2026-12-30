package setup

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/secrets"
	"aphel/tenant"
)

const codeSettingsInvalid = "plugin_settings_invalid"

func refusedSettings(problems fault.Problems) error {
	if len(problems) == 0 {
		return nil
	}
	return &fault.Error{Kind: fault.Validation, Code: codeSettingsInvalid, Message: "invalid plugin settings", Fields: problems}
}

func acceptedSettings(plugin *manifest.Manifest, values map[string]any) (map[string]any, error) {
	accepted := map[string]any{}
	var problems fault.Problems
	for _, key := range slices.Sorted(maps.Keys(values)) {
		setting := plugin.Setting(key)
		switch {
		case setting == nil:
			problems.Check(key, "is not a setting of this plugin")
		case setting.Sensitive() || values[key] == nil:
		default:
			value, problem := setting.Accept(values[key])
			problems.Check(key, problem)
			accepted[key] = value
		}
	}
	return accepted, refusedSettings(problems)
}

type changedSecret struct {
	setting *manifest.Setting
	value   *string
}

func acceptedSecrets(plugin *manifest.Manifest, values map[string]any) ([]changedSecret, error) {
	var changed []changedSecret
	var problems fault.Problems
	for index := range plugin.Settings {
		setting := &plugin.Settings[index]
		value, given := values[setting.Key]
		if !setting.Sensitive() || !given {
			continue
		}
		if value == nil {
			changed = append(changed, changedSecret{setting, nil})
			continue
		}
		text, written := value.(string)
		if !written || text == "" || len(text) > secrets.Longest {
			problems.Check(setting.Key, "must be a non-empty text or null")
			continue
		}
		problem, err := checkCredential(setting, text)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			problems.Check(setting.Key, problem)
			continue
		}
		changed = append(changed, changedSecret{setting, &text})
	}
	return changed, refusedSettings(problems)
}

func checkCredential(setting *manifest.Setting, text string) (problem string, err error) {
	if setting.Kind == manifest.TLSIdentity {
		if _, err := guest.ParseIdentity(text); err != nil {
			return "", err
		}
	}
	if (setting.Kind == manifest.TLSIdentity || setting.Kind == manifest.SigningIdentity) && len(setting.SigningAlgorithms) > 0 {
		return "", bundle.CheckIdentity(text, setting.SigningAlgorithms)
	}
	if setting.Kind != manifest.HTTPCredential {
		return "", nil
	}
	if _, _, err := guest.CredentialHeader(text); err != nil {
		return "", err
	}
	var known struct {
		Scheme string `json:"scheme"`
	}
	if setting.CredentialScheme != nil && (json.Unmarshal([]byte(text), &known) != nil || known.Scheme != *setting.CredentialScheme) {
		return "must use the " + *setting.CredentialScheme + " scheme", nil
	}
	return "", nil
}

func Configure(ctx context.Context, plugin *store.Installed, values map[string]any) (*store.Installed, error) {
	settings, err := acceptedSettings(plugin.Manifest, values)
	if err != nil {
		return nil, err
	}
	changed, err := acceptedSecrets(plugin.Manifest, values)
	if err != nil {
		return nil, err
	}
	err = writeSettings(ctx, plugin, settings, func(ctx context.Context, tx *database.Tx) ([]change.Field, error) {
		var changes []change.Field
		for _, secret := range changed {
			key := guest.SecretKey(plugin.Key, secret.setting)
			if secret.value == nil {
				err = secrets.Remove(ctx, tx, key)
			} else {
				err = secrets.Store(ctx, tx, key, *secret.value)
			}
			if err != nil {
				return nil, err
			}
			changes = append(changes, change.Redacted("secrets."+secret.setting.Key))
		}
		return changes, nil
	})
	if err != nil {
		return nil, err
	}
	return Installed(ctx, plugin.Key)
}

func writeSettings(ctx context.Context, plugin *store.Installed, settings map[string]any, also func(context.Context, *database.Tx) ([]change.Field, error)) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := store.SetSettings(ctx, tx, plugin.Key, settings); err != nil {
			return err
		}
		changes := []change.Field{{Field: "settings", Old: plugin.Settings, New: settings}}
		if also != nil {
			more, err := also(ctx, tx)
			if err != nil {
				return err
			}
			changes = append(changes, more...)
		}
		return Record(ctx, tx, "plugin.settings_updated", plugin.Key, changes)
	})
}

func PendingSettings(wanted map[string]any, plugin *store.Installed) map[string]any {
	pending := map[string]any{}
	for key, value := range wanted {
		if plugin != nil {
			if _, configured := plugin.Settings[key]; configured {
				continue
			}
		}
		pending[key] = value
	}
	return pending
}

func FillSettings(ctx context.Context, plugin *store.Installed, wanted map[string]any) (changed bool, err error) {
	pending := PendingSettings(wanted, plugin)
	if len(pending) == 0 {
		return false, nil
	}
	settings := map[string]any{}
	maps.Copy(settings, plugin.Settings)
	maps.Copy(settings, pending)
	return true, writeSettings(ctx, plugin, settings, nil)
}

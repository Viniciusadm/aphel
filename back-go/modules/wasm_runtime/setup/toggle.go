package setup

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/permissions"
	"aphel/preferences"
	"aphel/secrets"
	"aphel/tenant"
)

var secretOwners = []string{"plugin", "plugin_tls", "plugin_http", "plugin_signing"}

func Toggle(ctx context.Context, key string, enabled bool, consent Consent) (*store.Installed, error) {
	plugin, err := Installed(ctx, key)
	if err != nil || plugin.Enabled == enabled {
		return plugin, err
	}
	if enabled {
		err = activate(ctx, plugin.Manifest, consent)
	} else {
		err = CheckDependents(ctx, key, nil)
	}
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	event := "plugin.enabled"
	if !enabled {
		event = "plugin.disabled"
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := store.SetEnabled(ctx, tx, key, enabled); err != nil {
			return err
		}
		if err := permissions.SetActive(ctx, tx, permissionsOwner(key), enabled); err != nil {
			return err
		}
		if err := setActive(ctx, tx, plugin.Manifest, enabled); err != nil {
			return err
		}
		return Record(ctx, tx, event, key, []change.Field{{Field: "enabled", Old: !enabled, New: enabled}})
	})
	if err != nil {
		return nil, err
	}
	if !enabled {
		ReleaseAll(ctx, key)
	}
	return Installed(ctx, key)
}

func activate(ctx context.Context, plugin *manifest.Manifest, consent Consent) error {
	if err := admitted(plugin, consent.WebVersion); err != nil {
		return err
	}
	if err := CheckDependencies(ctx, plugin, nil, nil); err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	conflicts, err := Conflicts(ctx, db, plugin)
	if err != nil {
		return err
	}
	if err := Acknowledged(conflicts, consent.Conflicts); err != nil {
		return err
	}
	plans, err := PlanHolding(ctx, plugin)
	if err != nil {
		return err
	}
	if err := Unblocked(plans); err != nil {
		return err
	}
	_, err = Hold(ctx, plugin)
	return err
}

func Uninstall(ctx context.Context, key string, purge bool) error {
	plugin, err := Installed(ctx, key)
	if err != nil {
		return err
	}
	if err := CheckDependents(ctx, key, nil); err != nil {
		return err
	}
	ReleaseAll(ctx, key)
	if purge {
		if err := Purge(ctx, plugin.Manifest); err != nil {
			return err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if !purge {
			if err := setActive(ctx, tx, plugin.Manifest, false); err != nil {
				return err
			}
		}
		if err := store.Delete(ctx, tx, key); err != nil {
			return err
		}
		if err := preferences.ForgetInterface(ctx, tx, key); err != nil {
			return err
		}
		if err := permissions.Remove(ctx, tx, permissionsOwner(key)); err != nil {
			return err
		}
		for _, owner := range secretOwners {
			if err := secrets.RemoveOwner(ctx, tx, owner, key); err != nil {
				return err
			}
		}
		return Record(ctx, tx, "plugin.uninstalled", key, []change.Field{{Field: "version", Old: plugin.Version}})
	})
}

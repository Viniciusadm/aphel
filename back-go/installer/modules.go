package installer

import (
	"context"
	"log/slog"
	"slices"

	"aphel/change"
	"aphel/database"
	"aphel/httpapi"
	"aphel/modadmin"
	"aphel/module"
)

type Restoration httpapi.Handler

func Usable(app *module.App, selected []string) (modules []*modadmin.Prepared, left []string, err error) {
	usable := []string{}
	for _, key := range slices.Compact(slices.Sorted(slices.Values(selected))) {
		needed, err := required(app, []string{key})
		if err != nil {
			left = append(left, key)
			continue
		}
		complete := true
		for one := range needed {
			declared, _ := app.Module(one)
			complete = complete && !modadmin.Unconfigured(declared)
		}
		if complete {
			usable = append(usable, key)
		} else {
			left = append(left, key)
		}
	}
	modules, err = prepare(app, usable, nil)
	return modules, left, err
}

func Enable(ctx context.Context, tx *database.Tx, app *module.App, modules []*modadmin.Prepared) error {
	for _, declared := range app.Modules() {
		if declared.Required || slices.ContainsFunc(modules, func(chosen *modadmin.Prepared) bool { return chosen.Module.Key == declared.Key }) {
			continue
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO installed_modules (module_key, enabled, settings, installed_version) VALUES (?, FALSE, JSON_OBJECT(), ?) ON DUPLICATE KEY UPDATE enabled = FALSE",
			declared.Key, declared.Release())
		if err != nil {
			return err
		}
	}
	for _, prepared := range modules {
		written, err := database.JSON(prepared.Values)
		if err != nil {
			return err
		}
		_, err = database.Exec(ctx, tx, "INSERT INTO installed_modules (module_key, enabled, settings, installed_version, enabled_at) VALUES (?, TRUE, ?, ?, CURRENT_TIMESTAMP(6)) "+
			"ON DUPLICATE KEY UPDATE enabled = TRUE, settings = VALUES(settings), installed_version = VALUES(installed_version), enabled_at = VALUES(enabled_at)",
			prepared.Module.Key, written, prepared.Module.Release())
		if err != nil {
			return err
		}
		if err := prepared.StoreSecrets(ctx, tx); err != nil {
			return err
		}
		if prepared.Module.Required {
			continue
		}
		if err := change.Record(ctx, tx, enabledEvent(prepared)); err != nil {
			return err
		}
	}
	return nil
}

func Start(ctx context.Context, modules []*modadmin.Prepared) {
	for _, prepared := range modules {
		if prepared.Module.Required || prepared.Module.Lifecycle.Enabled == nil {
			continue
		}
		if err := prepared.Module.Lifecycle.Enabled(ctx); err != nil {
			slog.ErrorContext(ctx, "on_enable failed", "module", prepared.Module.Key, "error", err)
		}
	}
}

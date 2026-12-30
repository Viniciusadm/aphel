package wasm_runtime

import (
	"context"
	"encoding/json"

	"aphel/modadmin"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/setup"
	"aphel/modules/wasm_runtime/store"
)

type manager struct{}

var _ modadmin.PluginManager = manager{}

func (manager) Plugins(ctx context.Context) (any, error) { return listPlugins(ctx) }

func (manager) Readiness(ctx context.Context) (any, error) { return catalog.Ready(ctx), nil }

func (manager) BackendErrors(ctx context.Context) ([]string, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	return current.Failing(), nil
}

func requested(wanted modadmin.PluginPackage) *setup.Request {
	return &setup.Request{
		Content: wanted.Content, Presets: wanted.RolePresets, DryRun: wanted.DryRun,
		Consent: setup.Consent{Conflicts: wanted.AcknowledgeConflicts, WebVersion: wanted.AcknowledgeWebVersion},
	}
}

func finished(done *setup.Outcome, err error) (*modadmin.InstalledPlugin, error) {
	if err != nil {
		return nil, err
	}
	return &modadmin.InstalledPlugin{Status: done.Status, Installed: done.Changed, Key: done.Key, Version: done.Version, Body: done.Body}, nil
}

func (manager) InstallPlugin(ctx context.Context, wanted modadmin.PluginPackage) (*modadmin.InstalledPlugin, error) {
	return finished(setup.InstallPackage(ctx, requested(wanted)))
}

func (manager) InstallPack(ctx context.Context, wanted modadmin.PluginPackage) (*modadmin.InstalledPlugin, error) {
	return finished(setup.InstallPack(ctx, requested(wanted)))
}

func viewed(ctx context.Context) func(*store.Installed, error) (any, error) {
	return func(plugin *store.Installed, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return setup.DescribeOne(ctx, plugin)
	}
}

func (manager) TogglePlugin(ctx context.Context, key string, wanted modadmin.PluginToggle) (any, error) {
	return viewed(ctx)(setup.Toggle(ctx, key, wanted.Enabled, setup.Consent{Conflicts: wanted.AcknowledgeConflicts, WebVersion: wanted.AcknowledgeWebVersion}))
}

func (manager) UninstallPlugin(ctx context.Context, key string, purge bool) error {
	return setup.Uninstall(ctx, key, purge)
}

func (manager) ReapplyGrants(ctx context.Context, key string) (any, error) {
	return viewed(ctx)(setup.ReapplyGrants(ctx, key))
}

func (manager) PluginSettings(ctx context.Context, key string) (any, error) {
	plugin, err := setup.Installed(ctx, key)
	if err != nil {
		return nil, err
	}
	return setup.Settings(ctx, plugin)
}

func (manager) ConfigurePlugin(ctx context.Context, key string, written map[string]json.RawMessage) (any, error) {
	plugin, err := setup.Installed(ctx, key)
	if err != nil {
		return nil, err
	}
	values, err := settingValues(written)
	if err != nil {
		return nil, err
	}
	return viewed(ctx)(setup.Configure(ctx, plugin, values))
}

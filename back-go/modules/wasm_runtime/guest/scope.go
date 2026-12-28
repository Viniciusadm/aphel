package guest

import (
	"context"

	"aphel/access"
	"aphel/authority"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
)

const codeOwnerInactive = "plugin_owner_inactive"

func narrowed(ctx context.Context, plugin *catalog.Plugin, scope *access.Scope) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	if scope.Everything() {
		scope = scope.Extended(ownPermissions(plugin))
	}
	return scope.NarrowedFrom(app.Catalog(), plugin.Manifest.Allows), nil
}

func ownPermissions(plugin *catalog.Plugin) []access.Definition {
	known := plugin.Manifest
	keys := known.EntityPermissions()
	for _, declared := range known.Permissions {
		keys = append(keys, declared.Key)
	}
	keys = append(append(keys, known.Requires...), known.OptionalRequires...)
	var own []access.Definition
	for _, key := range keys {
		if permission := access.Permission(key); permission.Valid() {
			own = append(own, access.Definition{Permission: permission})
		}
	}
	return own
}

func installerScope(ctx context.Context, plugin *catalog.Plugin) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	var scope *access.Scope
	if plugin.InstalledBy != nil {
		if scope, err = app.LoadScope(ctx, *plugin.InstalledBy); err != nil {
			return nil, err
		}
	}
	if scope == nil {
		return nil, fault.Newf(fault.Unavailable, codeOwnerInactive,
			"the plugin %s acts with the permissions of whoever installed it, who is no longer an active member; an administrator must reinstall it", plugin.Key)
	}
	scope, err = narrowed(ctx, plugin, scope)
	if err != nil {
		return nil, err
	}
	return scope.ActingAs(access.PluginService, plugin.Key), nil
}

func ScopeFor(ctx context.Context, plugin *catalog.Plugin) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if scope.IsSystem() {
		return installerScope(ctx, plugin)
	}
	return narrowed(ctx, plugin, scope)
}

func Delegated(ctx context.Context, plugin *catalog.Plugin, given *authority.Authority) (*access.Scope, error) {
	scope, err := given.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope.Narrowed(app.Catalog(), plugin.Manifest.Allows).ActingAs(access.PluginService, plugin.Key), nil
}

func effective(ctx context.Context) ([]string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for _, grant := range scope.Grants(app.Catalog()) {
		keys = append(keys, string(grant.Permission))
	}
	return sortedKeys(keys), nil
}

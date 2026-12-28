package modadmin

import (
	"context"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/fault"
	"aphel/migrate"
	"aphel/module"
	"aphel/tenant"
)

func Enable(ctx context.Context, key string) (*View, error) {
	view, err := managed(ctx, key)
	if err != nil {
		return nil, err
	}
	for _, dependency := range view.Dependencies {
		if !dependency.Enabled {
			return nil, fault.Newf(fault.Conflict, "module_dependency_disabled", "enable the module %s first", dependency.Key)
		}
	}
	if view.Enabled && !view.UpdateAvailable {
		return view, nil
	}
	if view.HeldBy != nil {
		return nil, fault.Newf(fault.Conflict, "module_held_by_extension", "this module is kept disabled by %s", *view.HeldBy)
	}
	if absent := missing(view.declared.Settings, view.storedSettings(), view.Secrets); len(absent) > 0 {
		refused := fault.Fields("configure the required settings before enabling the module", absent...)
		refused.Code = "module_settings_required"
		return nil, refused
	}
	kept := view.current()
	previous, changes := kept.Version, []change.Field{{Field: "enabled", Old: false, New: true}}
	if view.UpdateAvailable {
		changes = []change.Field{{Field: "installed_version", Old: previous, New: view.Version}}
	}
	kept.Enabled, kept.EnabledAt, kept.Version = true, &kept.UpdatedAt, view.Version
	payload := map[string]any{"key": key, "version": view.Version, "previous_version": previous}
	if err := kept.save(ctx, "module.enabled", payload, changes); err != nil {
		return nil, err
	}
	module.Changed(ctx)
	if err := Started(ctx, view.declared); err != nil {
		slog.ErrorContext(ctx, "on_enable failed", "module", key, "error", err)
	}
	return Find(ctx, key)
}

func Started(ctx context.Context, declared module.Module) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if err := migrate.Grant(ctx, db, declared); err != nil || declared.Lifecycle.Enabled == nil {
		return err
	}
	return declared.Lifecycle.Enabled(ctx)
}

func Disable(ctx context.Context, key string) (*View, error) {
	view, err := managed(ctx, key)
	if err != nil {
		return nil, err
	}
	switch {
	case view.Required:
		return nil, fault.New(fault.Conflict, "module_required", "this module is required by this build and cannot be disabled")
	case !view.Enabled:
		return view, nil
	case len(view.EnabledDependents) > 0:
		return nil, fault.New(fault.Conflict, "module_required_by", "disable the dependent modules first: "+strings.Join(view.EnabledDependents, ", "))
	}
	using, err := dependents(ctx)
	if err != nil {
		return nil, err
	}
	if len(using[key]) > 0 {
		return nil, fault.New(fault.Conflict, "module_required_by_extension",
			"disable or uninstall the extensions that use this module first: "+strings.Join(using[key], ", "))
	}
	kept := view.current()
	kept.Enabled, kept.DisabledAt = false, &kept.UpdatedAt
	changes := []change.Field{{Field: "enabled", Old: true, New: false}}
	if err := kept.save(ctx, "module.disabled", map[string]any{"key": key}, changes); err != nil {
		return nil, err
	}
	module.Changed(ctx)
	if view.declared.Lifecycle.Disabled != nil {
		if err := view.declared.Lifecycle.Disabled(ctx); err != nil {
			slog.ErrorContext(ctx, "on_disable failed", "module", key, "error", err)
		}
	}
	return Find(ctx, key)
}

func managed(ctx context.Context, key string) (*View, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return Find(ctx, key)
}

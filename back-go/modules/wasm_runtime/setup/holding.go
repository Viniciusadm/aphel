package setup

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/access"
	"aphel/fault"
	"aphel/modadmin"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/tenant"
)

const (
	codeHoldBlocked = "plugin_module_conflict_blocked"
	kernel          = "kernel"
)

type HoldPlan struct {
	Module    string   `json:"module"`
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled"`
	BlockedBy []string `json:"blocked_by"`
}

func Holders(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known, err := store.Holders(ctx, db)
	held := map[string]string{}
	for _, holding := range known {
		if names := held[holding.Module]; names != "" {
			held[holding.Module] = names + ", " + holding.Holder
		} else {
			held[holding.Module] = holding.Holder
		}
	}
	return held, err
}

func Dependents(ctx context.Context) (map[string][]string, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	provides := func(operation string) bool {
		return slices.ContainsFunc(current.Plugins, func(plugin *catalog.Plugin) bool { return plugin.Manifest.ProvidedOperation(operation) != nil })
	}
	found := map[string][]string{}
	for _, declared := range app.Modules() {
		if !state.Enabled(declared.Key) {
			continue
		}
		own := moduleContracts(app, []string{declared.Key})
		others := moduleContracts(app, slices.DeleteFunc(slices.Clone(state.Modules), func(key string) bool { return key == declared.Key }))
		for _, plugin := range current.Plugins {
			others = append(others, plugin.Manifest.Provides.Contracts...)
		}
		for _, plugin := range current.Plugins {
			needsContract := slices.ContainsFunc(plugin.Manifest.Uses.Required, func(wanted string) bool {
				return slices.Contains(own, wanted) && !slices.Contains(others, wanted)
			})
			if needsContract || needsModule(app, plugin.Manifest, declared.Key, provides) {
				found[declared.Key] = append(found[declared.Key], plugin.Manifest.Name)
			}
		}
	}
	return found, nil
}

func needsModule(app *module.App, plugin *manifest.Manifest, key string, provided func(operation string) bool) bool {
	return slices.ContainsFunc(plugin.Requires, func(required string) bool { return app.Owner(access.Permission(required)) == key }) ||
		slices.ContainsFunc(plugin.Operations, func(operation string) bool {
			return strings.HasPrefix(operation, key+".") && !provided(operation)
		})
}

func HeldModules(app *module.App, plugin *manifest.Manifest) []string {
	var held []string
	for _, declared := range app.Modules() {
		if declared.Key != kernel && slices.ContainsFunc(declared.Contracts, func(contract module.Contract) bool {
			return slices.Contains(plugin.Provides.Contracts, contract.Requirement())
		}) {
			held = append(held, declared.Key)
		}
	}
	slices.Sort(held)
	return held
}

func PlanHolding(ctx context.Context, plugin *manifest.Manifest) ([]HoldPlan, error) {
	plans := []HoldPlan{}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	replaced := HeldModules(app, plugin)
	if len(replaced) == 0 {
		return plans, nil
	}
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	installed, err := store.List(ctx, db)
	if err != nil {
		return nil, err
	}
	for _, key := range replaced {
		view, err := modadmin.Find(ctx, key)
		if err != nil {
			return nil, err
		}
		plan := HoldPlan{Module: key, Name: view.Name, Enabled: view.Enabled, BlockedBy: []string{}}
		if view.Required {
			plan.BlockedBy = append(plan.BlockedBy, view.Name+" (required)")
		}
		plan.BlockedBy = append(plan.BlockedBy, view.EnabledDependents...)
		provided := func(operation string) bool { return plugin.ProvidedOperation(operation) != nil }
		for index := range installed {
			if other := &installed[index]; other.Enabled && other.Key != plugin.Key && needsModule(app, other.Manifest, key, provided) {
				plan.BlockedBy = append(plan.BlockedBy, other.Manifest.Name)
			}
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func Unblocked(plans []HoldPlan) error {
	for _, plan := range plans {
		if len(plan.BlockedBy) > 0 {
			return fault.Newf(fault.Conflict, codeHoldBlocked, "module %s cannot be disabled while in use by %s", plan.Module, strings.Join(plan.BlockedBy, ", "))
		}
	}
	return nil
}

func Hold(ctx context.Context, plugin *manifest.Manifest) ([]string, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := heldBy(ctx, plugin.Key)
	if err != nil {
		return nil, err
	}
	replaced := HeldModules(app, plugin)
	added := []string{}
	for _, key := range replaced {
		if slices.Contains(existing, key) {
			continue
		}
		if err := holdModule(ctx, app, plugin.Key, key); err != nil {
			Release(ctx, plugin.Key, added)
			return nil, err
		}
		added = append(added, key)
	}
	Release(ctx, plugin.Key, slices.DeleteFunc(existing, func(key string) bool { return slices.Contains(replaced, key) }))
	return added, nil
}

func heldBy(ctx context.Context, plugin string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known, err := store.HeldBy(ctx, db, plugin)
	keys := make([]string, len(known))
	for index, holding := range known {
		keys[index] = holding.Module
	}
	return keys, err
}

func holdModule(ctx context.Context, app *module.App, plugin, key string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	state, err := app.State(ctx)
	if err != nil {
		return err
	}
	enabled := state.Enabled(key)
	before, err := store.EnabledBeforeOthers(ctx, db, key, plugin)
	if err != nil {
		return err
	}
	if enabled {
		if _, err := modadmin.Disable(ctx, key); err != nil {
			return err
		}
	}
	if before != nil {
		enabled = *before
	}
	return store.Hold(ctx, db, plugin, key, enabled)
}

func ReleaseAll(ctx context.Context, plugin string) {
	held, err := heldBy(ctx, plugin)
	if err != nil {
		slog.WarnContext(ctx, "could not read held modules", "plugin", plugin, "error", err)
		return
	}
	Release(ctx, plugin, held)
}

func Release(ctx context.Context, plugin string, modules []string) {
	for _, key := range modules {
		if err := release(ctx, plugin, key); err != nil {
			slog.WarnContext(ctx, "could not release module", "plugin", plugin, "module", key, "error", err)
		}
	}
}

func release(ctx context.Context, plugin, key string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	enabledBefore, remaining, err := store.Release(ctx, db, plugin, key)
	if err != nil || enabledBefore == nil || !*enabledBefore || remaining > 0 {
		return err
	}
	_, err = modadmin.Enable(ctx, key)
	return err
}

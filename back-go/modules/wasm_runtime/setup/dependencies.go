package setup

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	contract "aphel/contracts/objects"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/record"
)

const (
	codeContract   = "plugin_contract_unavailable"
	codeDependency = "plugin_dependency_unavailable"
	codeReference  = "plugin_reference_permission_required"
	codeDependents = "plugin_has_dependents"
)

func ObjectAdministration(app *module.App) string {
	for _, declared := range app.Modules() {
		if slices.ContainsFunc(declared.Extensions, func(extension any) bool { _, writes := extension.(contract.Writer); return writes }) {
			return declared.Key
		}
	}
	return ""
}

func checkAdministration(ctx context.Context, pending []string) error {
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	state, err := app.State(ctx)
	if err != nil {
		return err
	}
	administrator := ObjectAdministration(app)
	switch {
	case administrator == "":
		return fault.New(fault.Validation, codeDependency, "the plugin declares entities, but this Aphel build has no module that administers objects")
	case !state.Enabled(administrator) && !slices.Contains(pending, administrator):
		return fault.Newf(fault.Validation, codeDependency,
			"the plugin declares entities, which require enabled module %s; enable it before installing", administrator)
	}
	return nil
}

func moduleContracts(app *module.App, keys []string) []string {
	var provided []string
	for _, declared := range app.Modules() {
		if slices.Contains(keys, declared.Key) {
			for _, contract := range declared.Contracts {
				provided = append(provided, contract.Requirement())
			}
		}
	}
	return provided
}

func CheckDependencies(ctx context.Context, plugin *manifest.Manifest, pack []*manifest.Manifest, pending []string) error {
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return err
	}
	provided, err := current.Contracts(ctx, plugin.Key)
	if err != nil {
		return err
	}
	for _, other := range pack {
		if other.Key != plugin.Key {
			provided = append(provided, other.Provides.Contracts...)
		}
	}
	if unmet := plugin.Uses.Unmet(append(provided, moduleContracts(app, pending)...)); len(unmet) > 0 {
		return fault.Newf(fault.Validation, codeContract, "no enabled provider for the required contracts: %s", strings.Join(unmet, ", "))
	}
	state, err := app.State(ctx)
	if err != nil {
		return err
	}
	for _, required := range plugin.Requires {
		if owner := app.Owner(access.Permission(required)); owner != "" && !state.Enabled(owner) && !slices.Contains(pending, owner) {
			return fault.Newf(fault.Validation, codeDependency, "permission %s requires enabled module %s", required, owner)
		}
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	return (&targets{plugin, pack, registry}).check()
}

type targets struct {
	plugin   *manifest.Manifest
	pack     []*manifest.Manifest
	registry *record.Registry
}

func (t *targets) permission(target string) (access.Permission, error) {
	if slices.Contains(t.plugin.RecordTypes(), target) {
		return "", nil
	}
	needed := access.Permission(target + ".read")
	if !slices.ContainsFunc(t.pack, func(other *manifest.Manifest) bool { return slices.Contains(other.RecordTypes(), target) }) {
		entity, err := t.registry.Require(target)
		if err != nil {
			return "", err
		}
		needed = entity.Read
	}
	if t.plugin.Allows(needed) {
		return "", nil
	}
	return needed, nil
}

func (t *targets) check() error {
	for index := range t.plugin.Entities {
		for _, reference := range t.plugin.Entities[index].References {
			if reference.Target == "" {
				continue
			}
			if needed, err := t.permission(reference.Target); err != nil {
				return err
			} else if needed != "" {
				return fault.Newf(fault.Validation, codeReference, "reference %s requires %s", reference.Field, needed)
			}
		}
	}
	declared, err := declaredFields(t.plugin)
	if err != nil {
		return err
	}
	for index := range declared {
		known := &declared[index]
		if known.Type != field.Record || known.Target == nil {
			continue
		}
		if needed, err := t.permission(*known.Target); err != nil {
			return err
		} else if needed != "" {
			return fault.Newf(fault.Validation, codeReference, "field %s references %s; declare %s in requires", known.Key, *known.Target, needed)
		}
	}
	return nil
}

func CheckDependents(ctx context.Context, key string, replacement *manifest.Manifest) error {
	current, err := catalog.Current(ctx)
	if err != nil {
		return err
	}
	replaced := current.Plugin(key)
	if replaced == nil {
		return nil
	}
	base, err := current.Contracts(ctx, key)
	if err != nil {
		return err
	}
	if replacement == nil {
		replacement = &manifest.Manifest{}
	}
	change := &replacing{
		current: replaced.Manifest, next: replacement,
		others: slices.DeleteFunc(slices.Clone(current.Plugins), func(other *catalog.Plugin) bool { return other.Key == key }),
		before: slices.Concat(base, replaced.Manifest.Provides.Contracts), after: slices.Concat(base, replacement.Provides.Contracts),
	}
	var broken []string
	for _, other := range change.others {
		if change.breaks(other.Manifest) {
			broken = append(broken, other.Key)
		}
	}
	if len(broken) == 0 {
		return nil
	}
	return fault.Newf(fault.Conflict, codeDependents, "the change would break the enabled plugins: %s", strings.Join(broken, ", "))
}

type replacing struct {
	current, next *manifest.Manifest
	others        []*catalog.Plugin
	before, after []string
}

func (r *replacing) another(has func(*manifest.Manifest) bool) bool {
	return slices.ContainsFunc(r.others, func(other *catalog.Plugin) bool { return has(other.Manifest) })
}

func (r *replacing) losesOperation(key string) bool {
	return r.current.ProvidedOperation(key) != nil && r.next.ProvidedOperation(key) == nil
}

func (r *replacing) losesHook(key string) bool {
	declares := func(plugin *manifest.Manifest) bool { return plugin.DeclaredHook(key) != nil }
	return declares(r.current) && !declares(r.next) && !r.another(declares)
}

func (r *replacing) losesPoint(key string) bool {
	declares := func(plugin *manifest.Manifest) bool { return plugin.DeclaredPoint(key) != nil }
	return declares(r.current) && !declares(r.next) && !r.another(declares)
}

func (r *replacing) losesEntity(recordType string) bool {
	return slices.Contains(r.current.ExtensibleTypes(), recordType) && !slices.Contains(r.next.ExtensibleTypes(), recordType)
}

func (r *replacing) breaks(other *manifest.Manifest) bool {
	return len(other.Uses.Unmet(r.before)) == 0 && len(other.Uses.Unmet(r.after)) > 0 ||
		slices.ContainsFunc(other.Operations, r.losesOperation) ||
		slices.ContainsFunc(other.Hooks.Subscribe, func(known manifest.Subscription) bool { return r.losesHook(known.Hook) }) ||
		slices.ContainsFunc(other.Contribute, func(known manifest.Contribution) bool { return r.losesPoint(known.Point) }) ||
		slices.ContainsFunc(other.Fields, func(known manifest.ExtensionField) bool { return r.losesEntity(known.RecordType) })
}

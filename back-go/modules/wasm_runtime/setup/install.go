package setup

import (
	"context"
	"errors"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/tenant"
)

const (
	codeNotFound       = "plugin_not_found"
	codeUnacknowledged = "plugin_web_unacknowledged"
	codeBackendMissing = "plugin_backend_missing"
	codeManagement     = "plugin_management_disabled"
)

type Consent struct {
	Conflicts  bool
	WebVersion *string
}

func NotFound(key string) error {
	return fault.Newf(fault.NotFound, codeNotFound, "the plugin %s is not installed", key)
}

func Installed(ctx context.Context, key string) (*store.Installed, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := store.Find(ctx, db, key)
	if err == nil && found == nil {
		err = NotFound(key)
	}
	return found, err
}

func ManagementAllowed(ctx context.Context) error {
	current, err := tenant.From(ctx)
	if err == nil && !current.ManagesPlugins() {
		err = fault.New(fault.Forbidden, codeManagement, "plugin management is turned off for this organization; ask the platform operator to turn it on")
	}
	return err
}

func Record(ctx context.Context, tx *database.Tx, event, plugin string, changes []change.Field) error {
	tx.AfterCommit(catalog.Changed)
	if err := store.Bump(ctx, tx); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{Type: event, Payload: map[string]string{"plugin": plugin}, Changes: changes})
}

type Prepared struct {
	Package   *bundle.Package
	Previous  *store.Installed
	Conflicts []Conflict
	Holding   []HoldPlan
}

type Around struct {
	Operations []string
	Pack       []*manifest.Manifest
	Pending    []string
}

func (a *Around) member(key string) bool {
	return slices.ContainsFunc(a.Pack, func(known *manifest.Manifest) bool { return known.Key == key })
}

func (a *Around) host(app *module.App, installed *catalog.Snapshot, candidate string) *manifest.Host {
	host := &manifest.Host{
		Hooks: slices.Clone(manifest.RecordHooks), Operations: slices.Clone(a.Operations),
		KnownPermission: func(permission access.Permission) bool { return app.Owner(permission) != "" },
		Holds:           func(plugin *manifest.Manifest) []string { return HeldModules(app, plugin) },
		OperationOwner:  func(key string) string { return OperationOwner(app, key) },
		OfOtherPlugins: func(key string) bool {
			return slices.ContainsFunc(installed.Plugins, func(other *catalog.Plugin) bool {
				return other.Key != candidate && other.Manifest.ProvidedOperation(key) != nil
			})
		},
	}
	for _, declared := range app.Modules() {
		host.Modules = append(host.Modules, declared.Key)
	}
	for _, hook := range module.Declared[module.PluginHook](app) {
		host.Hooks = append(host.Hooks, hook.Key)
	}
	for _, operation := range module.Declared[*module.OperationEntry](app) {
		host.Operations = append(host.Operations, operation.Key)
	}
	offer := func(plugin *manifest.Manifest, inPack bool) {
		for _, hook := range plugin.Hooks.Declare {
			host.Hooks = append(host.Hooks, hook.Key)
		}
		if !inPack {
			for _, operation := range plugin.Provides.Operations {
				host.Operations = append(host.Operations, operation.Key)
			}
			if a.member(plugin.Key) {
				return
			}
		}
		host.Points = append(host.Points, plugin.OwnPoints()...)
		if plugin.Key != candidate {
			host.Extensible = append(host.Extensible, plugin.ExtensibleTypes()...)
		}
	}
	for _, plugin := range installed.Plugins {
		offer(plugin.Manifest, false)
	}
	for _, plugin := range a.Pack {
		offer(plugin, true)
	}
	return host
}

func hostOperations(ctx context.Context) ([]string, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	return (&Around{}).host(app, current, "").Operations, nil
}

func OperationOwner(app *module.App, key string) string {
	for _, declared := range app.Modules() {
		if slices.ContainsFunc(declared.Extensions, func(extension any) bool {
			known, operation := extension.(*module.OperationEntry)
			return operation && known.Key == key
		}) {
			return declared.Key
		}
	}
	return ""
}

func Prepare(ctx context.Context, plugin *bundle.Package, around *Around) (*Prepared, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	declared := plugin.Manifest
	if err := around.checkPackage(ctx, app, current, plugin); err != nil {
		return nil, err
	}
	prepared := &Prepared{Package: plugin}
	if prepared.Previous, err = store.Find(ctx, db, declared.Key); err != nil {
		return nil, err
	}
	if prepared.Previous != nil && prepared.Previous.Enabled {
		if err := CheckDependents(ctx, declared.Key, declared); err != nil {
			return nil, err
		}
	}
	if err := Check(ctx, declared, around.Pack, around.Pending); err != nil {
		return nil, err
	}
	if prepared.Conflicts, err = Conflicts(ctx, db, declared); err != nil {
		return nil, err
	}
	prepared.Holding, err = PlanHolding(ctx, declared)
	return prepared, err
}

func (a *Around) checkPackage(ctx context.Context, app *module.App, current *catalog.Snapshot, plugin *bundle.Package) error {
	declared := plugin.Manifest
	host := a.host(app, current, declared.Key)
	if err := declared.Check(host); err != nil {
		return err
	}
	backend := plugin.Backend()
	if backend == nil && (declared.NeedsBackend() || declared.ContributesToBackend(host.Points)) {
		return fault.New(fault.Validation, codeBackendMissing, "the plugin declares runtime callbacks but has no backend.wasm")
	}
	if backend != nil {
		if err := catalog.Compile(ctx, backend.Content); err != nil {
			return err
		}
	}
	others := slices.Clone(a.Pack)
	for _, known := range current.Plugins {
		others = append(others, known.Manifest)
	}
	return checkSite(plugin, app, others)
}

func admitted(plugin *manifest.Manifest, acknowledged *string) error {
	if plugin.Web == nil || acknowledged != nil && *acknowledged == plugin.Version {
		return nil
	}
	return fault.New(fault.Conflict, codeUnacknowledged,
		"integrated frontend code requires explicit admission for this version; send acknowledge_web_version=<manifest version> after reviewing its session-level access")
}

func (p *Prepared) Admit(consent Consent) error {
	if err := admitted(p.Package.Manifest, consent.WebVersion); err != nil {
		return err
	}
	return p.accepted(consent.Conflicts)
}

func (p *Prepared) accepted(conflicts bool) error {
	if err := Acknowledged(p.Conflicts, conflicts); err != nil {
		return err
	}
	return Unblocked(p.Holding)
}

func Installer(ctx context.Context, q database.Querier) (*string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if !scope.IsSystem() {
		return &scope.UserID, nil
	}
	found, err := store.DefaultInstaller(ctx, q)
	return &found, err
}

func (p *Prepared) Install(ctx context.Context, presets []string, pack *string) (*store.Installed, error) {
	declared := p.Package.Manifest
	enabled := p.Previous == nil || p.Previous.Enabled
	if err := Apply(ctx, declared); err != nil {
		if p.Previous == nil || !p.Previous.Enabled {
			err = errors.Join(err, deactivate(ctx, declared))
		}
		return nil, err
	}
	if err := p.save(ctx, presets, pack, enabled); err != nil {
		return nil, err
	}
	var held []string
	if enabled {
		var err error
		if held, err = Hold(ctx, declared); err != nil {
			return nil, err
		}
		catalog.Changed(ctx)
	}
	found, err := Installed(ctx, declared.Key)
	if err == nil && !found.Enabled {
		err = deactivate(ctx, found.Manifest)
	}
	if err != nil {
		Release(ctx, declared.Key, held)
		return nil, err
	}
	return found, nil
}

func (p *Prepared) save(ctx context.Context, presets []string, pack *string, enabled bool) error {
	declared := p.Package.Manifest
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var previous any
	if p.Previous != nil {
		previous = p.Previous.Version
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		installer, err := Installer(ctx, tx)
		if err != nil {
			return err
		}
		if err := store.Save(ctx, tx, p.Package, installer, pack); err != nil {
			return err
		}
		if err := RegisterPermissions(ctx, tx, declared, enabled); err != nil {
			return err
		}
		report, err := Grant(ctx, tx, declared, presets)
		if err != nil {
			return err
		}
		changes := append([]change.Field{{Field: "version", Old: previous, New: declared.Version}}, report.changes()...)
		return Record(ctx, tx, "plugin.installed", declared.Key, changes)
	})
}

func (r *GrantReport) changes() []change.Field {
	var changes []change.Field
	if len(r.Created) > 0 {
		changes = append(changes, change.Field{Field: "created_roles", New: r.Created})
	}
	if r.Granted > 0 {
		changes = append(changes, change.Field{Field: "granted_permissions", New: r.Granted})
	}
	return changes
}

func ReapplyGrants(ctx context.Context, key string) (*store.Installed, error) {
	plugin, err := Installed(ctx, key)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		report, err := Grant(ctx, tx, plugin.Manifest, nil)
		if err != nil {
			return err
		}
		return Record(ctx, tx, "plugin.grants_reapplied", key, report.changes())
	})
	if err != nil {
		return nil, err
	}
	return Installed(ctx, key)
}

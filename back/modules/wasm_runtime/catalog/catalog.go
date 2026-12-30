package catalog

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/store"
	"aphel/tenant"
)

const checkInterval = 2 * time.Second

type cache struct {
	sync.Mutex
	checked time.Time
	current *Snapshot
}

func (c *cache) usable() bool {
	return c.current != nil && time.Since(c.checked) < checkInterval
}

var catalogs = tenant.NewLocal(func() *cache { return &cache{} })

func Current(ctx context.Context) (*Snapshot, error) {
	known, err := tenant.Hold(ctx, catalogs, (*cache).usable)
	if err != nil {
		return nil, err
	}
	defer known.Unlock()
	if known.usable() {
		return known.current, nil
	}
	if err := known.refresh(ctx); err != nil {
		slog.WarnContext(ctx, "plugin catalog is unavailable", "error", err)
		return nil, fault.New(fault.Unavailable, CodeUnavailable, "the plugin catalog is not ready; retry the request")
	}
	return known.current, nil
}

func (c *cache) refresh(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	version, err := store.Version(ctx, db)
	if err != nil {
		return err
	}
	if c.current == nil || c.current.Version != version {
		loaded, err := load(ctx, db, version)
		if err != nil {
			return err
		}
		c.current = loaded
	}
	c.checked = time.Now()
	return nil
}

func load(ctx context.Context, db *database.DB, version uint64) (*Snapshot, error) {
	installed, err := store.List(ctx, db)
	if err != nil {
		return nil, err
	}
	backed, err := store.WithBackend(ctx, db)
	if err != nil {
		return nil, err
	}
	loaded := &Snapshot{Version: version}
	for index := range installed {
		known := &installed[index]
		if known.Enabled {
			loaded.Plugins = append(loaded.Plugins, &Plugin{
				Key: known.Key, Checksum: known.Checksum, Manifest: known.Manifest, Settings: known.EffectiveSettings(),
				InstalledBy: known.InstalledBy, backend: slices.Contains(backed, known.Key),
			})
		}
	}
	current, err := store.Version(ctx, db)
	if err == nil && current != version {
		err = fault.New(fault.Unavailable, CodeChanged, "the plugin catalog changed while loading; retry the request")
	}
	return loaded, err
}

func Changed(ctx context.Context) {
	if known, err := catalogs.In(ctx); err == nil {
		known.Lock()
		known.checked = time.Time{}
		known.Unlock()
	}
	module.Changed(ctx)
}

type Readiness struct {
	State    string   `json:"state"`
	Version  *uint64  `json:"version"`
	Failures []string `json:"backend_errors"`
}

func Ready(ctx context.Context) Readiness {
	current, err := Current(ctx)
	if err != nil {
		return Readiness{State: "loading", Failures: []string{}}
	}
	ready := Readiness{State: "ready", Version: &current.Version, Failures: current.Failing()}
	if len(ready.Failures) > 0 {
		ready.State = "degraded"
	}
	return ready
}

func Enabled(ctx context.Context, key string) (*Plugin, error) {
	current, err := Current(ctx)
	if err != nil {
		return nil, err
	}
	return current.Plugin(key), nil
}

type Policy struct{}

func (Policy) Reauthorize(ctx context.Context, plugin string, scope *access.Scope) (*access.Scope, error) {
	known, err := Enabled(ctx, plugin)
	if err != nil {
		return nil, err
	}
	if known == nil {
		return nil, fault.New(fault.Forbidden, CodeDisabled, "the originating plugin is disabled or uninstalled")
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope.Narrowed(app.Catalog(), known.Manifest.Allows).ActingAs(access.PluginService, plugin), nil
}

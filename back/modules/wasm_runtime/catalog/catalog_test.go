package catalog

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"aphel/access"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/module"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/tenant"
)

func declared(t *testing.T, key, more string) *manifest.Manifest {
	t.Helper()
	parsed, err := manifest.Parse("key = \"" + key + "\"\nname = \"" + key + "\"\nversion = \"1.0.0\"\napi = 1\n" + more)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func subscribing(t *testing.T, key, kind, priority string) *Plugin {
	t.Helper()
	text := "[[hooks.subscribe]]\nhook = \"record.saving\"\nrecord_types = [\"" + kind + "\"]\n" + priority
	return &Plugin{Key: key, Checksum: key, Manifest: declared(t, key, text), backend: true}
}

func keysOf(plugins []*Plugin) []string {
	keys := []string{}
	for _, known := range plugins {
		keys = append(keys, known.Key)
	}
	return keys
}

func TestSubscribersAreCalledByPriorityAndKey(t *testing.T) {
	without := subscribing(t, "broken", "deal", "")
	without.backend = false
	current := &Snapshot{Plugins: []*Plugin{
		subscribing(t, "zeta", "deal", "priority = 10\n"), subscribing(t, "beta", "deal", ""), subscribing(t, "alpha", "*", ""), subscribing(t, "notes", "note", "priority = 1\n"),
		without, {Key: "silent", Manifest: declared(t, "silent", "")},
	}}
	for one, expected := range map[[2]string][]string{
		{"record.saving", "deal"}: {"zeta", "alpha", "beta", "broken"}, {"record.saving", "task"}: {"alpha"}, {"record.deleting", "deal"}: {},
	} {
		if found := keysOf(current.Subscribers(one[0], one[1])); !slices.Equal(found, expected) {
			t.Errorf("%s of %s calls %v", one[0], one[1], found)
		}
	}
	if failing := current.Failing(); !slices.Equal(failing, []string{"broken"}) {
		t.Errorf("failing %v", failing)
	}
	if _, err := without.Backend(t.Context()); !fault.Is(err, CodeFailed) {
		t.Errorf("a plugin without its backend: %v", err)
	}
}

func TestConsumersFollowTheirPatterns(t *testing.T) {
	current := &Snapshot{Plugins: []*Plugin{
		{Key: "all", Manifest: declared(t, "all", "events = [\"deal.*\"]\n")}, {Key: "one", Manifest: declared(t, "one", "events = [\"deal.won\"]\n")}, {Key: "none", Manifest: declared(t, "none", "")},
	}}
	for event, expected := range map[string][]string{"deal.won": {"all", "one"}, "deal.lost": {"all"}, "dealer.won": {}} {
		if found := keysOf(current.Consumers(event)); !slices.Equal(found, expected) {
			t.Errorf("%s reaches %v", event, found)
		}
	}
	if len(current.Plugins) != 3 {
		t.Error("asking for the consumers changed the catalog")
	}
}

func open(t *testing.T) (context.Context, *database.DB) {
	t.Helper()
	db := databasetest.Open(t)
	app, err := module.NewApp(
		module.Module{Key: "deals", Required: true, Permissions: []access.Definition{{Permission: "deal.read"}, {Permission: "deal.update"}}, Contracts: []module.Contract{{Name: "deals", Version: "1.0"}}},
		module.Module{Key: "notes", Contracts: []module.Contract{{Name: "notes", Version: "1.0"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(t.Context(), db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		written, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Session(t.Context(), func(session *database.Session) error { return session.Script(t.Context(), string(written)) }); err != nil {
			t.Fatal(err)
		}
	}
	return module.With(tenant.With(t.Context(), tenant.New("t", db)), app), db
}

func TestTheCatalogFollowsTheInstalledPlugins(t *testing.T) {
	ctx, db := open(t)
	change := func(work func(context.Context, *database.Tx) error) {
		t.Helper()
		err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := work(ctx, tx); err != nil {
				return err
			}
			tx.AfterCommit(Changed)
			return store.Bump(ctx, tx)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	current := func() *Snapshot {
		t.Helper()
		found, err := Current(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if ready := Ready(ctx); ready.State != "ready" || len(current().Plugins) != 0 {
		t.Errorf("an empty catalog is %+v", ready)
	}
	reader := "requires = [\"deal.read\"]\n[provides]\ncontracts = [\"reader@1\"]\n"
	change(func(ctx context.Context, tx *database.Tx) error {
		if err := store.Save(ctx, tx, &bundle.Package{Manifest: declared(t, "reader", reader), Checksum: "r"}, nil, nil); err != nil {
			return err
		}
		return store.Save(ctx, tx, &bundle.Package{Manifest: declared(t, "broken", "events = [\"deal.won\"]\n"), Checksum: "b"}, nil, nil)
	})
	loaded := current()
	if found := keysOf(loaded.Plugins); !slices.Equal(found, []string{"broken", "reader"}) {
		t.Errorf("loaded %v", found)
	}
	if ready := Ready(ctx); ready.State != "degraded" || !slices.Equal(ready.Failures, []string{"broken"}) {
		t.Errorf("the catalog is %+v", ready)
	}
	Changed(ctx)
	if current() != loaded {
		t.Error("the same version was loaded again")
	}
	if provided, err := loaded.Contracts(ctx, ""); err != nil || !slices.Equal(provided, []string{"deals@1", "reader@1"}) {
		t.Errorf("provides %v, %v", provided, err)
	}
	if provided, err := loaded.Contracts(ctx, "reader"); err != nil || !slices.Equal(provided, []string{"deals@1"}) {
		t.Errorf("without the reader provides %v, %v", provided, err)
	}
	member := access.NewScope("ana", access.MemberRole, []access.Grant{{Permission: "deal.read", Reach: access.Own}, {Permission: "deal.update", Reach: access.Own}})
	narrowed, err := Policy{}.Reauthorize(ctx, "reader", member)
	if err != nil || narrowed.Plugin() != "reader" || !narrowed.Has("deal.read") || narrowed.Has("deal.update") {
		t.Errorf("the plugin acts as %+v, %v", narrowed, err)
	}
	change(func(ctx context.Context, tx *database.Tx) error { return store.SetEnabled(ctx, tx, "reader", false) })
	if _, err := (Policy{}).Reauthorize(ctx, "reader", member); !fault.Is(err, CodeDisabled) {
		t.Errorf("a disabled plugin: %v", err)
	}
}

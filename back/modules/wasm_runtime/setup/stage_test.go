package setup_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"aphel/access"
	"aphel/core"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/modadmin"
	"aphel/module"
	"aphel/modules/objects"
	"aphel/modules/wasm_runtime"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/setup"
	"aphel/tenant"
)

const (
	root    = "00000000-0000-4000-8000-00000000000a"
	records = "INSERT INTO organization_settings (id, name) VALUES (1, 'Library');" +
		"INSERT INTO roles (id, `key`, name, is_system) VALUES ('admin', 'admin', 'Admin', TRUE), ('manager', 'manager', 'Manager', TRUE), ('member', 'member', 'Member', TRUE);" +
		"INSERT INTO users (id, email, display_name, role_id) VALUES ('" + root + "', 'root@x', 'Root', 'admin');"
)

type stage struct {
	*testing.T
	db  *database.DB
	ctx context.Context
}

func open(t *testing.T) *stage {
	t.Helper()
	db := databasetest.Open(t)
	runtime := wasm_runtime.Module
	runtime.Migrations = slices.Clone(runtime.Migrations)
	for index := range runtime.Migrations {
		written, err := os.ReadFile(filepath.Join("../migrations", runtime.Migrations[index].File))
		if err != nil {
			t.Fatal(err)
		}
		runtime.Migrations[index].SQL = string(written)
	}
	app, err := module.NewApp(core.Module, runtime, objects.Module,
		module.Module{Key: "notes", Name: "Notes", Contracts: []module.Contract{{Name: "notes", Version: "1.0"}}, Permissions: []access.Definition{{Permission: "note.read"}}},
		module.Module{Key: "tasks", Name: "Tasks", Requires: []string{"notes"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.With(tenant.With(t.Context(), tenant.New("t", db)), app)
	if err := migrate.Run(ctx, db, app); err != nil {
		t.Fatal(err)
	}
	s := &stage{t, db, access.With(ctx, access.NewFullScope(root, access.AdminRole))}
	s.must(db.Session(ctx, func(session *database.Session) error { return session.Script(ctx, records) }))
	module.Changed(ctx)
	return s
}

func (s *stage) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *stage) refused(situation string, err error, code string) {
	s.Helper()
	if !fault.Is(err, code) {
		s.Errorf("%s: got %v, expected %s", situation, err, code)
	}
}

func (s *stage) values(statement string, arguments ...any) []string {
	s.Helper()
	found, err := database.All(s.ctx, s.db, database.Value[string], statement, arguments...)
	s.must(err)
	return found
}

func (s *stage) enabled(key string) bool {
	s.Helper()
	view, err := modadmin.Find(s.ctx, key)
	s.must(err)
	return view.Enabled
}

func (s *stage) installed() []string {
	s.Helper()
	current, err := catalog.Current(s.ctx)
	s.must(err)
	keys := []string{}
	for _, known := range current.Plugins {
		keys = append(keys, known.Key)
	}
	return keys
}

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var written bytes.Buffer
	archive := zip.NewWriter(&written)
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		entry.Write([]byte(content))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return written.Bytes()
}

func plugin(t *testing.T, key, version, more string) []byte {
	t.Helper()
	text := fmt.Sprintf("key = %q\nname = %q\nversion = %q\napi = 1\n%s", key, key, version, more)
	return zipped(t, map[string]string{bundle.ManifestFile: text, "web/index.js": "export{}"})
}

func (s *stage) try(key, version, more string, consent setup.Consent, presets ...string) error {
	s.Helper()
	_, err := setup.InstallPackage(s.ctx, &setup.Request{Content: plugin(s.T, key, version, more), Presets: presets, Consent: consent})
	return err
}

func (s *stage) install(key, version, more string, presets ...string) {
	s.Helper()
	s.must(s.try(key, version, more, setup.Consent{}, presets...))
}

func (s *stage) remove(keys ...string) {
	s.Helper()
	for _, key := range keys {
		s.must(setup.Uninstall(s.ctx, key, true))
	}
}

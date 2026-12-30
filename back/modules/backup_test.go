package modules

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"aphel/access"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/installer"
	"aphel/migrate"
	"aphel/module"
	"aphel/objects"
	"aphel/tenant"
)

const (
	used = "INSERT INTO custom_objects (id, `key`, label_singular, label_plural, is_active, position) VALUES ('00000000-0000-4000-8000-0000000000c1', 'contract', 'Contract', 'Contracts', TRUE, 1);" +
		"INSERT INTO field_definitions (id, record_type, `key`, label, field_type) VALUES ('00000000-0000-4000-8000-0000000000f1', 'custom.contract', 'name', 'Name', 'text');" +
		"INSERT INTO custom_records (id, object_id, title) VALUES ('00000000-0000-4000-8000-0000000000d1', '00000000-0000-4000-8000-0000000000c1', 'Alfa');" +
		"INSERT INTO roles (id, `key`, name) VALUES ('00000000-0000-4000-8000-0000000000e1', 'contracts', 'Contracts');" +
		"INSERT INTO role_permissions (role_id, permission, scope) VALUES ('00000000-0000-4000-8000-0000000000e1', 'custom.contract.read', 'team');" +
		"DELETE g FROM role_permissions g JOIN roles r ON r.id = g.role_id WHERE r.`key` = 'manager' AND g.permission = 'people.delete';" +
		"INSERT INTO task_types (id, `key`, name, icon, color, is_system, is_active, position) VALUES ('00000000-0000-4000-8000-0000000000a1', 'call', 'Call', 'phone', '#112233', TRUE, TRUE, 0), " +
		"('00000000-0000-4000-8000-0000000000a2', 'old', 'Old', 'phone', '#112233', FALSE, FALSE, 1);" +
		"INSERT INTO teams (id, name, parent_team_id) VALUES ('00000000-0000-4000-8000-0000000000b1', 'Sales', NULL), ('00000000-0000-4000-8000-0000000000b2', 'Presales', '00000000-0000-4000-8000-0000000000b1');" +
		"INSERT INTO tasks (id, title, activity_type_id) VALUES ('00000000-0000-4000-8000-000000000091', 'Ring', '00000000-0000-4000-8000-0000000000a1'), ('00000000-0000-4000-8000-000000000092', 'Past', '00000000-0000-4000-8000-0000000000a2');"
	installed = "SELECT module_key FROM installed_modules WHERE enabled ORDER BY module_key"
)

type instance struct {
	*testing.T
	db  *database.DB
	ctx context.Context
}

func fresh(t *testing.T) *instance {
	t.Helper()
	db := databasetest.Open(t)
	app, err := module.NewApp(All()...)
	if err != nil {
		t.Fatal(err)
	}
	ctx := access.With(module.With(tenant.With(t.Context(), tenant.New("t", db)), app), access.System())
	if err := migrate.Run(ctx, db, app); err != nil {
		t.Fatal(err)
	}
	return &instance{t, db, ctx}
}

func (i *instance) values(statement string) []string {
	i.Helper()
	found, err := database.All(i.ctx, i.db, database.Value[string], statement)
	if err != nil {
		i.Fatal(err)
	}
	return found
}

func (i *instance) holds(statement string, expected ...string) {
	i.Helper()
	if found := i.values(statement); !slices.Equal(found, expected) {
		i.Errorf("%s\ngave %q instead of %q", statement, found, expected)
	}
}

func backup(t *testing.T) string {
	source := fresh(t)
	_, err := installer.Install(source.ctx, installer.Request{
		Organization: "Origin", Timezone: "America/Sao_Paulo", Currency: "BRL", Locale: "pt-BR", AdminName: "Ana", AdminEmail: "ana@origin.test", Password: "a-long-password-1",
		Modules: []string{"config_packages", "org_export", "objects", "tasks", "people"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := source.db.Session(source.ctx, func(session *database.Session) error { return session.Script(source.ctx, used) }); err != nil {
		t.Fatal(err)
	}
	objects.Changed(source.ctx)
	exporters, err := module.AllExtensions[interface {
		ExportOrganization(ctx context.Context, path string) error
	}](source.ctx)
	if err != nil || len(exporters) != 1 {
		t.Fatal(len(exporters), err)
	}
	path := filepath.Join(t.TempDir(), "backup.zip")
	if err := exporters[0].ExportOrganization(source.ctx, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func rewritten(t *testing.T, path, name string, alter func(map[string]any)) string {
	t.Helper()
	opened, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	var written bytes.Buffer
	target := zip.NewWriter(&written)
	for _, file := range opened.File {
		content, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		read, err := io.ReadAll(content)
		content.Close()
		if err != nil {
			t.Fatal(err)
		}
		if file.Name == name {
			document := map[string]any{}
			if err := json.Unmarshal(read, &document); err != nil {
				t.Fatal(err)
			}
			alter(document)
			read, _ = json.Marshal(document)
		}
		entry, err := target.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		entry.Write(read)
	}
	target.Close()
	altered := filepath.Join(t.TempDir(), "altered.zip")
	if err := os.WriteFile(altered, written.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return altered
}

func (i *instance) restore(path string) error {
	i.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		i.Fatal(err)
	}
	var form bytes.Buffer
	parts := multipart.NewWriter(&form)
	part, _ := parts.CreateFormFile("file", "backup.zip")
	part.Write(content)
	parts.Close()
	request := httptest.NewRequest("POST", "/installer/restore", &form).WithContext(i.ctx)
	request.Header.Set("Content-Type", parts.FormDataContentType())
	restorations, err := module.AllExtensions[installer.Restoration](i.ctx)
	if err != nil || len(restorations) != 1 {
		i.Fatal(len(restorations), err)
	}
	return restorations[0](httptest.NewRecorder(), request)
}

func TestABackupIsRestoredIntoAFreshInstallation(t *testing.T) {
	path := backup(t)
	archives := map[string]string{
		"written by this server":     path,
		"without the modules listed": rewritten(t, path, "manifest.json", func(content map[string]any) { delete(content, "modules") }),
	}
	for name, archive := range archives {
		t.Run(name, func(t *testing.T) {
			target := fresh(t)
			if err := target.restore(archive); err != nil {
				t.Fatal(err)
			}
			if enabled := target.values(installed); !slices.Contains(enabled, "tasks") || !slices.Contains(enabled, "config_packages") || slices.Contains(enabled, "deals") {
				t.Errorf("enabled %q", enabled)
			}
			target.holds("SELECT title FROM custom_records", "Alfa")
			target.holds("SELECT CONCAT(r.`key`, ' ', g.permission, ' ', g.scope) FROM role_permissions g JOIN roles r ON r.id = g.role_id WHERE g.permission = 'custom.contract.read'", "contracts custom.contract.read team")
			target.holds("SELECT r.`key` FROM role_permissions g JOIN roles r ON r.id = g.role_id WHERE r.`key` = 'manager' AND g.permission = 'people.delete'")
			target.holds("SELECT CONCAT(`key`, ' ', is_active) FROM task_types ORDER BY `key`", "call 1", "old 0")
			target.holds("SELECT CONCAT(t.title, ' ', k.`key`) FROM tasks t JOIN task_types k ON k.id = t.activity_type_id ORDER BY t.id", "Ring call", "Past old")
			target.holds("SELECT CONCAT(t.name, ' ', COALESCE(p.name, '-')) FROM teams t LEFT JOIN teams p ON p.id = t.parent_team_id ORDER BY t.name", "Presales Sales", "Sales -")
		})
	}
	t.Run("a failure leaves nothing enabled", func(t *testing.T) { failedRestoreLeavesNothingEnabled(t, path) })
}

func failedRestoreLeavesNothingEnabled(t *testing.T, path string) {
	target := fresh(t)
	before := target.values(installed)
	if err := target.db.Session(target.ctx, func(session *database.Session) error {
		return session.Script(target.ctx, "CREATE TRIGGER refuse BEFORE INSERT ON tasks FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'refused'")
	}); err != nil {
		t.Fatal(err)
	}
	if err := target.restore(path); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
	target.holds(installed, before...)
	target.holds("SELECT name FROM organization_settings")
	target.holds("SELECT email FROM users")
	target.holds("SELECT `key` FROM task_types")
	target.holds("SELECT `key` FROM roles")
	if err := target.db.Session(target.ctx, func(session *database.Session) error { return session.Script(target.ctx, "DROP TRIGGER refuse") }); err != nil {
		t.Fatal(err)
	}
	if err := target.restore(path); err != nil {
		t.Fatal(err)
	}
	target.holds("SELECT name FROM organization_settings", "Origin")
}

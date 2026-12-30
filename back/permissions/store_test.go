package permissions_test

import (
	"context"
	"maps"
	"testing"

	"aphel/access"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/permissions"
)

const (
	plugin = "plugin:probe"
	roles  = "INSERT INTO roles (id, `key`, name, is_system) VALUES ('m', 'manager', 'Manager', TRUE), ('c', 'custom', 'Custom', FALSE);" +
		"INSERT INTO role_permissions (role_id, permission, scope) VALUES ('c', 'people.read', 'own')"
)

type stage struct {
	*testing.T
	db *database.DB
}

func (s *stage) apply(work func(ctx context.Context, tx *database.Tx) error) error {
	return s.db.Transaction(s.Context(), func(ctx context.Context, tx *database.Tx) error { return work(s.Context(), tx) })
}

func (s *stage) replace(owner string, active bool, wanted ...permissions.Registration) error {
	return s.apply(func(ctx context.Context, tx *database.Tx) error {
		return permissions.Replace(ctx, tx, owner, wanted, active)
	})
}

func (s *stage) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *stage) expect(situation string, wanted map[string]string) {
	s.Helper()
	held, err := database.Pairs(s.Context(), s.db, "SELECT CONCAT(role_id, ' ', permission), scope FROM role_permissions WHERE permission <> 'people.read'")
	if err != nil || !maps.Equal(held, wanted) {
		s.Errorf("%s: the roles hold %v, %v", situation, held, err)
	}
}

func (s *stage) active() (found []access.Definition) {
	s.Helper()
	found, err := permissions.Active(s.Context(), s.db)
	s.must(err)
	return found
}

func open(t *testing.T) *stage {
	db := databasetest.Open(t)
	s := &stage{t, db}
	s.must(migrate.Apply(t.Context(), db, migrate.Kernel))
	s.must(db.Session(t.Context(), func(session *database.Session) error { return session.Script(t.Context(), roles) }))
	return s
}

func TestPermissionsRegisteredByAPlugin(t *testing.T) {
	s := open(t)
	read := permissions.Registration{Permission: "probe.read", Label: "Read", Roles: []string{"manager", "unknown"}, Needs: []string{"people.read", "Not valid"}}
	follower := permissions.Registration{Permission: "probe.look", Follows: []string{"people.read"}}
	s.must(s.replace(plugin, true, read, follower))
	granted := map[string]string{"m probe.read": "organization", "c probe.look": "own"}
	s.expect("the first installation", granted)
	if found := s.active(); len(found) != 2 || found[1].Permission != "probe.read" || len(found[1].Needs) != 1 || !found[1].RecordScoped {
		t.Errorf("active %+v", found)
	}

	_, err := database.Exec(t.Context(), s.db, "DELETE FROM role_permissions WHERE permission = 'probe.read'")
	s.must(err)
	s.must(s.replace(plugin, true, read, follower))
	s.expect("an upgrade after an administrator took a permission away", map[string]string{"c probe.look": "own"})

	renamed := permissions.Registration{Permission: "probe.view", Replaces: []string{"probe.look"}}
	s.must(s.replace(plugin, true, read, renamed))
	s.expect("a renamed permission", map[string]string{"c probe.view": "own"})

	if err := s.replace("plugin:other", true, permissions.Registration{Permission: "other.read", Roles: []string{"manager"}}, read); !fault.Is(err, "permission_already_registered") {
		t.Errorf("another plugin took the permission: %v", err)
	}
	s.expect("the refused plugin", map[string]string{"c probe.view": "own"})

	s.must(s.apply(func(ctx context.Context, tx *database.Tx) error { return permissions.SetActive(ctx, tx, plugin, false) }))
	if found := s.active(); len(found) != 0 {
		t.Errorf("a disabled plugin still offers %+v", found)
	}
	s.expect("a disabled plugin", map[string]string{"c probe.view": "own"})

	s.must(s.apply(func(ctx context.Context, tx *database.Tx) error { return permissions.Remove(ctx, tx, plugin) }))
	s.expect("a removed plugin", map[string]string{})
	if held, err := database.Exists(t.Context(), s.db, "SELECT 1 FROM role_permissions WHERE permission = 'people.read'"); err != nil || !held {
		t.Errorf("the permission of a module was lost: %v", err)
	}
}

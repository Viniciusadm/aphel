package administration

import (
	"context"
	"testing"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/module"
	"aphel/tenant"
)

const setup = "INSERT INTO organization_settings (id, name) VALUES (1, 'Library');" +
	"INSERT INTO roles (id, `key`, name, is_system) VALUES ('admin', 'admin', 'Admin', TRUE), ('manager', 'manager', 'Manager', TRUE), ('member', 'member', 'Member', TRUE);" +
	"INSERT INTO users (id, email, display_name, status, role_id) VALUES ('root', 'root@library.test', 'Root', 'deactivated', 'member');"

type stage struct {
	*testing.T
	db  *database.DB
	ctx context.Context
}

func open(t *testing.T) *stage {
	t.Helper()
	db := databasetest.Open(t)
	app, err := module.NewApp(
		module.Module{Key: "kernel", Required: true, Permissions: []access.Definition{{Permission: access.SettingsManage}, {Permission: access.UsersManage}, {Permission: "book.read", RecordScoped: true}}},
		module.Module{Key: "letters", Permissions: []access.Definition{{Permission: "letter.read", RecordScoped: true}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.With(tenant.With(t.Context(), tenant.New("t", db)), app)
	if err := migrate.Apply(ctx, db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	s := &stage{t, db, access.With(ctx, access.NewFullScope("root", access.AdminRole))}
	s.run(setup)
	return s
}

func (s *stage) in(t *testing.T) *stage { return &stage{t, s.db, s.ctx} }

func (s *stage) run(statements string) {
	s.Helper()
	if err := s.db.Session(s.ctx, func(session *database.Session) error { return session.Script(s.ctx, statements) }); err != nil {
		s.Fatal(err)
	}
}

func (s *stage) as(role string, permissions ...access.Permission) context.Context {
	var grants []access.Grant
	for _, permission := range permissions {
		grants = append(grants, access.Grant{Permission: permission, Reach: access.Organization})
	}
	return access.With(s.ctx, access.NewScope("someone", role, grants))
}

func (s *stage) user(name, status, role string) string {
	s.Helper()
	id := clock.NewID()
	if _, err := database.Exec(s.ctx, s.db, "INSERT INTO users (id, email, password_hash, display_name, status, role_id) VALUES (?, ?, '', ?, ?, ?)",
		id, name+"@library.test", name, status, role); err != nil {
		s.Fatal(err)
	}
	return id
}

func (s *stage) values(statement string, arguments ...any) []string {
	s.Helper()
	found, err := database.All(s.ctx, s.db, database.Value[string], statement, arguments...)
	if err != nil {
		s.Fatal(err)
	}
	return found
}

func (s *stage) events(id string) []string {
	s.Helper()
	return s.values("SELECT event_type FROM domain_events WHERE record_id = ? ORDER BY occurred_at", id)
}

func (s *stage) refused(situation string, err error, code string) {
	s.Helper()
	if !fault.Is(err, code) {
		s.Errorf("%s: got %v, expected %s", situation, err, code)
	}
}

func (s *stage) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func fieldsOf(err error) []string {
	fields := []string{}
	if err == nil {
		return fields
	}
	for _, problem := range fault.From(err).Fields {
		fields = append(fields, problem.Field)
	}
	return fields
}

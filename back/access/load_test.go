package access_test

import (
	"slices"
	"strings"
	"testing"

	"aphel/access"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/migrate"
)

const people = "INSERT INTO roles (id, `key`, name, is_system) VALUES ('r-admin', 'admin', 'Admin', TRUE), ('r-own', 'admin2', 'Custom', FALSE), ('r-more', 'more', 'More', FALSE), ('r-bad', 'bad', 'Bad', FALSE);" +
	"INSERT INTO role_permissions (role_id, permission, scope) VALUES ('r-own', 'people.read', 'own'), ('r-own', 'off.read', 'team'), ('r-more', 'people.read', 'team'), ('r-more', 'deals.read', 'organization'), ('r-bad', 'people.read', 'galaxy');" +
	"INSERT INTO users (id, email, password_hash, display_name, status, role_id) VALUES ('ana', 'ana@x', '', 'Ana', 'active', 'r-own'), ('bia', 'bia@x', '', 'Bia', 'active', 'r-admin'), ('leo', 'leo@x', '', 'Leo', 'deactivated', 'r-own'), ('eva', 'eva@x', '', 'Eva', 'active', 'r-bad');" +
	"INSERT INTO user_additional_roles (user_id, role_id) VALUES ('ana', 'r-more');" +
	"INSERT INTO teams (id, name, parent_team_id) VALUES ('t1', 'Top', NULL), ('t2', 'Middle', 't1'), ('t3', 'Bottom', 't2'), ('t4', 'Other', NULL);" +
	"INSERT INTO team_memberships (team_id, user_id) VALUES ('t2', 'ana'), ('t4', 'bia')"

func TestScopesAreReadFromTheDatabase(t *testing.T) {
	db := databasetest.Open(t)
	if err := migrate.Apply(t.Context(), db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	if err := db.Session(t.Context(), func(session *database.Session) error { return session.Script(t.Context(), people) }); err != nil {
		t.Fatal(err)
	}
	load := func(user string) (*access.Scope, error) {
		stored, err := access.Load(t.Context(), db, user)
		if err != nil || stored == nil {
			return nil, err
		}
		return stored.Scope(user, func(permission access.Permission) bool { return !strings.HasPrefix(string(permission), "off.") })
	}
	ana, err := load("ana")
	if err != nil {
		t.Fatal(err)
	}
	wanted := []access.Grant{{Permission: "deals.read", Reach: access.Organization}, {Permission: "people.read", Reach: access.Team}}
	if grants := ana.Grants(nil); !slices.Equal(grants, wanted) || ana.Everything() {
		t.Errorf("the roles of Ana add up to %v", grants)
	}
	if !slices.Equal(ana.TeamIDs, []string{"t2", "t3"}) {
		t.Errorf("Ana reaches the teams %v", ana.TeamIDs)
	}
	if bia, err := load("bia"); err != nil || !bia.Everything() || !slices.Equal(bia.TeamIDs, []string{"t4"}) {
		t.Errorf("the administrator got %+v, %v", bia, err)
	}
	for _, user := range []string{"leo", "nobody"} {
		if scope, err := load(user); scope != nil || err != nil {
			t.Errorf("%s got %+v, %v", user, scope, err)
		}
	}
	if _, err := load("eva"); err == nil {
		t.Error("an unknown reach was accepted")
	}
}

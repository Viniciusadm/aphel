package authority_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/module"
	"aphel/tenant"
)

const setup = "INSERT INTO roles (id, `key`, name) VALUES ('role', 'seller', 'Seller');" +
	"INSERT INTO role_permissions (role_id, permission, scope) VALUES ('role', 'deal.read', 'team'), ('role', 'deal.update', 'own'), ('role', 'deal.delete', 'own');" +
	"INSERT INTO users (id, email, display_name, role_id) VALUES ('ana', 'ana@x', 'Ana', 'role'), ('bia', 'bia@x', 'Bia', 'role');" +
	"INSERT INTO teams (id, name) VALUES ('sales', 'Sales'), ('support', 'Support');" +
	"INSERT INTO team_memberships (team_id, user_id) VALUES ('sales', 'ana'), ('support', 'ana');" +
	"INSERT INTO api_tokens (id, created_by, name, token_prefix, token_hash, scopes, expires_at, revoked_at) VALUES ('reads', 'ana', '', '', '1', '[\"deal:read\"]', NULL, NULL), " +
	"('expired', 'ana', '', '', '2', '[\"deal:read\"]', '2020-01-01', NULL), ('revoked', 'ana', '', '', '3', '[\"deal:read\"]', NULL, '2020-01-01'), " +
	"('empty', 'ana', '', '', '4', '[]', '2999-01-01', NULL), ('of-bia', 'bia', '', '', '5', '[\"deal:read\"]', NULL, NULL);"

type onlyReading struct{}

func (onlyReading) Reauthorize(_ context.Context, plugin string, scope *access.Scope) (*access.Scope, error) {
	if plugin != "probe" {
		return nil, fault.New(fault.Forbidden, "plugin_disabled", "disabled")
	}
	return scope.Narrowed(nil, func(permission access.Permission) bool { return permission == "deal.read" }).ActingAs(access.PluginService, plugin), nil
}

type stage struct {
	*testing.T
	db   *database.DB
	app  *module.App
	base context.Context
}

func open(t *testing.T) *stage {
	t.Helper()
	db := databasetest.Open(t)
	app, err := module.NewApp(module.Module{Key: "deals", Required: true, Extensions: []any{onlyReading{}}, Permissions: []access.Definition{
		{Permission: "deal.read"}, {Permission: "deal.update"}, {Permission: "deal.delete"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.With(tenant.With(t.Context(), tenant.New("t", db)), app)
	if err := migrate.Apply(ctx, db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	s := &stage{t, db, app, ctx}
	s.run(setup)
	return s
}

func (s *stage) run(statements string) {
	s.Helper()
	if err := s.db.Session(s.base, func(session *database.Session) error { return session.Script(s.base, statements) }); err != nil {
		s.Fatal(err)
	}
}

func (s *stage) scope() *access.Scope {
	s.Helper()
	scope, err := s.app.LoadScope(s.base, "ana")
	if err != nil || scope == nil {
		s.Fatalf("%v, %v", scope, err)
	}
	return scope
}

func (s *stage) saved(ctx context.Context) *authority.Authority {
	s.Helper()
	captured, err := authority.Capture(ctx)
	if err != nil {
		s.Fatal(err)
	}
	written, err := json.Marshal(captured)
	if err != nil {
		s.Fatal(err)
	}
	stored := &authority.Authority{}
	if err := json.Unmarshal(written, stored); err != nil {
		s.Fatal(err)
	}
	return stored
}

func (s *stage) expect(situation string, scope *access.Scope, err error, wanted ...access.Grant) {
	s.Helper()
	if err != nil {
		s.Errorf("%s: %v", situation, err)
	} else if grants := scope.Grants(nil); !slices.Equal(grants, wanted) {
		s.Errorf("%s: may %v", situation, grants)
	}
}

func TestSavedAuthorities(t *testing.T) {
	s := open(t)
	for _, one := range []struct {
		name  string
		check func(*stage)
	}{
		{"keep the token they came through", tokensStillLimit},
		{"act as the service that was acting", servicesKeepActing},
		{"never exceed what was saved nor what is held now", authoritiesNeverGrow},
		{"end with the user", authoritiesEndWithTheUser},
	} {
		t.Run(one.name, func(t *testing.T) { one.check(&stage{t, s.db, s.app, s.base}) })
	}
}

func tokensStillLimit(s *stage) {
	read := access.Grant{Permission: "deal.read", Reach: access.Team}
	through := func(token string) *access.Scope {
		return s.scope().ThroughToken(access.Token{ID: token, Allows: func(permission access.Permission) bool { return permission == "deal.read" }}, nil)
	}
	resolved, err := s.saved(access.With(s.base, through("reads"))).Resolve(s.base)
	s.expect("a valid token", resolved, err, read)
	if err == nil && !fault.Is(resolved.Require("deal.update"), access.CodeInsufficientScope) {
		s.Error("the refusal does not mention the token")
	}
	for _, token := range []string{"expired", "revoked", "of-bia", "unknown"} {
		if _, err := s.saved(access.With(s.base, through(token))).Resolve(s.base); !fault.Is(err, authority.CodeInactive) {
			s.Errorf("the token %s: got %v", token, err)
		}
		if scope, err := authority.Requester(s.base, "ana", &token); scope != nil || err != nil {
			s.Errorf("a request with the token %s: got %v, %v", token, scope, err)
		}
	}
	requester, err := authority.Requester(s.base, "ana", new("reads"))
	s.expect("a request with the valid token", requester, err, read)
	requester, err = authority.Requester(s.base, "ana", new("empty"))
	s.expect("a request with a token without scopes", requester, err)
}

func servicesKeepActing(s *stage) {
	scope := s.scope()
	resolved, err := s.saved(access.With(s.base, scope.ActingAs(access.AutomationService, "robot"))).Resolve(s.base)
	if err != nil || resolved.Automation() != "robot" {
		s.Errorf("an automation became %+v, %v", resolved, err)
	}
	resolved, err = s.saved(access.With(s.base, scope.ActingAs(access.PluginService, "probe"))).Resolve(s.base)
	s.expect("a plugin", resolved, err, access.Grant{Permission: "deal.read", Reach: access.Team})
	if err == nil && resolved.Plugin() != "probe" {
		s.Errorf("the plugin became %+v", resolved.Service)
	}
	if _, err := s.saved(access.With(s.base, scope.ActingAs(access.PluginService, "removed"))).Resolve(s.base); !fault.Is(err, "plugin_disabled") {
		s.Errorf("a removed plugin: %v", err)
	}
	execution, err := change.PluginExecution(nil, "probe", "route", scope)
	if err != nil {
		s.Fatal(err)
	}
	restored, err := s.saved(execution.Within(access.With(s.base, scope))).Context(s.base)
	if err != nil {
		s.Fatal(err)
	}
	if known := change.From(restored).Execution; known == nil || known.ID != execution.ID || !slices.Equal(known.Chain, []string{"probe"}) {
		s.Errorf("the execution became %+v", known)
	}
	if known, err := access.From(restored); err != nil || known.UserID != "ana" {
		s.Errorf("the context belongs to %+v, %v", known, err)
	}
}

func authoritiesNeverGrow(s *stage) {
	stored := s.saved(access.With(s.base, s.scope()))
	s.run("UPDATE role_permissions SET scope = 'own' WHERE permission = 'deal.read'; UPDATE role_permissions SET scope = 'organization' WHERE permission = 'deal.update';" +
		"DELETE FROM role_permissions WHERE permission = 'deal.delete'; INSERT INTO role_permissions (role_id, permission, scope) VALUES ('role', 'deal.export', 'own');" +
		"DELETE FROM team_memberships WHERE team_id = 'support'; INSERT INTO teams (id, name) VALUES ('finance', 'Finance'); INSERT INTO team_memberships (team_id, user_id) VALUES ('finance', 'ana')")
	resolved, err := stored.Resolve(s.base)
	s.expect("after the role changed", resolved, err, access.Grant{Permission: "deal.read", Reach: access.Own}, access.Grant{Permission: "deal.update", Reach: access.Own})
	if err == nil && !slices.Equal(resolved.TeamIDs, []string{"sales"}) {
		s.Errorf("the teams are %v", resolved.TeamIDs)
	}
}

func authoritiesEndWithTheUser(s *stage) {
	stored := s.saved(access.With(s.base, s.scope()))
	s.run("UPDATE users SET status = 'deactivated' WHERE id = 'ana'")
	if _, err := stored.Resolve(s.base); !fault.Is(err, authority.CodeInactive) {
		s.Errorf("got %v", err)
	}
	if scope, err := authority.Requester(s.base, "ana", nil); scope != nil || err != nil {
		s.Errorf("a request got %v, %v", scope, err)
	}
}

package administration

import (
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/access"
	"aphel/fault"
	"aphel/payload"
)

func TestKeysWrittenFromNames(t *testing.T) {
	for name, key := range map[string]string{
		"Vendedor Sênior":              "vendedor_senior",
		"  -- Ação & Reação --  ":      "acao_reacao",
		"Platform Team":                "role_platform_team",
		"日本":                           "role",
		strings.Repeat("a", 90):        strings.Repeat("a", longestRoleKey),
		strings.Repeat("a", 63) + " b": strings.Repeat("a", 63),
	} {
		if found := roleKeyOf(name); found != key {
			t.Errorf("%q became %q", name, found)
		}
	}
}

func TestGrantsAreCheckedAgainstTheCatalog(t *testing.T) {
	catalog := []access.Definition{{Permission: "book.read", RecordScoped: true}, {Permission: "settings.manage"}}
	var problems fault.Problems
	grants := tidyGrants(catalog, []Grant{{"book.read", "own"}, {"settings.manage", "own"}, {"book.read", "team"}, {"book.burn", "own"}}, &problems)
	if !slices.Equal(grants, []Grant{{"book.read", "own"}, {"settings.manage", "organization"}}) {
		t.Errorf("kept %v", grants)
	}
	if fields := fieldsOf(problems.Failure("x")); !slices.Equal(fields, []string{"permissions[2].permission", "permissions[3].permission"}) {
		t.Errorf("problems on %v", fields)
	}
}

func TestRolesAndTeams(t *testing.T) {
	s := open(t)
	for name, check := range map[string]func(*stage){
		"roles take a free key":                      rolesTakeAFreeKey,
		"roles change only what was sent":            rolesChangeWhatWasSent,
		"system roles are protected":                 systemRolesAreProtected,
		"roles in use stay":                          rolesInUseStay,
		"the catalog hides disabled modules":         catalogHidesDisabledModules,
		"teams never contain themselves":             teamsNeverContainThemselves,
		"teams accept only who joined":               teamsAcceptWhoJoined,
		"a deleted team leaves its sub-teams on top": deletedTeamsFreeTheirSubteams,
	} {
		t.Run(name, func(t *testing.T) { check(s.in(t)) })
	}
}

func rolesTakeAFreeKey(s *stage) {
	var keys []string
	for range 3 {
		created, err := createRole(s.ctx, CreateRoleRequest{Name: " Sales Desk "})
		s.must(err)
		keys = append(keys, created.Key)
	}
	if !slices.Equal(keys, []string{"sales_desk", "sales_desk_2", "sales_desk_3"}) {
		s.Errorf("keys %v", keys)
	}
	_, err := createRole(s.ctx, CreateRoleRequest{Name: "Other", Key: new("sales_desk_2")})
	s.refused("a taken key", err, "role_key_taken")
	for _, key := range []string{"platform_x", "Sales", "a-b", strings.Repeat("a", longestRoleKey+1)} {
		if _, err := createRole(s.ctx, CreateRoleRequest{Name: "Other", Key: &key}); !slices.Equal(fieldsOf(err), []string{"key"}) {
			s.Errorf("the key %q: got %v", key, err)
		}
	}
	if _, err := createRole(s.ctx, CreateRoleRequest{Name: strings.Repeat("é", longestName+1), Permissions: []Grant{{"nothing.read", "own"}}}); !slices.Equal(fieldsOf(err), []string{"name", "permissions[0].permission"}) {
		s.Errorf("got %v", err)
	}
	_, err = createRole(s.as(access.ManagerRole, access.UsersManage), CreateRoleRequest{Name: "Mine"})
	s.refused("who does not manage settings", err, access.CodePermissionDenied)
}

func rolesChangeWhatWasSent(s *stage) {
	created, err := createRole(s.ctx, CreateRoleRequest{Name: "Reader", Permissions: []Grant{{"book.read", "own"}}})
	s.must(err)
	stored := func() []string {
		return s.values("SELECT CONCAT(permission, ' ', scope) FROM role_permissions WHERE role_id = ?", created.ID)
	}
	renamed, err := updateRole(s.ctx, created.ID, &created.UpdatedAt.Time, UpdateRoleRequest{Name: new("Curator")})
	s.must(err)
	if renamed.Key != "reader" || !slices.Equal(stored(), []string{"book.read own"}) {
		s.Errorf("renaming changed the key to %s and the permissions to %v", renamed.Key, stored())
	}
	_, err = updateRole(s.ctx, created.ID, new(created.UpdatedAt.Add(-time.Second)), UpdateRoleRequest{Name: new("Late")})
	s.refused("an old version", err, "version_conflict")
	_, err = updateRole(s.ctx, created.ID, nil, UpdateRoleRequest{Permissions: &[]Grant{{"book.read", "team"}}})
	s.must(err)
	if !slices.Equal(stored(), []string{"book.read team"}) {
		s.Errorf("the permissions are %v", stored())
	}
	payloads := s.values("SELECT CAST(JSON_EXTRACT(payload, '$.permissions_changed') AS CHAR) FROM domain_events WHERE record_id = ? AND event_type = 'role.updated' ORDER BY occurred_at", created.ID)
	if !slices.Equal(payloads, []string{"false", "true"}) {
		s.Errorf("the events say %v", payloads)
	}
}

func systemRolesAreProtected(s *stage) {
	_, err := updateRole(s.ctx, "manager", nil, UpdateRoleRequest{Key: new("boss")})
	s.refused("another key", err, "system_role_locked")
	_, err = updateRole(s.ctx, "admin", nil, UpdateRoleRequest{Permissions: &[]Grant{}})
	s.refused("the permissions of the administrator", err, "system_role_locked")
	s.refused("deleting", deleteRole(s.ctx, "member"), "system_role_locked")
	if _, err := updateRole(s.ctx, "manager", nil, UpdateRoleRequest{Name: new("Boss"), Key: new(" manager "), Permissions: &[]Grant{{"book.read", "team"}}}); err != nil {
		s.Errorf("the name and the permissions of a manager: %v", err)
	}
}

func rolesInUseStay(s *stage) {
	used, err := createRole(s.ctx, CreateRoleRequest{Name: "Used"})
	s.must(err)
	user := s.user("holder", active, "member")
	s.run("INSERT INTO user_additional_roles (user_id, role_id) VALUES ('" + user + "', '" + used.ID + "')")
	s.refused("a role added to a member", deleteRole(s.ctx, used.ID), "role_in_use")
	s.run("DELETE FROM user_additional_roles WHERE user_id = '" + user + "'")
	s.must(deleteRole(s.ctx, used.ID))
	s.refused("a deleted role", deleteRole(s.ctx, used.ID), "role_not_found")
}

func catalogHidesDisabledModules(s *stage) {
	entries, err := listPermissions(s.as(access.ManagerRole, access.UsersManage))
	s.must(err)
	var found []string
	for _, entry := range entries {
		found = append(found, string(entry.Permission))
	}
	if !slices.Contains(found, "book.read") || slices.Contains(found, "letter.read") {
		s.Errorf("the catalog has %v", found)
	}
	for _, entry := range entries {
		if entry.Level == "" {
			s.Errorf("%s has no level", entry.Permission)
		}
	}
}

func parentTo(id string) UpdateTeamRequest {
	return UpdateTeamRequest{ParentID: payload.Optional[string]{Set: true, Value: &id}}
}

func teamsNeverContainThemselves(s *stage) {
	top, err := createTeam(s.ctx, TeamRequest{Name: "Top"})
	s.must(err)
	middle, err := createTeam(s.ctx, TeamRequest{Name: "Middle", ParentID: &top.ID})
	s.must(err)
	bottom, err := createTeam(s.ctx, TeamRequest{Name: "Bottom", ParentID: &middle.ID})
	s.must(err)
	for name, parent := range map[string]string{"itself": top.ID, "a child": middle.ID, "a grandchild": bottom.ID} {
		_, err := updateTeam(s.ctx, top.ID, nil, parentTo(parent))
		s.refused("under "+name, err, "team_cycle")
	}
	if _, err := updateTeam(s.ctx, top.ID, nil, parentTo("nowhere")); !slices.Equal(fieldsOf(err), []string{"parent_team_id"}) {
		s.Errorf("an unknown parent: got %v", err)
	}
	moved, err := updateTeam(s.ctx, bottom.ID, nil, parentTo(top.ID))
	if err != nil || *moved.ParentID != top.ID {
		s.Errorf("moving up: %+v, %v", moved, err)
	}
	kept, err := updateTeam(s.ctx, bottom.ID, nil, UpdateTeamRequest{Name: new("Renamed")})
	if err != nil || kept.ParentID == nil || kept.Name != "Renamed" {
		s.Errorf("renaming lost the parent: %+v, %v", kept, err)
	}
	freed, err := updateTeam(s.ctx, bottom.ID, nil, UpdateTeamRequest{ParentID: payload.Optional[string]{Set: true}})
	if err != nil || freed.ParentID != nil {
		s.Errorf("a team without parent: %+v, %v", freed, err)
	}
}

func teamsAcceptWhoJoined(s *stage) {
	ana, bia, guest := s.user("team-ana", active, "member"), s.user("team-bia", deactivated, "member"), s.user("team-guest", invited, "member")
	created, err := createTeam(s.ctx, TeamRequest{Name: "Joined", Members: []TeamMemberRequest{{UserID: ana}, {UserID: bia, Manager: true}}})
	s.must(err)
	if len(created.Members) != 2 || created.Members[0].UserID != bia || !created.Members[0].Manager {
		s.Errorf("the manager does not come first: %+v", created.Members)
	}
	wrong := []TeamMemberRequest{{UserID: ana}, {UserID: " " + ana}, {UserID: guest}, {UserID: " "}}
	if _, err := updateTeam(s.ctx, created.ID, nil, UpdateTeamRequest{Members: &wrong}); !slices.Equal(fieldsOf(err), []string{"members[1].user_id", "members[3].user_id", "members[2].user_id"}) {
		s.Errorf("problems on %v", fieldsOf(err))
	}
	if kept, err := findTeam(s.ctx, created.ID); err != nil || len(kept.Members) != 2 {
		s.Errorf("a refused update left %+v, %v", kept, err)
	}
	emptied, err := updateTeam(s.ctx, created.ID, &created.UpdatedAt.Time, UpdateTeamRequest{Members: &[]TeamMemberRequest{}})
	if err != nil || len(emptied.Members) != 0 {
		s.Errorf("emptying: %+v, %v", emptied, err)
	}
	_, err = updateTeam(s.ctx, created.ID, &created.UpdatedAt.Time, UpdateTeamRequest{Name: new("Late")})
	s.refused("the version before the last change", err, "version_conflict")
}

func deletedTeamsFreeTheirSubteams(s *stage) {
	parent, err := createTeam(s.ctx, TeamRequest{Name: "Parent"})
	s.must(err)
	child, err := createTeam(s.ctx, TeamRequest{Name: "Child", ParentID: &parent.ID})
	s.must(err)
	s.must(deleteTeam(s.ctx, parent.ID))
	if left, err := findTeam(s.ctx, child.ID); err != nil || left.ParentID != nil {
		s.Errorf("the child became %+v, %v", left, err)
	}
	if found := s.events(parent.ID); !slices.Equal(found, []string{"team.created", "team.deleted"}) {
		s.Errorf("the events are %v", found)
	}
}

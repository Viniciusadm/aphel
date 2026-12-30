package access

import (
	"context"
	"slices"
	"testing"

	"aphel/fault"
)

func TestWhatEachRoleReceives(t *testing.T) {
	scoped := Definition{Permission: "people.read", RecordScoped: true}
	declared := Definition{Permission: "people.read", RecordScoped: true, Roles: []string{AdminRole, ManagerRole, MemberRole}}
	teamwide, everywhere := declared, declared
	teamwide.Reach, everywhere.Reach = Team, Organization
	export := Definition{Permission: "people.export", RecordScoped: true}
	setting := Definition{Permission: "people.manage"}
	unscoped := Definition{Permission: "people.manage", Roles: []string{MemberRole}}
	for name, one := range map[string]struct {
		definition       Definition
		role             string
		granted, initial Reach
	}{
		"admin of an undeclared permission":    {scoped, AdminRole, 0, Organization},
		"manager of an undeclared permission":  {scoped, ManagerRole, 0, Team},
		"member of an undeclared permission":   {scoped, MemberRole, 0, Own},
		"admin of a declared permission":       {declared, AdminRole, Organization, Organization},
		"manager of a declared permission":     {declared, ManagerRole, Team, Team},
		"member of a declared permission":      {declared, MemberRole, Own, Own},
		"member of a team permission":          {teamwide, MemberRole, Team, Team},
		"member of an organization permission": {everywhere, MemberRole, Organization, Organization},
		"manager of an export":                 {export, ManagerRole, 0, Team},
		"member of an export":                  {export, MemberRole, 0, 0},
		"manager of a setting":                 {setting, ManagerRole, 0, 0},
		"member named by a setting":            {unscoped, MemberRole, Organization, Organization},
		"manager left out by a setting":        {unscoped, ManagerRole, 0, 0},
	} {
		if reach, granted := one.definition.GrantedTo(one.role); granted != (one.granted != 0) || granted && reach != one.granted {
			t.Errorf("%s: enabling the module grants %d, %t", name, reach, granted)
		}
		if reach, granted := one.definition.Initial(one.role); granted != (one.initial != 0) || granted && reach != one.initial {
			t.Errorf("%s: the installation grants %d, %t", name, reach, granted)
		}
	}
}

func TestPermissionsAskForTheScopeOfTheirResource(t *testing.T) {
	for permission, scope := range map[Permission]string{
		"people.read": "people:read", "people.update": "people:write", "people.export": "people:write",
		"custom.car.read": "custom.car:read", "custom.car.delete": "custom.car:write",
	} {
		if found := permission.TokenScope(); found != scope {
			t.Errorf("%s asks for %s", permission, found)
		}
	}
}

func TestSharedRecordsOpenOnlyForReadingAndEditing(t *testing.T) {
	for permission, shares := range map[Permission]Shares{
		"people.read": SharedToRead, "people.export": SharedToRead, "people.update": SharedToEdit, "people.archive": SharedToEdit,
		"people.delete": NotShared, "people.create": NotShared,
	} {
		scope := NewScope("u", MemberRole, []Grant{{permission, Own}})
		if visible, err := scope.Visible(permission); err != nil || visible.Shares != shares || visible.UserID != "u" {
			t.Errorf("%s: %+v, %v", permission, visible, err)
		}
	}
	whole := NewScope("u", MemberRole, []Grant{{"people.read", Organization}})
	if visible, err := whole.Visible("people.read"); err != nil || visible.UserID != "" || visible.Shares != NotShared {
		t.Errorf("the whole organization is still restricted: %+v, %v", visible, err)
	}
}

func TestOrganizationWideActionsRefuseNarrowerReaches(t *testing.T) {
	for reach, allowed := range map[Reach]bool{Own: false, Team: false, Organization: true} {
		scope := NewScope("u", MemberRole, []Grant{{"people.update", reach}})
		if err := scope.RequireOrganization("people.update"); (err == nil) != allowed || err != nil && !fault.Is(err, CodePermissionDenied) {
			t.Errorf("%s: got %v", reach, err)
		}
	}
	if err := NewScope("u", MemberRole, nil).RequireOrganization("people.update"); !fault.Is(err, CodePermissionDenied) {
		t.Errorf("without the permission: got %v", err)
	}
	if err := System().RequireOrganization("people.update"); err != nil {
		t.Errorf("the system: got %v", err)
	}
}

func TestOnePermissionOfTheListIsEnough(t *testing.T) {
	ctx := With(context.Background(), NewScope("u", MemberRole, []Grant{{UsersManage, Organization}}))
	if err := RequireAny(ctx, SettingsManage, UsersManage); err != nil {
		t.Error(err)
	}
	if err := RequireAny(ctx, SettingsManage, AuditRead); !fault.Is(err, CodePermissionDenied) {
		t.Errorf("got %v", err)
	}
	if err := RequireAny(context.Background(), UsersManage); fault.From(err).Kind != fault.Unauthorized {
		t.Errorf("without a session: got %v", err)
	}
}

func TestPluginsAreNotPeople(t *testing.T) {
	scope := NewScope("u", MemberRole, nil)
	for name, one := range map[string]struct {
		scope   *Scope
		allowed bool
	}{
		"a person":      {scope, true},
		"an automation": {scope.ActingAs(AutomationService, "a"), true},
		"a plugin":      {scope.ActingAs(PluginService, "p"), false},
	} {
		if _, err := Person(With(context.Background(), one.scope)); (err == nil) != one.allowed {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestPermissionsOfPluginsExtendAScopeOnce(t *testing.T) {
	full := NewFullScope("u", AdminRole).Extended([]Definition{{Permission: "x.read"}})
	extended := full.Extended([]Definition{{Permission: "x.read"}, {Permission: "y.read"}})
	if len(full.Extension) != 1 || len(extended.Extension) != 2 {
		t.Errorf("%v and %v", full.Extension, extended.Extension)
	}
	grants := extended.Grants([]Definition{{Permission: "a.read"}})
	if !slices.Equal(grants, []Grant{{"a.read", Organization}, {"x.read", Organization}, {"y.read", Organization}}) {
		t.Errorf("%v", grants)
	}
}

func TestTeamsReachTheirSubteams(t *testing.T) {
	parents := [][2]string{{"sales-br", "sales"}, {"sales-sp", "sales-br"}, {"support-br", "support"}, {"loop-a", "loop-b"}, {"loop-b", "loop-a"}}
	for name, one := range map[string]struct{ teams, reached []string }{
		"no team":              {nil, nil},
		"a team at the top":    {[]string{"sales"}, []string{"sales", "sales-br", "sales-sp"}},
		"a team at the bottom": {[]string{"sales-sp"}, []string{"sales-sp"}},
		"a team and a child":   {[]string{"sales-br", "sales"}, []string{"sales", "sales-br", "sales-sp"}},
		"teams in a cycle":     {[]string{"loop-a"}, []string{"loop-a", "loop-b"}},
	} {
		if found := withSubteams(one.teams, parents); !slices.Equal(found, one.reached) {
			t.Errorf("%s: reached %v", name, found)
		}
	}
}

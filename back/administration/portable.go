package administration

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/tenant"
)

const (
	NameProblem = nameProblem
	roleOrder   = "is_system DESC, FIELD(`key`, 'admin', 'manager', 'member'), name, id"
	teamOrder   = "name, id"
)

func (r *Role) Administers() bool { return r.administers() }

func AllRoles(ctx context.Context) ([]Role, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return roles.Table.Select(ctx, db, "ORDER BY "+roleOrder)
}

func AllTeams(ctx context.Context) ([]Team, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := teams.Table.Select(ctx, db, "ORDER BY "+teamOrder)
	if err != nil {
		return nil, err
	}
	return found, fillMembers(ctx, found)
}

func OrganizationCatalog(ctx context.Context) ([]access.Definition, error) {
	return organizationCatalog(ctx)
}

func KnownGrants(catalog []access.Definition, written []Grant) []Grant {
	var ignored fault.Problems
	return tidyGrants(catalog, written, &ignored)
}

func ReservedRoleKey(key string) bool {
	return key == access.AdminRole || strings.HasPrefix(key, reservedPrefix)
}

func ValidName(written string) bool {
	var problems fault.Problems
	tidyName(written, &problems)
	return len(problems) == 0
}

func StoreRole(ctx context.Context, tx *database.Tx, role *Role, isNew bool) error {
	regranted := !isNew
	if regranted {
		role.regranted = &regranted
	}
	roles.Table.Touch(role, clock.Now(), isNew)
	write := roles.Table.Update
	if isNew {
		write = roles.Table.Insert
	}
	if err := write(ctx, tx, role); err != nil {
		return err
	}
	return saveGrants(ctx, tx, role)
}

func StoreTeam(ctx context.Context, tx *database.Tx, team *Team, isNew bool) error {
	teams.Table.Touch(team, clock.Now(), isNew)
	write := teams.Table.Update
	if isNew {
		write = teams.Table.Insert
	}
	if err := write(ctx, tx, team); err != nil {
		return err
	}
	return saveMembers(ctx, tx, team)
}

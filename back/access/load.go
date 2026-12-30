package access

import (
	"context"
	"slices"

	"aphel/database"
	"aphel/fault"
)

type Stored struct {
	roleKey string
	system  bool
	grants  database.Stored[[][2]string]
	teams   database.Stored[[]string]
	parents database.Stored[[][2]string]
}

const (
	Columns = "r.`key`, r.is_system, " +
		"(SELECT JSON_ARRAYAGG(JSON_ARRAY(rp.permission, rp.scope)) FROM role_permissions rp WHERE rp.role_id = r.id " +
		"OR rp.role_id IN (SELECT ar.role_id FROM user_additional_roles ar WHERE ar.user_id = u.id)), " +
		"(SELECT JSON_ARRAYAGG(tm.team_id) FROM team_memberships tm WHERE tm.user_id = u.id), " +
		"(SELECT JSON_ARRAYAGG(JSON_ARRAY(t.id, t.parent_team_id)) FROM teams t WHERE t.parent_team_id IS NOT NULL)"
	Tables = "users u JOIN roles r ON r.id = u.role_id"
)

func (s *Stored) Targets() []any {
	return []any{&s.roleKey, &s.system, &s.grants, &s.teams, &s.parents}
}

func Load(ctx context.Context, q database.Querier, userID string) (*Stored, error) {
	return database.First(ctx, q, func(row database.Row) (found Stored, err error) {
		return found, row.Scan(found.Targets()...)
	}, "SELECT "+Columns+" FROM "+Tables+" WHERE u.id = ? AND u.status = 'active'", userID)
}

func (s *Stored) Scope(userID string, active func(Permission) bool) (*Scope, error) {
	teams := withSubteams(s.teams.Value, s.parents.Value)
	if s.system && s.roleKey == AdminRole {
		scope := NewFullScope(userID, s.roleKey)
		scope.TeamIDs = teams
		return scope, nil
	}
	var grants []Grant
	for _, stored := range s.grants.Value {
		permission := Permission(stored[0])
		reach, known := ParseReach(stored[1])
		if !known || !permission.Valid() {
			return nil, fault.Newf(fault.Persistence, "", "role_permissions holds an invalid grant %v", stored)
		}
		if active(permission) {
			grants = append(grants, Grant{permission, reach})
		}
	}
	scope := NewScope(userID, s.roleKey, grants)
	scope.TeamIDs = teams
	return scope, nil
}

func withSubteams(teams []string, parents [][2]string) []string {
	found := slices.Clone(teams)
	for index := 0; index < len(found); index++ {
		for _, link := range parents {
			if link[1] == found[index] && !slices.Contains(found, link[0]) {
				found = append(found, link[0])
			}
		}
	}
	slices.Sort(found)
	return found
}

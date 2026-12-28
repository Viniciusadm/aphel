package administration

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const (
	invited     = "invited"
	active      = "active"
	deactivated = "deactivated"

	CodeMemberNotFound = "member_not_found"
)

type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type RoleSummary struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Name   string `json:"name"`
	System bool   `json:"is_system"`
}

type Member struct {
	ID         string        `json:"id"`
	UserID     string        `json:"user_id"`
	Email      string        `json:"email"`
	Name       string        `json:"display_name"`
	Role       RoleSummary   `json:"role"`
	Additional []RoleSummary `json:"additional_roles"`
	Status     string        `json:"status"`
	InvitedBy  *string       `json:"invited_by"`
	JoinedAt   *clock.Moment `json:"joined_at"`
	CreatedAt  clock.Moment  `json:"created_at"`
	UpdatedAt  clock.Moment  `json:"updated_at"`
	Teams      []Named       `json:"teams"`
}

func (r RoleSummary) admin() bool { return r.System && r.Key == access.AdminRole }

func (r RoleSummary) label() (id, name string) { return r.ID, r.Name }

func (n Named) label() (id, name string) { return n.ID, n.Name }

type labelled interface{ label() (id, name string) }

func labels[T labelled](listed []T) (ids, names []string) {
	ids, names = []string{}, []string{}
	for _, item := range listed {
		id, name := item.label()
		ids, names = append(ids, id), append(names, name)
	}
	return ids, names
}

func byName[T labelled](listed []T) []T {
	sorted := slices.Clone(listed)
	slices.SortStableFunc(sorted, func(left, right T) int {
		_, first := left.label()
		_, second := right.label()
		return strings.Compare(first, second)
	})
	return sorted
}

func scanRole(row database.Row) (role RoleSummary, err error) {
	return role, row.Scan(&role.ID, &role.Key, &role.Name, &role.System)
}

func scanNamed(row database.Row) (found Named, err error) {
	return found, row.Scan(&found.ID, &found.Name)
}

func selectMembers(ctx context.Context, rest string, arguments ...any) ([]Member, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (member Member, err error) {
		member.Additional, member.Teams = []RoleSummary{}, []Named{}
		err = row.Scan(&member.ID, &member.Email, &member.Name, &member.Role.ID, &member.Role.Key, &member.Role.Name, &member.Role.System,
			&member.Status, &member.InvitedBy, &member.JoinedAt, &member.CreatedAt, &member.UpdatedAt)
		member.UserID = member.ID
		return member, err
	}, "SELECT u.id, u.email, u.display_name, r.id, r.`key`, r.name, r.is_system, u.status, u.invited_by, u.joined_at, u.created_at, u.updated_at "+
		"FROM users u JOIN roles r ON r.id = u.role_id "+rest, arguments...)
	if err != nil || len(found) == 0 {
		return found, err
	}
	places, ids := map[string]*Member{}, make([]string, len(found))
	for index := range found {
		places[found[index].ID], ids[index] = &found[index], found[index].ID
	}
	err = attach(ctx, db, "SELECT tm.user_id, t.id, t.name FROM team_memberships tm JOIN teams t ON t.id = tm.team_id WHERE tm.user_id IN ", "t.name", ids,
		func(user string, team Named) { places[user].Teams = append(places[user].Teams, team) },
		func(team *Named) []any { return []any{&team.ID, &team.Name} })
	if err != nil {
		return nil, err
	}
	return found, attach(ctx, db, "SELECT ar.user_id, r.id, r.`key`, r.name, r.is_system FROM user_additional_roles ar JOIN roles r ON r.id = ar.role_id WHERE ar.user_id IN ", "r.name", ids,
		func(user string, role RoleSummary) { places[user].Additional = append(places[user].Additional, role) },
		func(role *RoleSummary) []any { return []any{&role.ID, &role.Key, &role.Name, &role.System} })
}

func attach[T any](ctx context.Context, q database.Querier, text, order string, ids []string, add func(string, T), targets func(*T) []any) error {
	_, err := database.Select(ctx, q, func(row database.Row) (struct{}, error) {
		var user string
		var item T
		err := row.Scan(append([]any{&user}, targets(&item)...)...)
		if err == nil {
			add(user, item)
		}
		return struct{}{}, err
	}, database.NewStatement(text).AddList(ids).Add(" ORDER BY "+order))
	return err
}

func listMembers(ctx context.Context, page httpapi.Page) ([]Member, int, error) {
	if err := access.RequireAny(ctx, access.UsersManage, access.SettingsManage); err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM users")
	if err != nil {
		return nil, 0, err
	}
	found, err := selectMembers(ctx, "ORDER BY u.display_name, u.email, u.id LIMIT ? OFFSET ?", page.Size, page.Offset())
	return found, *total, err
}

func findMember(ctx context.Context, id string) (*Member, error) {
	if err := access.Require(ctx, access.UsersManage); err != nil {
		return nil, err
	}
	found, err := selectMembers(ctx, "WHERE u.id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, memberNotFound(CodeMemberNotFound)
	}
	return &found[0], nil
}

func memberNotFound(code string) error {
	return fault.New(fault.NotFound, code, "member was not found")
}

func chosen[T labelled](ctx context.Context, table, columns, field, missing string, ids []string, scan func(database.Row) (T, error), refuse func(T) string) ([]T, fault.Problems, error) {
	var problems fault.Problems
	if len(ids) == 0 {
		return nil, nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows, err := database.Select(ctx, db, scan, database.NewStatement("SELECT "+columns+" FROM "+table+" WHERE id IN ").AddList(ids))
	if err != nil {
		return nil, nil, err
	}
	known := map[string]T{}
	for _, row := range rows {
		id, _ := row.label()
		known[id] = row
	}
	var kept []T
	taken := map[string]bool{}
	for index, id := range ids {
		row, exists := known[id]
		problem := missing
		if exists {
			problem = refuse(row)
		}
		if problem != "" {
			problems.Check(fmt.Sprintf("%s[%d]", field, index), problem)
		} else if !taken[id] {
			taken[id], kept = true, append(kept, row)
		}
	}
	return byName(kept), problems, nil
}

func findRoleSummary(ctx context.Context, id string) (*RoleSummary, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanRole, "SELECT id, `key`, name, is_system FROM roles WHERE id = ?", id)
}

func emailExists(ctx context.Context, email string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[int], "SELECT 1 FROM users WHERE email = ?", email)
	return found != nil, err
}

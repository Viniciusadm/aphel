package store

import (
	"context"
	"strings"
	"unicode/utf8"

	"aphel/database"
	"aphel/fault"
	"aphel/payload"
)

const (
	largestPage   = 100
	usualPage     = 50
	longestSearch = 100
)

type UserQuery struct {
	_       payload.Strict
	Search  *string  `json:"search"`
	Role    *string  `json:"role"`
	TeamID  *string  `json:"team_id"`
	IDs     []string `json:"ids,default"`
	Page    *uint32  `json:"page"`
	PerPage *uint32  `json:"per_page"`
}

type RoleRef struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type TeamRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type User struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
	Role  RoleRef   `json:"role"`
	Teams []TeamRef `json:"teams"`
}

type UserPage struct {
	Data  []User `json:"data"`
	Total int64  `json:"total"`
}

func (q *UserQuery) filter(s *database.Statement) *database.Statement {
	s.Add(" FROM users u JOIN roles r ON r.id = u.role_id WHERE u.status = 'active'")
	if q.Search != nil {
		if text := strings.TrimSpace(*q.Search); text != "" {
			pattern := "%" + strings.NewReplacer("%", `\%`, "_", `\_`).Replace(text) + "%"
			s.Add(" AND (u.display_name LIKE ? OR u.email LIKE ?)", pattern, pattern)
		}
	}
	if q.Role != nil {
		s.Add(" AND r.`key` = ?", *q.Role)
	}
	if q.TeamID != nil {
		s.Add(" AND EXISTS (SELECT 1 FROM team_memberships m WHERE m.user_id = u.id AND m.team_id = ?)", *q.TeamID)
	}
	if len(q.IDs) > 0 {
		s.Add(" AND u.id IN ").AddList(q.IDs)
	}
	return s
}

func (q *UserQuery) window() (page, size uint32) {
	page, size = 1, usualPage
	if q.Page != nil {
		page = max(*q.Page, 1)
	}
	if q.PerPage != nil {
		size = min(max(*q.PerPage, 1), largestPage)
	}
	return page, size
}

func Users(ctx context.Context, q database.Querier, wanted *UserQuery) (*UserPage, error) {
	if (wanted.Search != nil && utf8.RuneCountInString(*wanted.Search) > longestSearch) || len(wanted.IDs) > largestPage {
		return nil, fault.Newf(fault.Validation, "", "search has at most %d characters and ids at most %d entries", longestSearch, largestPage)
	}
	total, err := database.SelectFirst(ctx, q, database.Value[int64], wanted.filter(database.NewStatement("SELECT COUNT(*)")))
	if err != nil {
		return nil, err
	}
	page, size := wanted.window()
	listed := wanted.filter(database.NewStatement("SELECT u.id, u.display_name, u.email, r.`key`, r.name")).
		Add(" ORDER BY u.display_name, u.id LIMIT ? OFFSET ?", size, uint64(page-1)*uint64(size))
	found, err := database.Select(ctx, q, func(row database.Row) (User, error) {
		user := User{Teams: []TeamRef{}}
		return user, row.Scan(&user.ID, &user.Name, &user.Email, &user.Role.Key, &user.Role.Name)
	}, listed)
	if err != nil {
		return nil, err
	}
	if err := joinTeams(ctx, q, found); err != nil {
		return nil, err
	}
	return &UserPage{Data: append([]User{}, found...), Total: *total}, nil
}

func joinTeams(ctx context.Context, q database.Querier, users []User) error {
	if len(users) == 0 {
		return nil
	}
	places, ids := make(map[string]int, len(users)), make([]string, len(users))
	for index := range users {
		ids[index], places[users[index].ID] = users[index].ID, index
	}
	_, err := database.Select(ctx, q, func(row database.Row) (team TeamRef, err error) {
		var member string
		if err := row.Scan(&member, &team.ID, &team.Name); err != nil {
			return team, err
		}
		user := &users[places[member]]
		user.Teams = append(user.Teams, team)
		return team, nil
	}, database.NewStatement("SELECT m.user_id, t.id, t.name FROM team_memberships m JOIN teams t ON t.id = m.team_id WHERE m.user_id IN ").
		AddList(ids).Add(" ORDER BY t.name"))
	return err
}

type Role struct {
	RoleRef
	IsSystem bool `json:"is_system"`
}

func Roles(ctx context.Context, q database.Querier) ([]Role, error) {
	found, err := database.All(ctx, q, func(row database.Row) (role Role, err error) {
		return role, row.Scan(&role.Key, &role.Name, &role.IsSystem)
	},
		"SELECT `key`, name, is_system FROM roles ORDER BY name")
	return append([]Role{}, found...), err
}

type Team struct {
	TeamRef
	ParentID *string `json:"parent_id"`
}

func Teams(ctx context.Context, q database.Querier) ([]Team, error) {
	found, err := database.All(ctx, q, func(row database.Row) (team Team, err error) {
		return team, row.Scan(&team.ID, &team.Name, &team.ParentID)
	},
		"SELECT id, name, parent_team_id FROM teams ORDER BY name")
	return append([]Team{}, found...), err
}

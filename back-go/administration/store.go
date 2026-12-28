package administration

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/httpapi"
	"aphel/table"
	"aphel/tenant"
)

type Role struct {
	ID        string       `db:"id,key"`
	Key       string       `db:"key"`
	Name      string       `db:"name"`
	System    bool         `db:"is_system,fixed"`
	Members   int64        `db:"member_count" read:"(SELECT COUNT(*) FROM users u WHERE u.role_id = roles.id OR u.id IN (SELECT ar.user_id FROM user_additional_roles ar WHERE ar.role_id = roles.id))"`
	Grants    []Grant      `db:"grants" read:"(SELECT JSON_ARRAYAGG(JSON_OBJECT('permission', rp.permission, 'scope', rp.scope)) FROM role_permissions rp WHERE rp.role_id = roles.id)"`
	UpdatedAt clock.Moment `db:"updated_at"`

	regranted *bool
}

type Grant struct {
	Permission access.Permission `json:"permission"`
	Scope      Reach             `json:"scope"`
}

type Team struct {
	ID        string       `json:"id" db:"id,key"`
	Name      string       `json:"name" db:"name"`
	ParentID  *string      `json:"parent_team_id" db:"parent_team_id"`
	Members   []TeamMember `json:"members"`
	UpdatedAt clock.Moment `json:"updated_at" db:"updated_at"`

	formerName string
}

type TeamMember struct {
	UserID  string `json:"user_id"`
	Email   string `json:"email"`
	Name    string `json:"display_name"`
	Manager bool   `json:"is_manager"`
}

var roles = &crud.Resource[Role]{
	Table: table.New[Role]("roles"),
	Type:  "role",
	Event: "role",
	Payload: func(role *Role) any {
		described := map[string]any{"key": role.Key, "name": role.Name}
		if role.regranted != nil {
			described["permissions_changed"] = *role.regranted
		}
		return described
	},
	Save: saveGrants,
}

var teams = &crud.Resource[Team]{
	Table: table.New[Team]("teams"),
	Type:  "team",
	Event: "team",
	Payload: func(team *Team) any {
		if team.formerName == "" {
			return struct{}{}
		}
		return map[string]any{"name": team.formerName}
	},
	Save: saveMembers,
}

func list[T any](ctx context.Context, known *table.Table[T], page httpapi.Page, order string) (rows []T, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	counted, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM "+database.Quote(known.Name()))
	if err != nil {
		return nil, 0, err
	}
	rows, err = known.Select(ctx, db, "ORDER BY "+order+" LIMIT ? OFFSET ?", page.Size, page.Offset())
	return rows, *counted, err
}

func keysLike(ctx context.Context, base string) (map[string]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, database.Value[string], "SELECT `key` FROM roles WHERE LEFT(`key`, ?) = ?", len(base), base)
	taken := make(map[string]bool, len(found))
	for _, key := range found {
		taken[key] = true
	}
	return taken, err
}

func saveGrants(ctx context.Context, tx *database.Tx, role *Role) error {
	if role.regranted != nil {
		if !*role.regranted {
			return nil
		}
		if _, err := database.Exec(ctx, tx, "DELETE FROM role_permissions WHERE role_id = ?", role.ID); err != nil {
			return err
		}
	}
	if len(role.Grants) == 0 {
		return nil
	}
	statement := database.NewStatement("INSERT INTO role_permissions (role_id, permission, scope) VALUES ")
	for index, grant := range role.Grants {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?)", role.ID, string(grant.Permission), string(grant.Scope))
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

func fillMembers(ctx context.Context, found []Team) error {
	if len(found) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	places, ids := map[string]*Team{}, make([]string, len(found))
	for index := range found {
		found[index].Members = []TeamMember{}
		places[found[index].ID], ids[index] = &found[index], found[index].ID
	}
	_, err = database.Select(ctx, db, func(row database.Row) (struct{}, error) {
		var team string
		var member TeamMember
		err := row.Scan(&team, &member.UserID, &member.Email, &member.Name, &member.Manager)
		if err == nil {
			places[team].Members = append(places[team].Members, member)
		}
		return struct{}{}, err
	}, database.NewStatement("SELECT tm.team_id, tm.user_id, u.email, u.display_name, tm.is_manager FROM team_memberships tm JOIN users u ON u.id = tm.user_id WHERE tm.team_id IN ").
		AddList(ids).Add(" ORDER BY tm.is_manager DESC, u.display_name, u.email"))
	return err
}

func saveMembers(ctx context.Context, tx *database.Tx, team *Team) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM team_memberships WHERE team_id = ?", team.ID); err != nil || len(team.Members) == 0 {
		return err
	}
	statement := database.NewStatement("INSERT INTO team_memberships (team_id, user_id, is_manager) VALUES ")
	for index, member := range team.Members {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?)", team.ID, member.UserID, member.Manager)
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

func joinedUsers(ctx context.Context, ids []string) (map[string]bool, error) {
	known := map[string]bool{}
	if len(ids) == 0 {
		return known, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT id FROM users WHERE status <> 'invited' AND id IN ").AddList(ids))
	for _, id := range found {
		known[id] = true
	}
	return known, err
}

func parentsOfTeams(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	pairs, err := database.All(ctx, db, func(row database.Row) (pair [2]string, err error) {
		return pair, row.Scan(&pair[0], &pair[1])
	}, "SELECT id, COALESCE(parent_team_id, '') FROM teams")
	parents := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		parents[pair[0]] = pair[1]
	}
	return parents, err
}

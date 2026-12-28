package goals

import (
	"context"

	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

const (
	owners    = "LEFT JOIN users u ON u.id = goals.user_id LEFT JOIN teams t ON t.id = goals.team_id WHERE "
	liveOwner = "NOT (goals.owner_type = 'user' AND goals.user_id IS NULL) AND NOT (goals.owner_type = 'team' AND goals.team_id IS NULL)"
)

type filter struct {
	allowed   *authority
	ownerType *OwnerType
	userID    *string
	teamID    *string
	metric    *Metric
	period    *Period
	activeOn  *clock.Day
}

func (f *filter) add(s *database.Statement) *database.Statement {
	s.Add(liveOwner)
	if !f.allowed.all {
		s.Add(" AND (goals.owner_type = 'organization' OR goals.user_id IN ").AddList(f.allowed.seenUsers())
		if len(f.allowed.seenTeams) > 0 {
			s.Add(" OR goals.team_id IN ").AddList(f.allowed.seenTeams)
		}
		s.Add(")")
	}
	equal(s, "owner_type", f.ownerType)
	equal(s, "user_id", f.userID)
	equal(s, "team_id", f.teamID)
	equal(s, "metric", f.metric)
	equal(s, "period", f.period)
	if f.activeOn != nil {
		s.Add(" AND goals.starts_on <= ? AND goals.ends_on >= ?", *f.activeOn, *f.activeOn)
	}
	return s
}

func equal[T ~string](s *database.Statement, column string, value *T) {
	if value != nil {
		s.Add(" AND "+database.Column("goals", column)+" = ?", string(*value))
	}
}

func page(ctx context.Context, f *filter, offset, limit int) ([]goal, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], f.add(database.NewStatement("SELECT COUNT(*) FROM goals WHERE ")))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := goals.Where(ctx, db, f.add(database.NewStatement(owners)).Add(
		" ORDER BY goals.starts_on DESC, FIELD(goals.owner_type, 'organization', 'team', 'user'), COALESCE(u.display_name, t.name), goals.metric, goals.id LIMIT ? OFFSET ?", limit, offset,
	))
	return found, *total, err
}

func find(ctx context.Context, id string) (*goal, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return goals.First(ctx, db, owners+liveOwner+" AND goals.id = ?", id)
}

func duplicate(ctx context.Context, row *goal) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[string],
		"SELECT id FROM goals WHERE owner_type = ? AND user_id <=> ? AND team_id <=> ? AND metric = ? AND period = ? AND starts_on = ? LIMIT 1",
		string(row.OwnerType), row.UserID, row.TeamID, string(row.Metric), string(row.Period), row.StartsOn)
}

func lockOrphans(ctx context.Context, tx *database.Tx) ([]goal, error) {
	return goals.Select(ctx, tx, owners+"goals.owner_type = 'user' AND goals.user_id IS NULL OR goals.owner_type = 'team' AND goals.team_id IS NULL FOR UPDATE OF goals")
}

func teamMembers(ctx context.Context, teams []string) ([]string, error) {
	if len(teams) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string],
		database.NewStatement("SELECT DISTINCT tm.user_id FROM team_memberships tm WHERE tm.team_id IN ").AddList(teams))
}

type Option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func scanOption(row database.Row) (found Option, err error) {
	return found, row.Scan(&found.ID, &found.Name)
}

func options(ctx context.Context, statement, order string, only []string, all bool) ([]Option, error) {
	if !all && len(only) == 0 {
		return []Option{}, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement(statement)
	if !all {
		s.Add(" AND o.id IN ").AddList(only)
	}
	found, err := database.Select(ctx, db, scanOption, s.Add(order))
	return append([]Option{}, found...), err
}

func users(ctx context.Context, only []string, all bool) ([]Option, error) {
	return options(ctx, "SELECT o.id, o.display_name FROM users o WHERE o.status = 'active'", " ORDER BY o.display_name, o.id", only, all)
}

func teams(ctx context.Context, only []string, all bool) ([]Option, error) {
	return options(ctx, "SELECT o.id, o.name FROM teams o WHERE 1 = 1", " ORDER BY o.name, o.id", only, all)
}

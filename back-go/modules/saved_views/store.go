package saved_views

import (
	"context"

	"aphel/access"
	"aphel/clock"
	cleanup "aphel/contracts/reference_cleanup"
	contract "aphel/contracts/views"
	"aphel/database"
	"aphel/query"
	"aphel/table"
	"aphel/tenant"
)

type View struct {
	ID         string              `json:"id" db:"id,key"`
	RecordType string              `json:"record_type" db:"record_type,fixed"`
	Name       string              `json:"name" db:"name,audit"`
	OwnerID    *string             `json:"owner_id" db:"owner_id,fixed"`
	Visibility contract.Visibility `json:"visibility" db:"visibility,audit"`
	TeamID     *string             `json:"team_id" db:"team_id,audit"`
	Type       contract.Type       `json:"view_type" db:"view_type,audit"`
	Filter     *query.Filter       `json:"filter" db:"filter,audit"`
	Sort       []query.Sort        `json:"sort" db:"sort,audit"`
	Columns    []string            `json:"columns" db:"columns,audit"`
	Settings   map[string]any      `json:"settings" db:"settings,audit"`
	Default    bool                `json:"is_default" db:"is_default,audit"`
	Chosen     bool                `json:"is_user_default"`
	Editable   bool                `json:"can_edit"`
	Position   int                 `json:"position" db:"position,fixed"`
	CreatedAt  clock.Moment        `json:"created_at" db:"created_at,fixed"`
	UpdatedAt  clock.Moment        `json:"updated_at" db:"updated_at"`
}

var views = table.New[View]("saved_views")

func audience(statement *database.Statement, scope *access.Scope) *database.Statement {
	statement.Add(" AND (visibility = 'organization' OR owner_id = ?", scope.UserID)
	if len(scope.TeamIDs) > 0 {
		statement.Add(" OR (visibility = 'team' AND team_id IN (").AddList(scope.TeamIDs).Add("))")
	}
	return statement.Add(")")
}

func visibleOf(ctx context.Context, scope *access.Scope, kind string) ([]View, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	rest := audience(database.NewStatement("WHERE record_type = ?", kind), scope).Add(" ORDER BY position, name, id")
	return views.Where(ctx, db, rest)
}

func shared(ctx context.Context) ([]View, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return views.Select(ctx, db, "WHERE visibility = 'organization' ORDER BY record_type, position, id")
}

func find(ctx context.Context, id string) (*View, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return views.Find(ctx, db, id)
}

func nextPositions(ctx context.Context, kind string) (map[string]int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	type next struct {
		kind     string
		position int
	}
	found, err := database.All(ctx, db, func(row database.Row) (known next, err error) { return known, row.Scan(&known.kind, &known.position) },
		"SELECT record_type, MAX(position) + 1 FROM saved_views WHERE ? IN ('', record_type) GROUP BY record_type", kind)
	positions := make(map[string]int, len(found))
	for _, known := range found {
		positions[known.kind] = known.position
	}
	return positions, err
}

func teamExists(ctx context.Context, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM teams WHERE id = ?", id)
}

func chosenBy(ctx context.Context, scope *access.Scope, kind string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	id, err := database.First(ctx, db, database.Value[string], "SELECT view_id FROM saved_view_user_defaults WHERE user_id = ? AND record_type = ?", scope.UserID, kind)
	if err != nil || id == nil {
		return "", err
	}
	return *id, nil
}

func choose(ctx context.Context, scope *access.Scope, view *View) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO saved_view_user_defaults (user_id, record_type, view_id) VALUES (?, ?, ?) AS new ON DUPLICATE KEY UPDATE view_id = new.view_id",
		scope.UserID, view.RecordType, view.ID)
	return err
}

func forget(ctx context.Context, scope *access.Scope, view *View) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM saved_view_user_defaults WHERE user_id = ? AND record_type = ? AND view_id = ?", scope.UserID, view.RecordType, view.ID)
	return err
}

func onlyDefault(ctx context.Context, tx *database.Tx, view *View) error {
	if !view.Default {
		return nil
	}
	_, err := database.Exec(ctx, tx, "UPDATE saved_views SET is_default = FALSE WHERE record_type = ? AND id <> ? AND is_default", view.RecordType, view.ID)
	return err
}

func dropped(ctx context.Context, q database.Querier, view *View) error {
	if err := views.Delete(ctx, q, view); err != nil {
		return err
	}
	return cleanup.Removed(ctx, q.(*database.Tx), contract.Saved, view.ID)
}

type heading struct{ id, kind, name string }

func headings(ctx context.Context, scope *access.Scope, ids []string) ([]heading, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT id, record_type, name FROM saved_views WHERE id IN (").AddList(ids).Add(")")
	return database.Select(ctx, db, func(row database.Row) (found heading, err error) {
		return found, row.Scan(&found.id, &found.kind, &found.name)
	}, audience(statement, scope))
}

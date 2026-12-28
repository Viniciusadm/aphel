package dashboard

import (
	"context"

	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/database"
	"aphel/fault"
	"aphel/table"
	"aphel/tenant"
)

func content(ctx context.Context, statement string, arguments ...any) ([]byte, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, database.Value[[]byte], statement, arguments...)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func layoutOf(ctx context.Context, user string) ([]byte, error) {
	return content(ctx, "SELECT layout FROM dashboard_layouts WHERE user_id = ?", user)
}

func storedDefault(ctx context.Context) ([]byte, error) {
	return content(ctx, "SELECT layout FROM dashboard_default_layouts")
}

func storeLayout(ctx context.Context, user string, layout *storedLayout) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	written, err := database.JSON(layout)
	if err != nil {
		return err
	}
	now := clock.Now()
	_, err = database.Exec(ctx, db, "INSERT INTO dashboard_layouts (id, user_id, layout, created_at, updated_at) VALUES (?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE layout = VALUES(layout), updated_at = VALUES(updated_at)", clock.NewID(), user, written, now, now)
	return err
}

func forgetLayout(ctx context.Context, user string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM dashboard_layouts WHERE user_id = ?", user)
	return err
}

func storeDefault(ctx context.Context, tx *database.Tx, layout *storedLayout, at clock.Moment) error {
	written, err := database.JSON(layout)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO dashboard_default_layouts (id, layout, created_at, updated_at) VALUES (1, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE layout = VALUES(layout), updated_at = VALUES(updated_at)", written, at, at)
	return err
}

func everyone(ctx context.Context) (directory dashboard.Directory, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return directory, err
	}
	directory.Users, err = database.All(ctx, db, func(row database.Row) (user dashboard.User, err error) {
		return user, row.Scan(&user.ID, &user.Name)
	}, "SELECT id, display_name FROM users WHERE status IN ('active', 'deactivated') ORDER BY display_name, id")
	if err != nil {
		return directory, err
	}
	directory.Teams, err = database.All(ctx, db, func(row database.Row) (team dashboard.Team, err error) {
		var members database.Stored[[]string]
		err = row.Scan(&team.ID, &team.Name, &members)
		team.Members = members.Value
		return team, err
	}, "SELECT t.id, t.name, (SELECT JSON_ARRAYAGG(tm.user_id) FROM team_memberships tm JOIN users m ON m.id = tm.user_id "+
		"WHERE tm.team_id = t.id AND m.status IN ('active', 'deactivated')) FROM teams t ORDER BY t.name, t.id")
	return directory, err
}

var boards = table.New[Board]("dashboard_boards")

func selectBoards(ctx context.Context, rest string, arguments ...any) ([]Board, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return boards.Select(ctx, db, rest+" ORDER BY dashboard_boards.name", arguments...)
}

func everyBoard(ctx context.Context) ([]Board, error) { return selectBoards(ctx, "") }

func boardsOfDevice(ctx context.Context, device string) ([]Board, error) {
	return selectBoards(ctx, "WHERE dashboard_boards.id IN (SELECT shown.board_id FROM dashboard_board_devices shown WHERE shown.device_id = ?)", device)
}

func findBoard(ctx context.Context, id string) (*Board, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return boards.Find(ctx, db, id)
}

type refusal string

const (
	nameTaken        refusal = "taken"
	missingReference refusal = "missing"
)

func writeBoard(ctx context.Context, tx *database.Tx, board *Board, created bool) (refusal, error) {
	write := boards.Update
	if created {
		write = boards.Insert
	}
	if err := write(ctx, tx, board); err != nil {
		return refusedBy(err)
	}
	if !created {
		if _, err := database.Exec(ctx, tx, "DELETE FROM dashboard_board_devices WHERE board_id = ?", board.ID); err != nil {
			return "", err
		}
	}
	if len(board.Devices) == 0 {
		return "", nil
	}
	s := database.NewStatement("INSERT INTO dashboard_board_devices (board_id, device_id) VALUES ")
	for index, device := range board.Devices {
		if index > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?)", board.ID, device)
	}
	if _, err := database.Run(ctx, tx, s); err != nil {
		return refusedBy(err)
	}
	return "", nil
}

func refusedBy(err error) (refusal, error) {
	switch {
	case database.Duplicated(err):
		return nameTaken, nil
	case database.Unreferenced(err):
		return missingReference, nil
	}
	return "", err
}

func deleteBoard(ctx context.Context, tx *database.Tx, id string) error {
	removed, err := database.Exec(ctx, tx, "DELETE FROM dashboard_boards WHERE id = ?", id)
	if err == nil && removed == 0 {
		err = missingBoard()
	}
	return err
}

func missingBoard() error {
	return fault.New(fault.NotFound, "dashboard_board_not_found", "dashboard board not found")
}

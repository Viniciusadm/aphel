package business_calendar

import (
	"context"
	"time"

	"aphel/contracts/calendar"
	"aphel/database"
	"aphel/tenant"
	"aphel/worktime"
)

const (
	columns       = "SELECT c.id, c.name, c.timezone, c.weekly_hours, c.is_default, c.created_at, c.updated_at FROM business_calendars c"
	everyCalendar = " ORDER BY c.is_default DESC, c.name, c.id"
	byAge         = " ORDER BY c.created_at, c.id"
	deepestTeam   = 32
	teamCalendars = "WITH RECURSIVE chain (id, parent_team_id, depth) AS (SELECT id, parent_team_id, 0 FROM teams WHERE id = ? " +
		"UNION ALL SELECT t.id, t.parent_team_id, k.depth + 1 FROM teams t JOIN chain k ON t.id = k.parent_team_id WHERE k.depth < ?) "
)

func scan(row database.Row) (found businessCalendar, err error) {
	var weekly database.Stored[[]worktime.WeeklyHoursEntry]
	err = row.Scan(&found.ID, &found.Name, &found.Timezone, &weekly, &found.IsDefault, &found.CreatedAt.Time, &found.UpdatedAt.Time)
	found.WeeklyHours, found.Closures, found.TeamIDs = worktime.Entries(worktime.FromEntries(weekly.Value)), []closure{}, []string{}
	return found, err
}

func findCalendars(ctx context.Context, rest string, arguments ...any) ([]businessCalendar, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, scan, columns+rest, arguments...)
	if err != nil || len(found) == 0 {
		return found, err
	}
	return found, attach(ctx, db, found)
}

func only(found []businessCalendar, err error) (*businessCalendar, error) {
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func findCalendar(ctx context.Context, id string) (*businessCalendar, error) {
	return only(findCalendars(ctx, " WHERE c.id = ?", id))
}

func selectCalendar(ctx context.Context, selected calendar.Selector) (*businessCalendar, error) {
	switch {
	case selected.Calendar != "":
		return only(findCalendars(ctx, " WHERE c.id = ? OR c.is_default = TRUE ORDER BY c.id = ? DESC LIMIT 1", selected.Calendar, selected.Calendar))
	case selected.Team != "":
		db, err := tenant.DB(ctx)
		if err != nil {
			return nil, err
		}
		id, err := database.First(ctx, db, database.Value[string],
			teamCalendars+"SELECT bt.calendar_id FROM chain k JOIN business_calendar_teams bt ON bt.team_id = k.id ORDER BY k.depth LIMIT 1", selected.Team, deepestTeam)
		if err != nil {
			return nil, err
		}
		if id != nil {
			return findCalendar(ctx, *id)
		}
	}
	return only(findCalendars(ctx, " WHERE c.is_default = TRUE LIMIT 1"))
}

func attach(ctx context.Context, db *database.DB, found []businessCalendar) error {
	ids, places := make([]string, len(found)), map[string]*businessCalendar{}
	for index := range found {
		ids[index], places[found[index].ID] = found[index].ID, &found[index]
	}
	_, err := database.Select(ctx, db, func(row database.Row) (day closure, err error) {
		var id string
		var date time.Time
		err = row.Scan(&id, &date, &day.Name, &day.Yearly)
		if owner := places[id]; owner != nil {
			day.Date = date.Format(dateOnly)
			owner.Closures = append(owner.Closures, day)
		}
		return day, err
	}, database.NewStatement("SELECT calendar_id, closed_on, name, yearly FROM business_calendar_closures WHERE calendar_id IN ").AddList(ids).Add(" ORDER BY closed_on"))
	if err != nil {
		return err
	}
	_, err = database.Select(ctx, db, func(row database.Row) (team string, err error) {
		var id string
		err = row.Scan(&id, &team)
		if owner := places[id]; owner != nil {
			owner.TeamIDs = append(owner.TeamIDs, team)
		}
		return team, err
	}, database.NewStatement("SELECT calendar_id, team_id FROM business_calendar_teams WHERE calendar_id IN ").AddList(ids).Add(" ORDER BY team_id"))
	return err
}

func existingTeams(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT id FROM teams WHERE id IN ").AddList(ids))
}

func countCalendars(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	found, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM business_calendars")
	if err != nil || found == nil {
		return 0, err
	}
	return *found, nil
}

func nameTaken(ctx context.Context, name, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT id FROM business_calendars WHERE name = ? AND id <> ? LIMIT 1", name, except)
	return found != nil, err
}

func saveCalendar(ctx context.Context, tx *database.Tx, c *businessCalendar) error {
	weekly, err := database.JSON(c.WeeklyHours)
	if err != nil {
		return err
	}
	statements := []*database.Statement{database.NewStatement("INSERT INTO business_calendars (id, name, timezone, weekly_hours, is_default, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE name = VALUES(name), timezone = VALUES(timezone), weekly_hours = VALUES(weekly_hours), is_default = VALUES(is_default), updated_at = VALUES(updated_at)",
		c.ID, c.Name, c.Timezone, weekly, c.IsDefault, c.CreatedAt.Time, c.UpdatedAt.Time)}
	if c.IsDefault {
		statements = append(statements, database.NewStatement("UPDATE business_calendars SET is_default = FALSE WHERE id <> ? AND is_default = TRUE", c.ID))
	}
	statements = append(statements,
		database.NewStatement("DELETE FROM business_calendar_closures WHERE calendar_id = ?", c.ID),
		database.NewStatement("DELETE FROM business_calendar_teams WHERE calendar_id = ?", c.ID))
	if len(c.Closures) > 0 {
		added := database.NewStatement("INSERT INTO business_calendar_closures (calendar_id, closed_on, name, yearly) VALUES ")
		for index, day := range c.Closures {
			added.Add(separator(index)+"(?, ?, ?, ?)", c.ID, day.Date, day.Name, day.Yearly)
		}
		statements = append(statements, added)
	}
	if len(c.TeamIDs) > 0 {
		added := database.NewStatement("INSERT INTO business_calendar_teams (team_id, calendar_id) VALUES ")
		for index, team := range c.TeamIDs {
			added.Add(separator(index)+"(?, ?)", team, c.ID)
		}
		statements = append(statements, added.Add(" ON DUPLICATE KEY UPDATE calendar_id = VALUES(calendar_id)"))
	}
	for _, statement := range statements {
		if _, err := database.Run(ctx, tx, statement); err != nil {
			return err
		}
	}
	return nil
}

func separator(index int) string {
	if index == 0 {
		return ""
	}
	return ", "
}

func deleteCalendar(ctx context.Context, tx *database.Tx, c *businessCalendar) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM business_calendars WHERE id = ?", c.ID)
	return err
}

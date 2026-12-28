package automations

import (
	"cmp"
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/tenant"
)

type cursor struct {
	automationID string
	version      int
	at           time.Time
	offset       int
	occurrence   *time.Time
}

func findCursor(ctx context.Context, automationID string) (*cursor, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (cursor, error) {
		found := cursor{automationID: automationID}
		return found, row.Scan(&found.version, &found.at, &found.offset, &found.occurrence)
	}, "SELECT version, cursor_at, page_offset, occurrence_at FROM automation_time_cursors WHERE automation_id = ?", automationID)
}

func (c *cursor) save(ctx context.Context, swept time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO automation_time_cursors (automation_id, version, cursor_at, page_offset, occurrence_at, swept_at) VALUES (?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE version = VALUES(version), cursor_at = VALUES(cursor_at), page_offset = VALUES(page_offset), "+
		"occurrence_at = VALUES(occurrence_at), swept_at = VALUES(swept_at)", c.automationID, c.version, c.at, c.offset, c.occurrence, swept)
	return err
}

func claimDue(ctx context.Context, tx *database.Tx, now time.Time, limit int) ([]run, error) {
	due, err := runRows.Select(ctx, tx, "WHERE status = 'waiting' AND resume_at <= ? AND automation_id IN (SELECT id FROM automations WHERE status = 'active') "+
		"ORDER BY resume_at LIMIT ? FOR UPDATE SKIP LOCKED", now, limit)
	if err != nil || len(due) == 0 {
		return nil, err
	}
	ids := make([]string, len(due))
	for index := range due {
		ids[index] = due[index].ID
	}
	_, err = database.Run(ctx, tx, database.NewStatement("UPDATE automation_runs SET status = 'running', resume_at = NULL WHERE status = 'waiting' AND id IN ").AddList(ids))
	return due, err
}

type waiting struct {
	automationID string
	record       *change.Ref
}

func (w waiting) among(s *database.Statement, alias string) *database.Statement {
	if w.record != nil {
		return s.Add(" AND "+alias+"record_type = ? AND "+alias+"record_id = ?", w.record.Type, w.record.ID)
	}
	return s.Add(" AND "+alias+"automation_id = ?", w.automationID)
}

func (w waiting) cancel(ctx context.Context, tx *database.Tx, reason Reason, now time.Time) (int64, error) {
	if _, err := database.Run(ctx, tx, w.among(database.NewStatement("UPDATE automation_run_steps s JOIN automation_runs r ON r.id = s.run_id "+
		"SET s.status = 'skipped' WHERE s.status = 'waiting' AND r.status = 'waiting'"), "r.")); err != nil {
		return 0, err
	}
	return database.Run(ctx, tx, w.among(database.NewStatement("UPDATE automation_runs SET status = 'cancelled', resume_at = NULL, waiting_step_id = NULL, "+
		"reason = ?, finished_at = ? WHERE status = 'waiting'", reason, now), ""))
}

const lockSeconds = 10

func exclusively(ctx context.Context, name string, work func() error) (locked bool, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	err = db.Session(ctx, func(session *database.Session) (err error) {
		acquired, err := database.First(ctx, session, database.Value[*int64], "SELECT GET_LOCK(?, ?)", name, lockSeconds)
		if err != nil || acquired == nil || *acquired == nil || **acquired != 1 {
			return err
		}
		locked = true
		defer func() {
			_, released := database.First(context.WithoutCancel(ctx), session, database.Value[*int64], "SELECT RELEASE_LOCK(?)", name)
			err = cmp.Or(err, released)
		}()
		return work()
	})
	return locked, err
}

package sequences

import (
	"context"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/tenant"
)

const (
	fromEnrollments  = "FROM sequence_enrollments e JOIN sequences s ON s.id = e.sequence_id LEFT JOIN users u ON u.id = e.enrolled_by WHERE TRUE"
	selectEnrollment = "SELECT e.id, e.sequence_id, s.name, s.`key`, e.record_type, e.contact_id, e.enrolled_by, u.display_name, e.mailbox_id, e.source, e.status, " +
		"e.current_position, e.next_run_at, e.last_email_id, e.exit_reason, e.exit_position, e.paused_at, e.completed_at, e.exited_at, e.created_at, e.updated_at " + fromEnrollments
	alive   = " AND e.status IN ('active', 'paused')"
	locking = " FOR UPDATE OF e"
)

func scanEnrollment(row database.Row) (found enrollment, err error) {
	return found, row.Scan(&found.ID, &found.SequenceID, &found.SequenceName, &found.sequenceKey, &found.recordType, &found.ContactID, &found.EnrolledBy, &found.EnrolledByName,
		&found.MailboxID, &found.Source, &found.Status, &found.Position, &found.NextRunAt, &found.lastEmailID, &found.ExitReason, &found.ExitPosition,
		&found.PausedAt, &found.CompletedAt, &found.ExitedAt, &found.CreatedAt, &found.UpdatedAt)
}

func (f *enrollmentFilter) conditions(statement *database.Statement, visible *access.Visibility) *database.Statement {
	if f.SequenceID != "" {
		statement.Add(" AND e.sequence_id = ?", f.SequenceID)
	}
	if f.ContactID != "" {
		statement.Add(" AND e.contact_id = ?", f.ContactID)
	}
	if f.Status != nil {
		statement.Add(" AND e.status = ?", *f.Status)
	}
	return visibleTo(statement, visible)
}

func findEnrollments(ctx context.Context, wanted *enrollmentFilter, visible *access.Visibility, offset, limit int) (total int, found []enrollment, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, nil, err
	}
	counted, err := database.SelectFirst(ctx, db, database.Value[int],
		wanted.conditions(database.NewStatement("SELECT COUNT(*) FROM sequence_enrollments e WHERE TRUE"), visible))
	if err != nil || counted == nil {
		return 0, nil, err
	}
	found, err = database.Select(ctx, db, scanEnrollment,
		wanted.conditions(database.NewStatement(selectEnrollment), visible).Add(" ORDER BY e.created_at DESC, e.id DESC LIMIT ? OFFSET ?", limit, offset))
	return *counted, found, err
}

func findEnrollment(ctx context.Context, id string) (*enrollment, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scanEnrollment, selectEnrollment+" AND e.id = ?", id)
}

func lockEnrollment(ctx context.Context, tx *database.Tx, id string, visible *access.Visibility) (*enrollment, error) {
	statement := visibleTo(database.NewStatement(selectEnrollment+" AND e.id = ?", id), visible)
	return database.SelectFirst(ctx, tx, scanEnrollment, statement.Add(locking))
}

func lockLive(ctx context.Context, tx *database.Tx, ids []string) ([]enrollment, error) {
	return database.Select(ctx, tx, scanEnrollment, database.NewStatement(selectEnrollment+alive+" AND e.id IN ").AddList(ids).Add(" ORDER BY e.id"+locking))
}

func insertEnrollment(ctx context.Context, tx *database.Tx, made *enrollment) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO sequence_enrollments (id, sequence_id, record_type, contact_id, enrolled_by, mailbox_id, source, status, current_position, "+
		"next_run_at, created_at, updated_at) VALUES ("+database.Marks(12)+")",
		made.ID, made.SequenceID, made.recordType, made.ContactID, made.EnrolledBy, made.MailboxID, made.Source, made.Status, made.Position, made.NextRunAt, made.CreatedAt, made.UpdatedAt)
	return err
}

func saveEnrollment(ctx context.Context, tx *database.Tx, saved *enrollment) error {
	_, err := database.Exec(ctx, tx, "UPDATE sequence_enrollments SET mailbox_id = ?, status = ?, current_position = ?, next_run_at = ?, last_email_id = ?, exit_reason = ?, "+
		"exit_position = ?, paused_at = ?, completed_at = ?, exited_at = ?, updated_at = ? WHERE id = ?",
		saved.MailboxID, saved.Status, saved.Position, saved.NextRunAt, saved.lastEmailID, saved.ExitReason, saved.ExitPosition, saved.PausedAt, saved.CompletedAt, saved.ExitedAt,
		saved.UpdatedAt, saved.ID)
	return err
}

func liveOf(ctx context.Context, contacts []string) ([]string, error) {
	if len(contacts) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT e.id FROM sequence_enrollments e WHERE e.status IN ('active', 'paused') AND e.contact_id IN ").AddList(contacts))
}

func liveContacts(ctx context.Context) (map[string][]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	contacts := map[string][]string{}
	_, err = database.All(ctx, db, func(row database.Row) (none struct{}, err error) {
		var kind, id string
		err = row.Scan(&kind, &id)
		contacts[kind] = append(contacts[kind], id)
		return none, err
	}, "SELECT DISTINCT record_type, contact_id FROM sequence_enrollments WHERE status IN ('active', 'paused')")
	return contacts, err
}

func dueEnrollments(ctx context.Context, now time.Time) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT e.id FROM sequence_enrollments e JOIN sequences s ON s.id = e.sequence_id "+
		"WHERE e.status = 'active' AND e.next_run_at <= ? AND s.is_active = 1 ORDER BY e.next_run_at LIMIT ?", now, dispatchedAtOnce)
}

func activeMember(ctx context.Context, userID string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM users WHERE id = ? AND status = 'active'", userID)
}

func claimRun(ctx context.Context, claimed *run) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO sequence_step_runs (id, sequence_id, enrollment_id, step_id, position, kind, status, contact_id, mailbox_id, executed_at, "+
		"created_at, updated_at) VALUES ("+database.Marks(12)+")",
		claimed.id, claimed.sequenceID, claimed.enrollmentID, claimed.stepID, claimed.position, claimed.kind, claimed.status, claimed.contactID, claimed.mailboxID,
		claimed.executedAt, claimed.executedAt, claimed.executedAt)
	if database.Duplicated(err) {
		return false, nil
	}
	return err == nil, err
}

func releaseRun(ctx context.Context, released *run) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM sequence_step_runs WHERE enrollment_id = ? AND position = ? AND status = 'running'", released.enrollmentID, released.position)
	return err
}

func findRun(ctx context.Context, enrollmentID string, position uint32) (*run, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found run, err error) {
		return found, row.Scan(&found.id, &found.sequenceID, &found.enrollmentID, &found.stepID, &found.position, &found.kind, &found.status, &found.contactID, &found.mailboxID,
			&found.emailID, &found.threadID, &found.activityID, &found.failure, &found.executedAt)
	}, "SELECT id, sequence_id, enrollment_id, step_id, position, kind, status, contact_id, mailbox_id, email_id, thread_id, activity_id, failure_reason, executed_at "+
		"FROM sequence_step_runs WHERE enrollment_id = ? AND position = ?", enrollmentID, position)
}

func saveRun(ctx context.Context, tx *database.Tx, saved *run, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE sequence_step_runs SET status = ?, mailbox_id = ?, email_id = ?, thread_id = ?, activity_id = ?, failure_reason = ?, updated_at = ? "+
		"WHERE enrollment_id = ? AND position = ?",
		saved.status, saved.mailboxID, saved.emailID, saved.threadID, saved.activityID, saved.failure, at, saved.enrollmentID, saved.position)
	return err
}

func emailsSince(ctx context.Context, column, id string, since time.Time) (uint64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[uint64], "SELECT COUNT(*) FROM sequence_step_runs WHERE kind = 'auto_email' AND status IN ('running', 'sent') "+
		"AND executed_at >= ? AND "+database.Quote(column)+" = ?", since, id)
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func markOpened(ctx context.Context, emailID string, at, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE sequence_step_runs SET opened_at = ?, updated_at = ? WHERE email_id = ? AND opened_at IS NULL", at, now, emailID)
	return err
}

func markSent(ctx context.Context, moment, column, id string, at, now time.Time) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	enrollments, err := database.All(ctx, db, database.Value[string], "SELECT DISTINCT enrollment_id FROM sequence_step_runs WHERE "+column+" = ? AND status = 'sent'", id)
	if err != nil || len(enrollments) == 0 {
		return nil, err
	}
	_, err = database.Exec(ctx, db, "UPDATE sequence_step_runs r JOIN (SELECT enrollment_id, MAX(position) AS position FROM sequence_step_runs WHERE "+column+
		" = ? AND status = 'sent' GROUP BY enrollment_id) latest ON latest.enrollment_id = r.enrollment_id AND latest.position = r.position "+
		"SET r."+moment+" = ?, r.updated_at = ? WHERE r."+moment+" IS NULL", id, at, now)
	return enrollments, err
}

func postpone(ctx context.Context, postponed *enrollment, until time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE sequence_enrollments SET next_run_at = ? WHERE id = ? AND status = 'active' AND current_position = ?", until, postponed.ID, postponed.Position)
	return err
}

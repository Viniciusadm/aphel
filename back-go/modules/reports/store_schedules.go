package reports

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/database"
	"aphel/httpapi"
	"aphel/table"
	"aphel/tenant"
)

type schedule struct {
	ID         string        `json:"id" db:"id,key"`
	ReportID   string        `json:"report_id" db:"report_id,fixed"`
	CreatedBy  *string       `json:"created_by" db:"created_by,fixed"`
	Frequency  Frequency     `json:"frequency" db:"frequency,audit"`
	Weekday    *uint8        `json:"weekday" db:"weekday,audit"`
	DayOfMonth *uint8        `json:"day_of_month" db:"day_of_month,audit"`
	Hour       uint8         `json:"hour" db:"hour,audit"`
	Minute     uint8         `json:"minute" db:"minute,audit"`
	Preset     *string       `json:"period_preset" db:"period_preset,audit"`
	Recipients []string      `json:"-" db:"recipients,audit" read:"(SELECT COALESCE(JSON_ARRAYAGG(p.user_id), JSON_ARRAY()) FROM report_schedule_recipients p WHERE p.schedule_id = report_schedules.id)"`
	Active     bool          `json:"is_active" db:"is_active,audit"`
	NextRunAt  clock.Moment  `json:"next_run_at" db:"next_run_at"`
	LastRunAt  *clock.Moment `json:"last_run_at" db:"last_run_at"`
	CreatedAt  clock.Moment  `json:"created_at" db:"created_at,fixed"`
	UpdatedAt  clock.Moment  `json:"updated_at" db:"updated_at"`
}

var schedules = table.New[schedule]("report_schedules")

func (s *schedule) ordered() *schedule {
	if s != nil {
		slices.Sort(s.Recipients)
	}
	return s
}

func schedulesOf(ctx context.Context, reportID string) ([]schedule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := schedules.Select(ctx, db, "WHERE report_id = ? ORDER BY created_at, id", reportID)
	for index := range found {
		found[index].ordered()
	}
	return found, err
}

func countSchedules(ctx context.Context, reportID string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return count(ctx, db, "SELECT COUNT(*) FROM report_schedules WHERE report_id = ?", reportID)
}

func count(ctx context.Context, q database.Querier, statement string, arguments ...any) (int, error) {
	total, err := database.First(ctx, q, database.Value[int], statement, arguments...)
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func findSchedule(ctx context.Context, id string) (*schedule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := schedules.Find(ctx, db, id)
	return found.ordered(), err
}

func writeRecipients(ctx context.Context, tx *database.Tx, row *schedule) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM report_schedule_recipients WHERE schedule_id = ?", row.ID); err != nil || len(row.Recipients) == 0 {
		return err
	}
	var arguments []any
	for _, id := range row.Recipients {
		arguments = append(arguments, row.ID, id)
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO report_schedule_recipients (schedule_id, user_id) VALUES "+
		strings.TrimSuffix(strings.Repeat("(?, ?), ", len(row.Recipients)), ", "), arguments...)
	return err
}

func members(ctx context.Context, ids []string, active bool) (map[string]string, error) {
	names := map[string]string{}
	if len(ids) == 0 {
		return names, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT u.id, u.display_name FROM users u WHERE u.id IN ").AddList(ids)
	if active {
		s.Add(" AND u.status = 'active'")
	}
	found, err := database.Select(ctx, db, func(row database.Row) (known [2]string, err error) { return known, row.Scan(&known[0], &known[1]) }, s)
	for _, known := range found {
		names[known[0]] = known[1]
	}
	return names, err
}

type status string

const (
	sending status = "sending"
	sent    status = "sent"
	failed  status = "failed"
)

type delivery struct {
	ID           string        `json:"id" db:"id,key"`
	ScheduleID   string        `json:"schedule_id" db:"schedule_id"`
	ReportID     string        `json:"-" db:"report_id"`
	UserID       string        `json:"user_id" db:"user_id"`
	ScheduledFor clock.Moment  `json:"scheduled_for" db:"scheduled_for"`
	Status       status        `json:"status" db:"status"`
	Rows         *int          `json:"row_count" db:"row_count"`
	Reason       *string       `json:"failure_reason" db:"failure_reason"`
	CreatedAt    clock.Moment  `json:"-" db:"created_at"`
	FinishedAt   *clock.Moment `json:"finished_at" db:"finished_at"`
}

var deliveries = table.New[delivery]("report_deliveries")

func deliveriesOf(ctx context.Context, scheduleID string, page httpapi.Page) ([]delivery, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := count(ctx, db, "SELECT COUNT(*) FROM report_deliveries WHERE schedule_id = ?", scheduleID)
	if err != nil || total == 0 {
		return nil, 0, err
	}
	found, err := deliveries.Select(ctx, db, "WHERE schedule_id = ? ORDER BY scheduled_for DESC, id DESC LIMIT ? OFFSET ?", scheduleID, page.Size, page.Offset())
	return found, total, err
}

const oneDelivery = "schedule_id = ? AND user_id = ? AND scheduled_for = ?"

func (o *order) handled(ctx context.Context, q database.Querier, lock string) (bool, error) {
	known, err := database.First(ctx, q, database.Value[string], "SELECT status FROM report_deliveries WHERE "+oneDelivery+lock, o.ScheduleID, o.UserID, o.ScheduledFor)
	return known != nil && status(*known) != failed, err
}

func (o *order) release(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM report_deliveries WHERE "+oneDelivery+" AND status = 'sending'", o.ScheduleID, o.UserID, o.ScheduledFor)
	return err
}

func (o *order) save(ctx context.Context, tx *database.Tx, outcome *delivery) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO report_deliveries (id, schedule_id, report_id, user_id, scheduled_for, status, row_count, failure_reason, created_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) AS new ON DUPLICATE KEY UPDATE status = new.status, row_count = new.row_count, failure_reason = new.failure_reason, finished_at = new.finished_at`,
		clock.NewID(), o.ScheduleID, o.ReportID, o.UserID, o.ScheduledFor, string(outcome.Status), outcome.Rows, outcome.Reason, clock.Now(), outcome.FinishedAt)
	return err
}

func dueSchedules(ctx context.Context, now time.Time) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT id FROM report_schedules WHERE is_active AND next_run_at <= ? ORDER BY next_run_at, id LIMIT ?", now, mostDue)
}

func lockDue(ctx context.Context, tx *database.Tx, id string, now time.Time) (*schedule, error) {
	found, err := schedules.First(ctx, tx, "WHERE id = ? AND is_active AND next_run_at <= ? FOR UPDATE OF report_schedules SKIP LOCKED", id, now)
	return found.ordered(), err
}

func (s *schedule) advance(ctx context.Context, tx *database.Tx, next, now time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE report_schedules SET next_run_at = ?, last_run_at = ? WHERE id = ?", next, now, s.ID)
	return err
}

type person struct {
	name   string
	email  string
	locale *string
}

func personOf(ctx context.Context, id string) (*person, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found person, err error) {
		return found, row.Scan(&found.name, &found.email, &found.locale)
	}, "SELECT u.display_name, u.email, COALESCE(u.locale, o.locale) FROM users u LEFT JOIN organization_settings o ON o.id = 1 WHERE u.id = ? AND u.status = 'active'", id)
}

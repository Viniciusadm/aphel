package reports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/exports"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mail"
	"aphel/organization"
	"aphel/query"
	"aphel/tenant"
)

const (
	dispatchJob    = "report_schedules.dispatch"
	deliverJob     = "report_schedule.deliver"
	mostDue        = 200
	mostAttempts   = 3
	longestReason  = 500
	heaviestAttach = 5 << 20
)

type order struct {
	ScheduleID   string    `json:"schedule_id"`
	ReportID     string    `json:"report_id"`
	UserID       string    `json:"user_id"`
	ScheduledFor time.Time `json:"scheduled_for"`
}

func (o *order) job() jobs.Job {
	return jobs.Job{
		Kind: deliverJob, MaxAttempts: mostAttempts, UniqueKey: fmt.Sprintf("report_delivery:%s:%s:%d", o.ScheduleID, o.UserID, o.ScheduledFor.Unix()),
		Payload: map[string]any{"schedule_id": o.ScheduleID, "report_id": o.ReportID, "user_id": o.UserID, "scheduled_for": clock.Micros(o.ScheduledFor)},
	}
}

func dispatch(ctx context.Context, _ jobs.Reserved) error {
	now := clock.Now()
	due, err := dueSchedules(ctx, now)
	if err != nil || len(due) == 0 {
		return err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for _, id := range due {
		if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return send(ctx, tx, id, zone, now) }); err != nil {
			return err
		}
	}
	return nil
}

func send(ctx context.Context, tx *database.Tx, id string, zone *time.Location, now time.Time) error {
	row, err := lockDue(ctx, tx, id, now)
	if err != nil || row == nil {
		return err
	}
	for _, user := range row.Recipients {
		wanted := &order{row.ID, row.ReportID, user, row.NextRunAt.Time}
		if _, err := jobs.Enqueue(ctx, tx, wanted.job()); err != nil {
			return err
		}
	}
	return row.advance(ctx, tx, row.next(zone, now), now)
}

type prepared struct {
	message   mail.Message
	rows      int
	requester *string
	refusal   string
}

func deliver(ctx context.Context, job jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	var wanted order
	if err := job.Read(&wanted); err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if handled, err := wanted.handled(ctx, db, ""); err != nil || handled {
		return err
	}
	ready, err := wanted.prepare(ctx)
	if err != nil || ready == nil {
		return err
	}
	if ready.refusal != "" {
		return wanted.finish(ctx, ready, ready.refusal)
	}
	claimed := false
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		handled, err := wanted.handled(ctx, tx, " FOR UPDATE")
		if err != nil || handled {
			return err
		}
		claimed = true
		return wanted.save(ctx, tx, &delivery{Status: sending})
	})
	if err != nil || !claimed {
		return err
	}
	failure := mail.Send(ctx, ready.message)
	switch {
	case failure == nil:
		return wanted.finish(ctx, ready, "")
	case job.Attempt >= job.MaxAttempts:
		return cmp.Or(wanted.finish(ctx, ready, "e-mail not sent: "+failure.Error()), failure)
	}
	return cmp.Or(wanted.release(ctx), failure)
}

func shortened(reason string) string {
	letters := []rune(reason)
	return string(letters[:min(len(letters), longestReason)])
}

func (o *order) finish(ctx context.Context, ready *prepared, refusal string) error {
	now := clock.Now()
	outcome, action := &delivery{Status: sent, Rows: &ready.rows, FinishedAt: &clock.Moment{Time: now}}, "report_schedule.delivered"
	if refusal != "" {
		outcome.Status, outcome.Rows, outcome.Reason, action = failed, nil, new(shortened(refusal)), "report_schedule.delivery_failed"
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := o.save(ctx, tx, outcome); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: scheduleType, ID: o.ScheduleID}, Type: action,
			Payload: map[string]any{
				"report_id": o.ReportID, "recipient_id": o.UserID, "requested_by": ready.requester, "scheduled_for": clock.Text(o.ScheduledFor),
				"row_count": outcome.Rows, "failure_reason": outcome.Reason,
			},
		})
	})
}

func refusedReading(err error) bool {
	var known *fault.Error
	if !errors.As(err, &known) {
		return false
	}
	return known.Code != "" || known.Kind == fault.Forbidden || known.Kind == fault.NotFound || known.Kind == fault.Validation
}

func (o *order) prepare(ctx context.Context) (*prepared, error) {
	row, err := findSchedule(ctx, o.ScheduleID)
	if err != nil || row == nil || row.ReportID != o.ReportID || !row.sends(o.UserID) {
		return nil, err
	}
	ready := &prepared{requester: row.CreatedBy}
	refused := func(reason string) (*prepared, error) {
		ready.refusal = reason
		return ready, nil
	}
	scope, err := scopeOf(ctx, o.UserID)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		return refused("the recipient is no longer an active member of the organization")
	}
	report, err := findReport(ctx, o.ReportID)
	if err != nil || report == nil {
		return nil, err
	}
	if !report.audience().VisibleTo(scope) {
		return refused("the recipient can no longer see this report")
	}
	if seen, err := report.reaches(ctx, scope); err != nil {
		return nil, err
	} else if !seen {
		return refused("the recipient can no longer read this record type")
	}
	recipient, err := personOf(ctx, o.UserID)
	if err != nil {
		return nil, err
	}
	if recipient == nil {
		return refused("the recipient has no active account")
	}
	wanted, err := report.Definition.overridden(&overrides{Preset: row.Preset})
	if err != nil {
		return refused(err.Error())
	}
	result, err := query.RunAggregate(access.With(ctx, scope), wanted)
	if refusedReading(err) {
		return refused("the report could not run with the recipient permissions: " + err.Error())
	}
	if err != nil {
		return nil, err
	}
	ready.rows = len(result.Rows)
	ready.message, err = report.letter(ctx, recipient, result)
	return ready, err
}

func (r *Report) letter(ctx context.Context, recipient *person, result *query.Aggregated) (mail.Message, error) {
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return mail.Message{}, err
	}
	brand, err := mail.BrandOf(ctx)
	if err != nil {
		return mail.Message{}, err
	}
	var attached []mail.Attachment
	note := attachedNote
	switch file, err := r.encode(result, exports.XLSX); {
	case err != nil:
		slog.WarnContext(ctx, "a scheduled report spreadsheet could not be encoded", "report", r.ID, "error", err)
		note = unavailableNote
	case len(file.content) > heaviestAttach:
		note = heavyNote
	default:
		attached = []mail.Attachment{{Name: file.name, Type: file.kind, Content: file.content}}
	}
	message, err := write(&letter{brand: brand, recipient: recipient, report: r.Name, result: result, link: settings.AppLink("/reports/saved/" + r.ID), note: note})
	message.Attachments = attached
	return message, err
}

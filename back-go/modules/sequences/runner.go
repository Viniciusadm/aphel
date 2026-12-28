package sequences

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/calendar"
	"aphel/contracts/crm"
	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/period"
	"aphel/query"
	"aphel/text"
	"aphel/worktime"
)

const (
	tickJob          = "sequences.tick"
	stepJob          = "sequence.step"
	stepExecuted     = "sequence.step_executed"
	dispatchedAtOnce = 500
	stepAttempts     = 3
	longestFailure   = 500
	day              = 24 * time.Hour
)

type runStatus string

const (
	running runStatus = "running"
	sent    runStatus = "sent"
	created runStatus = "created"
	failed  runStatus = "failed"
)

type run struct {
	id, sequenceID, enrollmentID             string
	stepID                                   *string
	position                                 uint32
	kind                                     stepKind
	status                                   runStatus
	contactID                                string
	mailboxID, emailID, threadID, activityID *string
	failure                                  *string
	executedAt                               time.Time
}

var (
	everyone   = &access.Visibility{Reach: access.Organization}
	errUndone  = errors.New("the transaction of a hook is always undone")
	hookedStep = module.PluginHook{
		Key: "sequence.step_running", RecordType: crm.Contact, Kind: module.Veto,
		Description: "Before a sequence step runs for an enrolled contact; values: { enrollment_id, sequence_id, contact_id, enrolled_by, position, kind, template_id }. A definitive error removes the contact from the sequence, a transient one retries the step",
	}
	stepRunning    = &module.Hook[visit]{Key: "StepRunning", Args: "RunningStep", Kind: module.Veto}
	stepForPlugins = stepRunning.Forward(module.Forwarding[visit]{
		Hook:     hookedStep,
		RecordID: func(running *visit) string { return running.enrollment.ContactID },
		Values: func(running *visit) any {
			return map[string]any{
				"enrollment_id": running.enrollment.ID, "sequence_id": running.sequence.ID, "contact_id": running.enrollment.ContactID, "enrolled_by": running.enrollment.EnrolledBy,
				"position": running.enrollment.Position, "kind": running.step.Kind, "template_id": running.step.TemplateID,
			}
		},
	})
)

type visit struct {
	enrollment *enrollment
	sequence   *sequence
	step       *step
	now        time.Time
	retries    bool
}

func dispatch(ctx context.Context, _ jobs.Reserved) error {
	due, err := dueEnrollments(ctx, clock.Now())
	if err != nil {
		return err
	}
	for _, id := range due {
		_, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: stepJob, Payload: map[string]any{"enrollment_id": id}, MaxAttempts: stepAttempts, UniqueKey: stepJob + ":" + id})
		if err != nil {
			return err
		}
	}
	return nil
}

func runStep(ctx context.Context, job jobs.Reserved) error {
	var asked struct {
		EnrollmentID string `json:"enrollment_id"`
	}
	id, valid := "", false
	if json.Unmarshal(job.Payload, &asked) == nil {
		id, valid = clock.ParseID(asked.EnrollmentID)
	}
	if !valid {
		return nil
	}
	now := clock.Now()
	current, err := findEnrollment(ctx, id)
	if err != nil || current == nil || current.Status != active || current.NextRunAt == nil || current.NextRunAt.After(now) {
		return err
	}
	followed, err := findSequence(ctx, current.SequenceID)
	if err != nil || followed == nil || !followed.Active {
		return err
	}
	visited := &visit{enrollment: current, sequence: followed, now: now, retries: job.Attempt < job.MaxAttempts}
	if int(current.Position) >= len(followed.Steps) {
		return visited.complete(ctx)
	}
	visited.step = &followed.Steps[current.Position]
	return visited.perform(ctx)
}

func (v *visit) perform(ctx context.Context) error {
	if v.step.Kind == wait {
		return v.waitDays(ctx)
	}
	earlier, err := findRun(ctx, v.enrollment.ID, v.enrollment.Position)
	if err != nil {
		return err
	}
	if earlier != nil {
		return v.recover(ctx, earlier)
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	member, err := app.LoadScope(ctx, v.enrollment.EnrolledBy)
	if err != nil {
		return err
	}
	if member == nil {
		return v.exit(ctx, enrollerUnavailable, nil)
	}
	acting := access.With(ctx, member)
	reached, err := findContact(acting, v.enrollment.recordType, v.enrollment.ContactID)
	if err != nil {
		return err
	}
	if reached == nil || reached.archived {
		return v.exit(ctx, contactUnavailable, nil)
	}
	if err := v.allowed(acting); err != nil {
		if !definitive(err) {
			return err
		}
		slog.InfoContext(ctx, "sequence step vetoed", "error", err, "enrollment_id", v.enrollment.ID)
		return v.exit(ctx, removed, nil)
	}
	if v.step.Kind == autoEmail {
		return v.email(ctx, acting, reached)
	}
	return v.assign(ctx, acting)
}

func (v *visit) waitDays(ctx context.Context) error {
	hours, err := v.hours(ctx)
	if err != nil {
		return err
	}
	next, found := hours.AddWorkingDays(v.now, int(v.step.WaitDays))
	if !found {
		next = v.now.Add(time.Duration(v.step.WaitDays) * day)
	}
	return v.advance(ctx, nil, next)
}

func (v *visit) hours(ctx context.Context) (*worktime.WorkingTime, error) {
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	organization, err := calendar.BusinessTime(ctx, calendar.Selector{})
	if err != nil {
		return nil, err
	}
	hours := v.sequence.hours(zone)
	if organization != nil {
		hours.Close(organization.ClosedDays()...)
	}
	return hours, nil
}

func (v *visit) allowed(ctx context.Context) error {
	used, err := stepRunning.Used(ctx)
	if err != nil || !used {
		return err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := stepRunning.Run(ctx, tx, v); err != nil {
			return err
		}
		return errUndone
	})
	if errors.Is(err, errUndone) {
		return nil
	}
	return err
}

func definitive(err error) bool {
	known := fault.From(err)
	switch known.Code {
	case mailboxes.CodeProviderUnavailable, fault.CodeConcurrent:
		return false
	case "":
		switch known.Kind {
		case fault.Validation, fault.Forbidden, fault.NotFound, fault.Conflict:
			return true
		}
		return false
	}
	return true
}

func (v *visit) newRun(mailbox *string) *run {
	return &run{
		id: clock.NewID(), sequenceID: v.sequence.ID, enrollmentID: v.enrollment.ID, stepID: &v.step.ID, position: v.enrollment.Position, kind: v.step.Kind, status: running,
		contactID: v.enrollment.ContactID, mailboxID: mailbox, executedAt: v.now,
	}
}

func (v *visit) email(ctx, acting context.Context, reached *contact) error {
	if reached.email == nil {
		return v.exit(ctx, contactUnavailable, nil)
	}
	refused, err := objects(ctx, *reached.email)
	if err != nil {
		return err
	}
	if refused {
		return v.exit(ctx, objection, nil)
	}
	hours, err := v.hours(ctx)
	if err != nil {
		return err
	}
	tomorrow, found := hours.NextDayOpen(v.now)
	if !found {
		tomorrow = v.now.Add(day)
	}
	opening, found := hours.NextOpen(v.now)
	if !found {
		opening = tomorrow
	}
	if opening.After(v.now) {
		return postpone(ctx, v.enrollment, opening)
	}
	today := period.StartOfDay(hours.Zone, hours.LocalDate(v.now))
	already, err := emailsSince(ctx, "contact_id", v.enrollment.ContactID, today)
	if err != nil {
		return err
	}
	if already > 0 {
		return postpone(ctx, v.enrollment, tomorrow)
	}
	mailbox, err := sendableMailbox(ctx, v.enrollment.EnrolledBy, v.enrollment.MailboxID)
	if err != nil {
		return err
	}
	if mailbox == nil {
		return v.exit(ctx, sendFailed, nil)
	}
	used, err := emailsSince(ctx, "mailbox_id", *mailbox, today)
	if err != nil {
		return err
	}
	if used >= uint64(v.sequence.DailyLimit) {
		return postpone(ctx, v.enrollment, tomorrow)
	}
	return v.execute(ctx, v.newRun(mailbox), sent, func(made *run) error { return v.send(acting, *reached.email, made) })
}

func (v *visit) assign(ctx, acting context.Context) error {
	return v.execute(ctx, v.newRun(nil), created, func(made *run) error { return v.createTask(acting, made) })
}

func (v *visit) execute(ctx context.Context, made *run, done runStatus, work func(*run) error) error {
	claimed, err := claimRun(ctx, made)
	if err != nil || !claimed {
		return err
	}
	if err := work(made); err != nil {
		return v.failed(ctx, made, err)
	}
	made.status = done
	return v.advance(ctx, made, v.now)
}

func (v *visit) failed(ctx context.Context, made *run, problem error) error {
	if v.retries && !definitive(problem) {
		if err := releaseRun(ctx, made); err != nil {
			return err
		}
		return problem
	}
	slog.WarnContext(ctx, "sequence step failed", "error", problem, "enrollment_id", made.enrollmentID)
	made.status, made.failure = failed, new(text.Cut(fault.From(problem).Public(), longestFailure))
	return v.exit(ctx, failureOf(made.kind), made)
}

func failureOf(kind stepKind) exitReason {
	if kind == autoEmail {
		return sendFailed
	}
	return stepFailed
}

func (v *visit) recover(ctx context.Context, earlier *run) error {
	switch earlier.status {
	case failed:
		return v.exit(ctx, failureOf(earlier.kind), nil)
	case running:
		earlier.status, earlier.failure = failed, new("the step was interrupted before it finished")
	}
	return v.advance(ctx, earlier, v.now)
}

func (v *visit) current(ctx context.Context, tx *database.Tx) (*enrollment, error) {
	current, err := lockEnrollment(ctx, tx, v.enrollment.ID, everyone)
	if err != nil || current == nil || current.Status != active || current.Position != v.enrollment.Position {
		return nil, err
	}
	return current, nil
}

func (v *visit) complete(ctx context.Context) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := v.current(ctx, tx)
		if err != nil || current == nil {
			return err
		}
		after := *current
		after.finish(v.now)
		return after.save(ctx, tx, current, completed, v.now)
	})
}

func (e *enrollment) finish(now time.Time) {
	e.Status, e.CompletedAt, e.NextRunAt = finished, &clock.Moment{Time: now}, nil
}

func (v *visit) advance(ctx context.Context, done *run, next time.Time) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		current, err := v.current(ctx, tx)
		if err != nil || current == nil {
			return err
		}
		after := *current
		if done != nil {
			if err := saveRun(ctx, tx, done, v.now); err != nil {
				return err
			}
			if done.emailID != nil {
				after.lastEmailID = done.emailID
			}
			if done.mailboxID != nil {
				after.MailboxID = done.mailboxID
			}
		}
		after.Position++
		after.NextRunAt, after.UpdatedAt = &clock.Moment{Time: next}, clock.Moment{Time: v.now}
		over := int(after.Position) >= len(v.sequence.Steps)
		if over {
			after.finish(v.now)
		}
		if err := saveEnrollment(ctx, tx, &after); err != nil {
			return err
		}
		if done != nil {
			if err := after.executed(ctx, tx, done); err != nil {
				return err
			}
		}
		if !over {
			return nil
		}
		return after.announce(ctx, tx, completed, current.changesTo(&after))
	})
}

func (e *enrollment) executed(ctx context.Context, tx *database.Tx, done *run) error {
	err := change.Publish(ctx, tx, change.Mutation{Record: e.subject(), Type: stepExecuted, Payload: map[string]any{
		"sequence_id": e.SequenceID, "enrollment_id": e.ID, "contact_id": e.ContactID, "position": done.position, "kind": done.kind, "status": done.status,
		"email_id": done.emailID, "activity_id": done.activityID, "records": []change.Ref{*e.subject()},
	}})
	if err != nil {
		return err
	}
	return e.audit(ctx, tx, stepExecuted, []change.Field{
		{Field: "position", Old: done.position, New: done.position + 1}, {Field: "kind", New: done.kind}, {Field: "status", New: done.status},
	})
}

func (v *visit) exit(ctx context.Context, reason exitReason, done *run) error {
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if done != nil {
			if err := saveRun(ctx, tx, done, v.now); err != nil {
				return err
			}
		}
		return exitIn(ctx, tx, []string{v.enrollment.ID}, reason, v.now)
	})
}

func exitIn(ctx context.Context, tx *database.Tx, ids []string, reason exitReason, now time.Time) error {
	found, err := lockLive(ctx, tx, ids)
	if err != nil {
		return err
	}
	for index := range found {
		after := found[index]
		after.exit(reason, now)
		if err := after.save(ctx, tx, &found[index], exited, now); err != nil {
			return err
		}
	}
	return nil
}

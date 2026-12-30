package automations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
	"aphel/text"
)

const (
	runKind        = "automation.run"
	runAttempts    = 5
	deepestChain   = 5
	mostPerRecord  = 20
	windowMinutes  = 60
	lockNameLength = 20
)

type runJob struct {
	AutomationID string             `json:"automation_id"`
	Version      int                `json:"version"`
	TriggerKey   string             `json:"trigger_key"`
	RecordType   string             `json:"record_type"`
	RecordID     string             `json:"record_id"`
	Moment       *automation.Moment `json:"context"`
	Causation    *change.Causation  `json:"causation"`
}

func (j *runJob) queued() jobs.Job {
	return jobs.Job{Kind: runKind, Payload: j, MaxAttempts: runAttempts, UniqueKey: "automation:" + j.AutomationID + ":" + j.TriggerKey}
}

func (r *run) resumed() *runJob {
	moment := r.Moment
	if moment == nil {
		moment = &automation.Moment{Trigger: r.Trigger}
	}
	return &runJob{AutomationID: r.AutomationID, Version: r.Version, TriggerKey: r.TriggerKey, RecordType: r.RecordType, RecordID: r.RecordID, Moment: moment}
}

func (j *runJob) opened() *run {
	started := &run{
		ID: clock.NewID(), AutomationID: j.AutomationID, Version: j.Version, TriggerKey: j.TriggerKey, EventID: j.Moment.EventID, Trigger: j.Moment.Trigger,
		RecordType: j.RecordType, RecordID: j.RecordID, Status: running, Chain: []string{}, StartedAt: clock.Moment{Time: clock.Now()}, Moment: j.Moment,
	}
	if j.Causation != nil {
		started.Depth, started.Chain = int(j.Causation.Depth)+1, append(started.Chain, j.Causation.Chain...)
	}
	return started
}

func start(ctx context.Context, live *version, key string, record change.Ref, moment *automation.Moment) (started *run, isNew bool, err error) {
	job := &runJob{AutomationID: live.AutomationID, Version: live.Number, TriggerKey: key, RecordType: record.Type, RecordID: record.ID, Moment: moment}
	started = job.opened()
	existing, err := insertRun(ctx, started)
	if err != nil || existing != nil {
		return existing, false, err
	}
	_, err = jobs.EnqueueNow(ctx, job.queued())
	return started, true, err
}

func (j *runJob) load(ctx context.Context) (*run, error) {
	found, err := findRunBy(ctx, j.AutomationID, j.TriggerKey)
	if err != nil || found != nil {
		return found, err
	}
	started := j.opened()
	existing, err := insertRun(ctx, started)
	if err != nil || existing != nil {
		return existing, err
	}
	return started, nil
}

func process(ctx context.Context, reserved jobs.Reserved) error {
	var job runJob
	if err := reserved.Read(&job); err != nil {
		return fault.New(fault.Validation, "", "invalid automation run: "+err.Error())
	}
	ctx = access.With(ctx, access.System())
	err := job.execute(ctx, reserved.Attempt < reserved.MaxAttempts)
	if err == nil || reserved.Attempt < reserved.MaxAttempts {
		return err
	}
	found, lookup := findRunBy(ctx, job.AutomationID, job.TriggerKey)
	if lookup != nil {
		return lookup
	}
	if found != nil && !found.Status.finished() {
		message := stepError(err)
		if saved := found.finish(ctx, failed, nil, &message); saved != nil {
			return saved
		}
	}
	return err
}

func (r *run) finish(ctx context.Context, status RunStatus, reason *Reason, problem *string) error {
	if problem != nil {
		shortened := text.Cut(*problem, longestError)
		problem = &shortened
	}
	r.Status, r.Reason, r.Error = status, reason, problem
	r.FinishedAt, r.ResumeAt, r.WaitingStep = &clock.Moment{Time: clock.Now()}, nil, nil
	return r.save(ctx)
}

func (r *run) lockName() string {
	digest := sha256.Sum256([]byte(r.AutomationID + ":" + r.RecordID))
	return "aphel_auto_" + hex.EncodeToString(digest[:lockNameLength])
}

func (j *runJob) execute(ctx context.Context, retries bool) error {
	subject, err := findAutomation(ctx, j.AutomationID)
	if err != nil || subject == nil {
		return err
	}
	live, err := findVersion(ctx, subject.ID, j.Version)
	if err != nil || live == nil {
		return err
	}
	found, err := j.load(ctx)
	if err != nil || !found.Status.open() {
		return err
	}
	locked, err := exclusively(ctx, found.lockName(), func() error {
		return found.locked(ctx, subject, live, j.Moment.Trigger, retries)
	})
	if err == nil && !locked {
		err = fault.New(fault.Conflict, "", "another run of this automation is processing the same record")
	}
	return err
}

func (r *run) locked(ctx context.Context, subject *Automation, live *version, trigger string, retries bool) error {
	fresh, err := findRun(ctx, r.ID)
	if err != nil {
		return err
	}
	if fresh == nil {
		return fault.New(fault.Internal, "", "automation run disappeared while acquiring its lock")
	}
	if *r = *fresh; !r.Status.open() {
		return nil
	}
	current, err := findAutomation(ctx, subject.ID)
	if err != nil {
		return err
	}
	reason, err := r.refusal(ctx, current)
	if err != nil {
		return err
	}
	if reason != "" {
		return r.skip(ctx, subject, reason)
	}
	r.Attempts++
	if err := r.save(ctx); err != nil {
		return err
	}
	acting, err := r.asPublisher(ctx, live)
	if err != nil {
		return err
	}
	if acting == nil {
		return r.skip(ctx, subject, publisherGone)
	}
	e, err := newEngine(acting, subject, r.ID, r.Depth, r.subject(), r.Moment)
	if err != nil {
		return err
	}
	if !e.available && trigger != automation.RecordDeleted {
		found, err := loadRecord(ctx, r.subject())
		if err != nil {
			return err
		}
		if found != nil {
			return r.skip(ctx, subject, recordNotAccessible)
		}
		return r.skip(ctx, subject, recordNotFound)
	}
	if e.previous, err = stepsOf(ctx, r.ID); err != nil {
		return err
	}
	e.definition, e.keep = &live.Definition, r.record
	result, _, err := e.run(acting)
	if err != nil {
		return err
	}
	return r.conclude(ctx, result, retries)
}

func (r *run) subject() change.Ref { return change.Ref{Type: r.RecordType, ID: r.RecordID} }

func (r *run) refusal(ctx context.Context, current *Automation) (Reason, error) {
	switch {
	case current == nil || current.Status != active:
		return automationInactive, nil
	case r.Depth > deepestChain:
		return maxDepth, nil
	case slices.Contains(r.Chain, current.ID):
		return causationCycle, nil
	}
	recent, err := countRecent(ctx, r, clock.Now().Add(-windowMinutes*time.Minute))
	if err == nil && recent > mostPerRecord {
		return rateLimited, nil
	}
	return "", err
}

func publisherOf(ctx context.Context, live *version) (*access.Scope, error) {
	if live.PublishedBy == nil {
		return nil, nil
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, *live.PublishedBy)
	if err != nil || scope == nil {
		return nil, err
	}
	return scope.ActingAs(access.AutomationService, live.AutomationID), nil
}

func (r *run) asPublisher(ctx context.Context, live *version) (context.Context, error) {
	scope, err := publisherOf(ctx, live)
	if err != nil || scope == nil {
		return nil, err
	}
	known := change.From(ctx)
	known.Causation = &change.Causation{
		ExecutorKind: access.AutomationService, ExecutorID: r.AutomationID, RunID: r.ID, Depth: uint32(r.Depth),
		Chain: append(slices.Clone(r.Chain), r.AutomationID),
	}
	acting := change.With(access.With(ctx, scope), known)
	if r.EventID == nil {
		return acting, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	event, err := change.FindEvent(ctx, db, *r.EventID)
	if err != nil || event == nil {
		return acting, err
	}
	if event.Execution != nil {
		return event.Execution.Within(acting), nil
	}
	return change.EventOrigin(event).Within(acting), nil
}

func (r *run) conclude(ctx context.Context, result outcome, retries bool) error {
	switch {
	case result.resumeAt != nil:
		r.Status, r.ResumeAt, r.WaitingStep, r.Error = onHold, &clock.Moment{Time: *result.resumeAt}, &result.waiting, nil
		return r.save(ctx)
	case !result.failed:
		return r.finish(ctx, succeeded, nil, nil)
	case !result.retry || !retries:
		return r.finish(ctx, failed, nil, &result.failure)
	}
	r.Error = &result.failure
	if err := r.save(ctx); err != nil {
		return err
	}
	return fault.New(fault.Persistence, "", "automation step failed, retrying: "+result.failure)
}

func (r *run) skip(ctx context.Context, subject *Automation, reason Reason) error {
	if err := r.finish(ctx, skipped, &reason, nil); err != nil || !reason.protects() {
		return err
	}
	noticed, err := recentlySkipped(ctx, r, reason, clock.Now().Add(-windowMinutes*time.Minute))
	if err != nil || noticed {
		return err
	}
	recipients := []string{}
	if subject.CreatedBy != nil {
		recipients = append(recipients, *subject.CreatedBy)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return change.Publish(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: recordType, ID: subject.ID}, Type: "automation.run_skipped",
			Payload: map[string]any{
				"automation_id": subject.ID, "name": subject.Name, "run_id": r.ID, "reason": reason, "depth": r.Depth,
				"record_type": r.RecordType, "record_id": r.RecordID, "recipients": recipients,
			},
		})
	})
}

func deletedKind(eventType string) string {
	kind, deleted := strings.CutSuffix(eventType, ".deleted")
	if !deleted {
		return ""
	}
	return kind
}

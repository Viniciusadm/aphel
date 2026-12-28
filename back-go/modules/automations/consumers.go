package automations

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
)

const (
	triggersFor = 5 * time.Minute
	ownEvents   = "automation."
	pluginEvent = "plugin."
)

type activeTriggers struct {
	lock     sync.Mutex
	pairs    [][2]string
	loadedAt time.Time
}

var remembered = tenant.NewLocal(func() *activeTriggers { return &activeTriggers{} })

func (a *activeTriggers) current(ctx context.Context) ([][2]string, error) {
	a.lock.Lock()
	defer a.lock.Unlock()
	if time.Since(a.loadedAt) < triggersFor {
		return a.pairs, nil
	}
	pairs, err := activePairs(ctx)
	if err == nil {
		a.pairs, a.loadedAt = pairs, time.Now()
	}
	return pairs, err
}

func (a *activeTriggers) forget() {
	a.lock.Lock()
	defer a.lock.Unlock()
	a.loadedAt = time.Time{}
}

func wanted(ctx context.Context, eventType string) bool {
	known, err := remembered.In(ctx)
	if err != nil {
		return true
	}
	if strings.HasPrefix(eventType, ownEvents) {
		known.forget()
	}
	if strings.HasPrefix(eventType, pluginEvent) {
		return true
	}
	triggers, err := automation.Triggers(ctx)
	if err != nil {
		return true
	}
	listening := map[string]bool{}
	for _, trigger := range triggers {
		if trigger.Listens != nil && trigger.Listens(eventType) {
			listening[trigger.Key] = true
		}
	}
	if len(listening) == 0 {
		return false
	}
	pairs, err := known.current(ctx)
	if err != nil {
		slog.WarnContext(ctx, "failed to load active automation triggers", "error", err)
		return true
	}
	for _, pair := range pairs {
		if listening[pair[1]] && concerns(pair[0], pair[1], eventType) {
			return true
		}
	}
	return false
}

func concerns(kind, trigger, eventType string) bool {
	if trigger != automation.RecordCreated && trigger != automation.RecordUpdated && trigger != automation.RecordDeleted {
		return true
	}
	prefix := eventType[:max(strings.LastIndex(eventType, "."), 0)]
	return !strings.Contains(prefix, ".") || !recordVerb(eventType) || prefix == kind
}

func recordVerb(eventType string) bool {
	return strings.HasSuffix(eventType, ".created") || strings.HasSuffix(eventType, ".updated") || strings.HasSuffix(eventType, ".deleted")
}

func react(ctx context.Context, event change.Event) error {
	ctx = access.With(ctx, access.System())
	triggers, err := automation.Triggers(ctx)
	if err != nil {
		return err
	}
	for _, trigger := range triggers {
		if trigger.Listens == nil || trigger.Candidates == nil || !trigger.Listens(event.Type) {
			continue
		}
		candidates, err := trigger.Candidates(ctx, &event)
		if err != nil {
			return err
		}
		for index := range candidates {
			if err := triggered(ctx, trigger, &candidates[index], &event); err != nil {
				return err
			}
		}
	}
	return nil
}

func triggered(ctx context.Context, trigger *automation.Trigger, candidate *automation.Candidate, event *change.Event) error {
	found, err := activeFor(ctx, candidate.Record.Type, trigger.Key)
	if err != nil {
		return err
	}
	for index := range found {
		live := &found[index].version
		if event.OccurredAt.Before(live.PublishedAt.Time) || trigger.Accepts != nil && !trigger.Accepts(&live.Trigger, candidate) {
			continue
		}
		job := &runJob{
			AutomationID: live.AutomationID, Version: live.Number, TriggerKey: event.ID + ":" + candidate.Record.ID,
			RecordType: candidate.Record.Type, RecordID: candidate.Record.ID, Moment: &candidate.Moment, Causation: event.Causation,
		}
		if _, err := jobs.EnqueueNow(ctx, job.queued()); err != nil {
			return err
		}
	}
	return nil
}

func deletesSubject(ctx context.Context, eventType string) bool {
	kind := deletedKind(eventType)
	if kind == "" {
		return false
	}
	registry, err := module.Registry(ctx)
	return err != nil || automation.Automatable(registry.Find(kind))
}

func cancelOfDeleted(ctx context.Context, event change.Event) error {
	if event.Record == nil || deletedKind(event.Type) != event.Record.Type {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx *database.Tx) error {
		stopped, err := waiting{record: event.Record}.cancel(ctx, tx, recordDeleted, clock.Now())
		if stopped > 0 {
			slog.InfoContext(ctx, "waiting automation runs cancelled", "runs", stopped, "record", event.Record.ID)
		}
		return err
	})
}

func catchesUp(ctx context.Context, eventType string) bool {
	planners, err := module.Extensions[*automation.TimePlanner](ctx)
	if err != nil {
		return true
	}
	for _, planner := range planners {
		if planner.CatchUp != nil && planner.CatchUp.Event == eventType {
			return true
		}
	}
	return false
}

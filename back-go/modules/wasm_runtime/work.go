package wasm_runtime

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
)

const (
	committedJob = "plugin.committed"
	scheduleJob  = "plugin.schedule"
	tickJob      = "wasm_runtime.tick"
	eventsName   = "wasm_runtime.events"

	lookback     = 5 * time.Minute
	ahead        = time.Minute
	mostDue      = 60
	mostUpcoming = 12
	runAttempts  = 3
)

type executionRef struct {
	ID string `json:"id"`
}

type scheduledRun struct {
	Plugin string `json:"plugin"`
	Name   string `json:"name"`
	Slot   string `json:"slot"`
}

type slotInput struct {
	Name string `json:"name"`
	Slot string `json:"slot"`
}

var handlers = map[string]jobs.Handler{
	committedJob:   runCommitted,
	guest.EventJob: runEvent,
	scheduleJob:    runSchedule,
	tickJob:        tick,
	guest.EffectJob: func(ctx context.Context, job jobs.Reserved) error {
		var wanted executionRef
		if err := job.Read(&wanted); err != nil {
			return err
		}
		return guest.RunEffect(ctx, wanted.ID)
	},
}

func hasConsumers(ctx context.Context, kind string) bool {
	current, err := catalog.Current(ctx)
	return err != nil || len(current.Consumers(kind)) > 0
}

func consume(ctx context.Context, event change.Event) error {
	current, err := catalog.Current(ctx)
	if err != nil {
		return err
	}
	consumers := slices.DeleteFunc(current.Consumers(event.Type), func(plugin *catalog.Plugin) bool {
		own := event.Actor.Is(access.PluginService) && event.Actor.ID != nil && *event.Actor.ID == plugin.Key
		return own || event.Execution != nil && slices.Contains(event.Execution.Chain, plugin.Key)
	})
	if len(consumers) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, plugin := range consumers {
			if err := keepEvent(ctx, tx, plugin.Key, &event); err != nil {
				return err
			}
		}
		return nil
	})
}

func keepEvent(ctx context.Context, tx *database.Tx, plugin string, event *change.Event) error {
	origin := event.Execution
	if origin == nil {
		origin = change.EventOrigin(event)
	}
	execution, err := change.PluginExecutionBy(origin, plugin, "event", &event.Actor)
	if err != nil {
		return err
	}
	execution.EventID = &event.ID
	input := guest.StoredEvent{
		ID: event.ID, Type: event.Type, ActorType: event.Actor.Kind, ActorID: event.Actor.ID, OccurredAt: clock.Offset(event.OccurredAt), Payload: event.Payload,
	}
	if event.Record != nil {
		input.RecordType, input.RecordID = &event.Record.Type, &event.Record.ID
	}
	return begin(ctx, tx, guest.EventJob, "event:"+event.ID, plugin, input, execution)
}

func attempt(ctx context.Context, lock func(context.Context, *database.Tx) (*store.Execution, error), run func(*database.Tx, *store.Execution, *catalog.Plugin) error, keepFailure bool) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var failure error
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		known, err := lock(ctx, tx)
		if err != nil || known.Status == store.Completed {
			return err
		}
		plugin, err := catalog.Enabled(ctx, known.Plugin)
		if err != nil {
			return err
		}
		if plugin == nil {
			return guest.Disabled()
		}
		if known.Execution == nil {
			return fault.New(fault.Internal, "", "the stored plugin execution has no context")
		}
		err = run(tx, known, plugin)
		if err == nil {
			return store.CompleteExecution(ctx, tx, known.ID)
		}
		if !keepFailure {
			return err
		}
		failure = err
		return store.FailExecution(ctx, tx, known.ID, fault.From(err).Public())
	})
	if err != nil {
		return err
	}
	return failure
}

func lockedBy(ctx context.Context, job jobs.Reserved) func(context.Context, *database.Tx) (*store.Execution, error) {
	return func(ctx context.Context, tx *database.Tx) (*store.Execution, error) {
		var wanted executionRef
		if err := job.Read(&wanted); err != nil {
			return nil, err
		}
		return store.LockExecution(ctx, tx, wanted.ID)
	}
}

func runEvent(ctx context.Context, job jobs.Reserved) error {
	return attempt(ctx, lockedBy(ctx, job), func(_ *database.Tx, known *store.Execution, plugin *catalog.Plugin) error {
		var input guest.StoredEvent
		if err := payload.Decode(known.Input, &input); err != nil {
			return err
		}
		event := &guest.Event{
			ID: input.ID, Type: input.Type, Actor: guest.ActorOf(change.Actor{Kind: input.ActorType, ID: input.ActorID}),
			RecordType: input.RecordType, RecordID: input.RecordID, OccurredAt: input.OccurredAt, Payload: string(input.Payload),
		}
		ctx := known.Execution.Within(ctx)
		if input.Authority == nil {
			return guest.OnEvent(ctx, plugin, event)
		}
		if !slices.Contains(plugin.Manifest.Events, event.Type) {
			return fault.New(fault.Validation, "", "HTTP continuation event is no longer declared")
		}
		scope, err := guest.Delegated(ctx, plugin, input.Authority)
		if err != nil {
			return err
		}
		return guest.OnContinuation(access.With(ctx, scope), plugin, event)
	}, true)
}

func runCommitted(ctx context.Context, job jobs.Reserved) error {
	return attempt(ctx, lockedBy(ctx, job), func(tx *database.Tx, known *store.Execution, plugin *catalog.Plugin) error {
		var kept committedWrite
		if err := payload.Decode(known.Input, &kept); err != nil {
			return err
		}
		if kept.Authority == nil {
			return fault.New(fault.Internal, "", "the committed write has no authority")
		}
		scope, err := guest.Delegated(ctx, plugin, kept.Authority)
		if err != nil {
			return err
		}
		records.Resume(tx, &kept.State)
		wanted := &guest.HookCall{
			Hook: manifest.Committed, RecordType: kept.RecordType, RecordID: kept.RecordID, Mode: &kept.Mode,
			Actor: guest.ActorOf(change.Actor{Kind: kept.ActorType, ID: kept.ActorID}), Values: string(kept.Values), Custom: emptyObject,
		}
		for _, one := range kept.Changes {
			old, err := payload.Encode(one.Old)
			if err != nil {
				return err
			}
			updated, err := payload.Encode(one.New)
			if err != nil {
				return err
			}
			wanted.Changes = append(wanted.Changes, guest.Change{Field: one.Field, Old: string(old), New: string(updated)})
		}
		_, err = guest.OnHook(access.With(known.Execution.Within(ctx), scope), tx, plugin, wanted)
		return err
	}, false)
}

func slots(cron *jobs.Cron, after, until time.Time, most int) []time.Time {
	var found []time.Time
	for len(found) < most {
		next, known := cron.Next(after)
		if !known || next.After(until) {
			break
		}
		found, after = append(found, next), next
	}
	return found
}

func slotSource(name, slot string) string { return "schedule:" + name + ":" + slot }

func enqueueRun(ctx context.Context, plugin, name string, slot time.Time, at *time.Time) error {
	text := slot.UTC().Format(time.RFC3339)
	job := jobs.Job{
		Kind: scheduleJob, Payload: scheduledRun{plugin, name, text}, MaxAttempts: runAttempts, UniqueKey: scheduleJob + ":" + plugin + ":" + name + ":" + text, RunAt: at,
	}
	_, err := jobs.EnqueueNow(ctx, job)
	return err
}

func tick(ctx context.Context, _ jobs.Reserved) error {
	current, err := catalog.Current(ctx)
	if err != nil {
		return err
	}
	for _, plugin := range current.Plugins {
		if plugin.HasBackend() && len(plugin.Manifest.Schedules) > 0 {
			if err := tickPlugin(ctx, plugin, time.Now().UTC()); err != nil {
				return err
			}
		}
	}
	return nil
}

func tickPlugin(ctx context.Context, plugin *catalog.Plugin, now time.Time) error {
	type due struct {
		name string
		slot time.Time
	}
	var waiting []due
	var sources []string
	for _, schedule := range plugin.Manifest.Schedules {
		cron, err := jobs.ParseCron(schedule.Cron)
		if err != nil {
			slog.WarnContext(ctx, "invalid plugin schedule", "plugin", plugin.Key, "schedule", schedule.Name, "error", err)
			continue
		}
		for _, slot := range slots(cron, now.Add(-lookback), now, mostDue) {
			waiting = append(waiting, due{schedule.Name, slot})
			sources = append(sources, slotSource(schedule.Name, slot.UTC().Format(time.RFC3339)))
		}
		for _, slot := range slots(cron, now, now.Add(ahead), mostUpcoming) {
			if err := enqueueRun(ctx, plugin.Key, schedule.Name, slot, &slot); err != nil {
				return err
			}
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	started, err := store.KnownSources(ctx, db, plugin.Key, sources)
	if err != nil {
		return err
	}
	for index, one := range waiting {
		if !slices.Contains(started, sources[index]) {
			if err := enqueueRun(ctx, plugin.Key, one.name, one.slot, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func runSchedule(ctx context.Context, job jobs.Reserved) error {
	var wanted scheduledRun
	if err := job.Read(&wanted); err != nil {
		return err
	}
	plugin, err := catalog.Enabled(ctx, wanted.Plugin)
	if err != nil || plugin == nil {
		return err
	}
	if !slices.ContainsFunc(plugin.Manifest.Schedules, func(known manifest.Schedule) bool { return known.Name == wanted.Name }) {
		return nil
	}
	execution, err := change.PluginExecutionBy(nil, wanted.Plugin, "schedule", nil)
	if err != nil {
		return err
	}
	input, err := payload.Encode(slotInput{wanted.Name, wanted.Slot})
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	source := slotSource(wanted.Name, wanted.Slot)
	if _, err := store.RecordExecution(ctx, db, &store.Execution{ID: execution.ID, Plugin: plugin.Key, Source: source, Input: input, Execution: execution}); err != nil {
		return err
	}
	return attempt(ctx, func(ctx context.Context, tx *database.Tx) (*store.Execution, error) {
		return store.LockExecutionOf(ctx, tx, plugin.Key, source)
	}, func(_ *database.Tx, known *store.Execution, plugin *catalog.Plugin) error {
		return guest.OnSchedule(known.Execution.Within(ctx), plugin, wanted.Name, wanted.Slot)
	}, true)
}

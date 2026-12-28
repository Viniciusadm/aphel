package module

import (
	"context"
	"log/slog"

	"aphel/config"
	"aphel/fault"
	"aphel/jobs"
	"aphel/outbox"
)

func (a *App) Worker(settings config.Worker) (*jobs.Worker, error) {
	owners := map[string]string{}
	worker := &jobs.Worker{
		Handlers:    map[string]jobs.Handler{},
		Concurrency: settings.Concurrency,
		Poll:        settings.PollInterval,
		Timeout:     settings.JobTimeout,
		TickEvery:   settings.SchedulerInterval,
	}
	events := &outbox.Outbox{Active: a.consumers}
	core := Module{
		Required: true,
		Jobs: map[string]jobs.Handler{
			jobs.DispatchKind:  events.Dispatch,
			outbox.ConsumeKind: events.Consume,
			jobs.CleanupKind:   jobs.Cleanup,
		},
		Schedules: []jobs.Schedule{outbox.Schedule, jobs.CleanupSchedule},
	}
	for _, declared := range append([]Module{core}, a.modules...) {
		for kind, handler := range declared.Jobs {
			if worker.Handlers[kind] != nil {
				return nil, fault.Newf(fault.Internal, "", "two handlers for the job %s", kind)
			}
			worker.Handlers[kind] = a.whileEnabled(declared, handler)
		}
		for _, schedule := range declared.Schedules {
			worker.Schedules = append(worker.Schedules, schedule)
			if !declared.Required {
				owners[schedule.Kind] = declared.Key
			}
		}
	}
	worker.Allowed = func(ctx context.Context, kind string) bool {
		owner, gated := owners[kind]
		return !gated || a.enabledOrLogged(ctx, owner)
	}
	return worker, nil
}

func (a *App) enabledOrLogged(ctx context.Context, key string) bool {
	state, err := a.State(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the enabled modules", "error", err)
		return false
	}
	return state.Enabled(key)
}

func (a *App) whileEnabled(declared Module, handler jobs.Handler) jobs.Handler {
	if declared.Required {
		return handler
	}
	return func(ctx context.Context, job jobs.Reserved) error {
		state, err := a.State(ctx)
		if err != nil || !state.Enabled(declared.Key) {
			return err
		}
		return handler(ctx, job)
	}
}

func (a *App) consumers(ctx context.Context) ([]outbox.Consumer, error) {
	state, err := a.State(ctx)
	if err != nil {
		return nil, err
	}
	var active []outbox.Consumer
	for _, declared := range a.modules {
		if state.Enabled(declared.Key) {
			active = append(active, declared.Consumers...)
		}
	}
	return active, nil
}

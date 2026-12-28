package sla

import (
	"context"
	"log/slog"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/database"
	"aphel/jobs"
	"aphel/tenant"
	"aphel/worktime"
)

const (
	evaluateJob = "sla.evaluate"
	batch       = 1_000
)

func evaluate(ctx context.Context, _ jobs.Reserved) error {
	clocks, err := dueClocks(ctx, batch)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	now, calendars, changed := clock.Now(), map[[2]string]*worktime.WorkingTime{}, 0
	for index := range clocks {
		known := &clocks[index]
		key := [2]string{textOf(known.Calendar), textOf(known.Team)}
		if calendars[key] == nil {
			if calendars[key], err = workingTime(ctx, known.Calendar, known.Team); err != nil {
				return err
			}
		}
		level := known.levelAt(calendars[key], now)
		if level == known.Level {
			continue
		}
		previous := known.Level
		known.Level = level
		if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return known.save(ctx, tx, previous) }); err != nil {
			return err
		}
		changed++
	}
	if changed > 0 {
		slog.DebugContext(ctx, "SLA levels updated", "changed", changed)
	}
	return nil
}

func textOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func deadlines(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
	clocks, err := clocksOf(ctx, change.Ref{Type: request.Type, ID: request.ID})
	goals := make([]any, len(clocks))
	for index, known := range clocks {
		var completed *clock.Exact
		if known.Completed != nil {
			completed = clock.OptionalExact(&known.Completed.Time)
		}
		goals[index] = map[string]any{"goal": known.Metric, "due_at": clock.ExactAt(known.DueAt.Time), "state": known.State, "level": known.Level, "completed_at": completed}
	}
	return []ai.Section{{Key: "deadlines", Data: goals}}, err
}

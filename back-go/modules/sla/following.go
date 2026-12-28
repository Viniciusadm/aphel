package sla

import (
	"context"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/sla"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/module"
	"aphel/record"
	"aphel/worktime"
)

const mostRead = 1_000

func follow(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if write.Mode == record.Creating {
		return startClocks(ctx, tx, write)
	}
	return followStage(ctx, tx, write)
}

func forget(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	return forgetClocks(ctx, tx, subject)
}

func startClocks(ctx context.Context, tx *database.Tx, write *record.Write) error {
	known, err := activePolicies(ctx, tx, write.Entity.Type)
	if err != nil {
		return err
	}
	chosen := slices.IndexFunc(known, func(candidate policy) bool { return candidate.matches(write.Values) })
	if chosen < 0 {
		return nil
	}
	applied := &known[chosen]
	exemptions, err := module.Extensions[contract.Exemption](ctx)
	if err != nil {
		return err
	}
	applied.Targets = slices.DeleteFunc(applied.Targets, func(wanted target) bool {
		return slices.ContainsFunc(exemptions, func(exempt contract.Exemption) bool { return exempt(write.Entity.Type, write.Values, wanted.Metric) })
	})
	if len(applied.Targets) == 0 {
		return nil
	}
	team := teamOf(write)
	working, err := workingTime(ctx, applied.Calendar, team)
	if err != nil {
		return err
	}
	stage := ""
	if moved := workflow.ChangeOf(write); moved != nil {
		stage = moved.To
	}
	for _, started := range applied.start(working, write.Record, team, applied.pausesOn(stage), clock.Now()) {
		if err := clockTable.Insert(ctx, tx, &started); err != nil {
			return err
		}
	}
	return nil
}

func teamOf(write *record.Write) *string {
	if write.Entity.TeamColumn == "" {
		return nil
	}
	for index := range write.Entity.Fields {
		known := &write.Entity.Fields[index]
		if known.StoredIn() != write.Entity.TeamColumn {
			continue
		}
		written, _ := workflow.ValueIn(write.Values, known.Key).(string)
		if id, valid := clock.ParseID(written); valid {
			return &id
		}
		return nil
	}
	return nil
}

func followStage(ctx context.Context, tx *database.Tx, write *record.Write) error {
	moved := workflow.ChangeOf(write)
	if moved == nil {
		return nil
	}
	clocks, err := lockClocks(ctx, tx, write.Record)
	if err != nil || len(clocks) == 0 {
		return err
	}
	applied, err := findPolicy(ctx, clocks[0].PolicyID)
	if err != nil || applied == nil {
		return err
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return err
	}
	var kind workflow.Kind
	if moved.To != "" {
		stage, err := catalog.Stage(ctx, moved.To)
		if err != nil {
			return err
		}
		if stage != nil {
			kind = stage.Kind
		}
	}
	working, err := workingTime(ctx, clocks[0].Calendar, clocks[0].Team)
	if err != nil {
		return err
	}
	now := clock.Now()
	for index := range clocks {
		known := &clocks[index]
		previous := known.Level
		if known.move(working, kind, applied.pausesOn(moved.To), now) {
			if err := known.save(ctx, tx, previous); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *runningClock) move(working *worktime.WorkingTime, kind workflow.Kind, waiting bool, now time.Time) bool {
	switch kind {
	case workflow.Done, workflow.Canceled:
		return c.complete(working, now, kind == workflow.Canceled)
	case workflow.Open:
		reopened := c.Metric == contract.Resolution && c.reopen(working, now)
		if waiting {
			return c.pause(now) || reopened
		}
		return c.resume(working, now) || reopened
	}
	return false
}

type milestones struct{}

func (milestones) Reach(ctx context.Context, tx *database.Tx, subject change.Ref, metric string) error {
	clocks, err := lockClocks(ctx, tx, subject)
	if err != nil {
		return err
	}
	position := slices.IndexFunc(clocks, func(known runningClock) bool { return known.Metric == metric })
	if position < 0 {
		return nil
	}
	known := &clocks[position]
	working, err := workingTime(ctx, known.Calendar, known.Team)
	if err != nil {
		return err
	}
	previous := known.Level
	if !known.complete(working, clock.Now(), false) {
		return nil
	}
	return known.save(ctx, tx, previous)
}

type reader struct{}

func (reader) Running(ctx context.Context, kind string, limit int) ([]contract.Clock, error) {
	found, err := openClocks(ctx, kind, min(limit, mostRead))
	clocks := make([]contract.Clock, len(found))
	for index, known := range found {
		clocks[index] = contract.Clock{RecordID: known.RecordID, Metric: known.Metric, DueAt: known.DueAt.Time, Level: known.Level, Paused: known.PausedAt != nil}
	}
	return clocks, err
}

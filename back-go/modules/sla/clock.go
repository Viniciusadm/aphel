package sla

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/calendar"
	contract "aphel/contracts/sla"
	"aphel/database"
	"aphel/query"
	"aphel/worktime"
)

type state string

const (
	running  state = "running"
	paused   state = "paused"
	met      state = "met"
	breached state = "breached"
	canceled state = "canceled"

	micros = "2006-01-02T15:04:05.000000Z07:00"
)

type runningClock struct {
	ID         string        `json:"-" db:"id,key"`
	Metric     string        `json:"metric" db:"metric,fixed"`
	PolicyID   string        `json:"policy_id" db:"policy_id,fixed"`
	RecordType string        `json:"-" db:"record_type,fixed"`
	RecordID   string        `json:"-" db:"record_id,fixed"`
	Target     int64         `json:"target_minutes" db:"target_minutes,fixed"`
	Warning    int64         `json:"-" db:"warning_percent,fixed"`
	Critical   int64         `json:"-" db:"critical_percent,fixed"`
	Calendar   *string       `json:"-" db:"calendar_id,fixed"`
	Team       *string       `json:"-" db:"team_id,fixed"`
	StartedAt  clock.Moment  `json:"started_at" db:"started_at,fixed"`
	DueAt      clock.Moment  `json:"due_at" db:"due_at"`
	PausedAt   *clock.Moment `json:"paused_at" db:"paused_at"`
	Paused     int64         `json:"paused_minutes" db:"paused_minutes"`
	Completed  *clock.Moment `json:"completed_at" db:"completed_at"`
	State      state         `json:"state" db:"state"`
	Level      string        `json:"level" db:"level"`
	Announced  bool          `json:"-" db:"breach_announced"`
	UpdatedAt  clock.Moment  `json:"-" db:"updated_at"`
}

func workingTime(ctx context.Context, calendarID, team *string) (*worktime.WorkingTime, error) {
	var selected calendar.Selector
	switch {
	case calendarID != nil:
		selected.Calendar = *calendarID
	case team != nil:
		selected.Team = *team
	}
	working, err := calendar.BusinessTime(ctx, selected)
	if err != nil || working != nil {
		return working, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	return worktime.AlwaysOpen(zone), nil
}

func (c *runningClock) reckon(working *worktime.WorkingTime) {
	budget := time.Duration(c.Target+c.Paused) * time.Minute
	due, known := working.Add(c.StartedAt.Time, budget)
	if !known {
		due = c.StartedAt.Add(budget)
	}
	c.DueAt.Time = due
}

func (c *runningClock) levelAt(working *worktime.WorkingTime, now time.Time) string {
	end := now
	switch {
	case c.Completed != nil:
		end = c.Completed.Time
	case c.PausedAt != nil:
		end = c.PausedAt.Time
	}
	if end.After(c.DueAt.Time) {
		return contract.Breached
	}
	if c.Target == 0 {
		return contract.Normal
	}
	spent := max(int64(working.Elapsed(c.StartedAt.Time, end)/time.Second)-c.Paused*60, 0)
	switch percent := spent * 100 / (c.Target * 60); {
	case percent >= c.Critical:
		return contract.Critical
	case percent >= c.Warning:
		return contract.Warning
	}
	return contract.Normal
}

func (p *policy) start(working *worktime.WorkingTime, subject change.Ref, team *string, waiting bool, now time.Time) []runningClock {
	clocks := make([]runningClock, len(p.Targets))
	for index, wanted := range p.Targets {
		started := runningClock{
			ID: clock.NewID(), Metric: wanted.Metric, PolicyID: p.ID, RecordType: subject.Type, RecordID: subject.ID,
			Target: int64(wanted.Minutes), Warning: int64(wanted.Warning), Critical: int64(wanted.Critical), Calendar: p.Calendar, Team: team,
			StartedAt: clock.Moment{Time: now}, UpdatedAt: clock.Moment{Time: now}, State: running, Level: contract.Normal,
		}
		if waiting {
			started.pause(now)
		}
		started.reckon(working)
		clocks[index] = started
	}
	return clocks
}

func (c *runningClock) open() bool { return c.State == running || c.State == paused }

func (c *runningClock) pause(now time.Time) bool {
	if c.State != running {
		return false
	}
	c.State, c.PausedAt = paused, &clock.Moment{Time: now}
	return true
}

func (c *runningClock) resume(working *worktime.WorkingTime, now time.Time) bool {
	if c.State != paused {
		return false
	}
	if c.PausedAt != nil {
		c.Paused += max(int64(working.Elapsed(c.PausedAt.Time, now)/time.Minute), 0)
	}
	c.State, c.PausedAt = running, nil
	c.reckon(working)
	return true
}

func (c *runningClock) complete(working *worktime.WorkingTime, now time.Time, dropped bool) bool {
	if !c.open() {
		return false
	}
	c.resume(working, now)
	c.Completed = &clock.Moment{Time: now}
	switch {
	case dropped:
		c.State = canceled
	case now.After(c.DueAt.Time):
		c.State = breached
	default:
		c.State = met
	}
	c.Level = c.levelAt(working, now)
	return true
}

func (c *runningClock) reopen(working *worktime.WorkingTime, now time.Time) bool {
	if c.open() {
		return false
	}
	c.State, c.Completed = running, nil
	c.Level = c.levelAt(working, now)
	return true
}

func (c *runningClock) event(previous string) string {
	switch c.Level {
	case contract.Breached:
		if !c.Announced {
			return contract.Broken
		}
	case contract.Warning, contract.Critical:
		if c.Level != previous {
			return contract.Warned
		}
	}
	return ""
}

func (c *runningClock) save(ctx context.Context, tx *database.Tx, previous string) error {
	if event := c.event(previous); event != "" {
		c.Announced = c.Announced || event == contract.Broken
		if err := change.Publish(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: c.RecordType, ID: c.RecordID}, Type: event,
			Payload: map[string]any{"metric": c.Metric, "level": c.Level, "due_at": c.DueAt.UTC().Format(micros), "policy_id": c.PolicyID},
		}); err != nil {
			return err
		}
	}
	c.UpdatedAt.Time = clock.Now()
	return clockTable.Update(ctx, tx, c)
}

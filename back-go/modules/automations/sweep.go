package automations

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/database"
	"aphel/fields"
	"aphel/jobs"
	"aphel/module"
	"aphel/modules/automations/flow"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	sweepKind     = "automations.time_sweep"
	resumeKind    = "automations.resume_waiting"
	mostSwept     = 50
	pageRecords   = 100
	recordsBudget = 1000
	resumeBatch   = 200
	resumeRounds  = 5
	systemActor   = "system"
)

type sweeper struct {
	live    *version
	entity  *record.Entity
	set     *fields.Set
	zone    *time.Location
	now     time.Time
	planner *automation.TimePlanner
	plan    *automation.Plan
}

func plannerOf(ctx context.Context, kind string) (*automation.TimePlanner, error) {
	planners, err := module.Extensions[*automation.TimePlanner](ctx)
	if err != nil {
		return nil, err
	}
	for _, planner := range planners {
		if planner.Trigger == kind {
			return planner, nil
		}
	}
	return nil, nil
}

func prepareSweep(ctx context.Context, live *version, now time.Time) (context.Context, *sweeper, error) {
	s := &sweeper{live: live, now: now}
	planner, err := plannerOf(ctx, live.Trigger.Type)
	if err != nil {
		return ctx, nil, err
	}
	plan, _, builtin := flow.ParsePlan(&live.Trigger)
	if !builtin && planner != nil {
		plan, _ = planner.Plan(ctx, &live.Trigger)
	}
	s.planner, s.plan = planner, plan
	scope, err := publisherOf(ctx, live)
	if err != nil || scope == nil {
		return ctx, nil, err
	}
	ctx = access.With(ctx, scope)
	registry, err := module.Registry(ctx)
	if err != nil {
		return ctx, nil, err
	}
	if s.entity, err = registry.Require(live.RecordType); err != nil {
		return ctx, nil, err
	}
	if s.set, err = fields.Visible(ctx, s.entity); err != nil {
		return ctx, nil, err
	}
	s.zone, err = query.Zone(ctx)
	if plan == nil {
		return ctx, nil, err
	}
	return ctx, s, err
}

func sweep(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	found, err := timed(ctx, mostSwept)
	if err != nil {
		return err
	}
	budget, fired := recordsBudget, 0
	for index := range found {
		if budget == 0 {
			break
		}
		count, err := sweepOne(ctx, &found[index].version, &budget)
		if err != nil {
			slog.WarnContext(ctx, "time trigger sweep failed", "automation", found[index].ID, "error", err)
			continue
		}
		fired += count
	}
	if fired > 0 {
		slog.InfoContext(ctx, "time triggers queued automation runs", "fired", fired)
	}
	return nil
}

func sweepOne(ctx context.Context, live *version, budget *int) (fired int, err error) {
	now := clock.Now()
	known, err := findCursor(ctx, live.AutomationID)
	if err != nil {
		return 0, err
	}
	starting := known == nil || known.version != live.Number
	if starting {
		known = &cursor{automationID: live.AutomationID, version: live.Number, at: live.PublishedAt.Time}
	}
	acting, s, err := prepareSweep(ctx, live, now)
	if err != nil {
		return 0, err
	}
	if s == nil {
		known.at, known.offset, known.occurrence = now, 0, nil
		return 0, known.save(ctx, now)
	}
	if starting && s.plan.Due != nil && s.planner != nil && s.planner.CatchUp != nil {
		if fired, err = s.catchUp(acting, s.planner.CatchUp.Filter("")); err != nil {
			return 0, err
		}
	}
	advance := s.scheduled
	if s.plan.Due != nil {
		advance = s.due
	}
	count, err := advance(acting, known, budget)
	if err != nil {
		return 0, err
	}
	return fired + count, known.save(ctx, now)
}

func (s *sweeper) list(ctx context.Context, filter *query.Filter, sort string, offset, limit int) ([]string, error) {
	ids, _, err := query.List(ctx, s.entity, &query.Query{Filter: filter, Sort: []query.Sort{{Field: sort}}, Offset: offset, Limit: limit})
	return ids, err
}

func (s *sweeper) catchUp(ctx context.Context, filter *query.Filter) (fired int, err error) {
	for offset := 0; ; offset += pageRecords {
		ids, err := s.list(ctx, filter, s.plan.Due.Field, offset, pageRecords)
		if err != nil {
			return fired, err
		}
		count, err := s.fireDue(ctx, ids)
		if fired += count; err != nil || len(ids) < pageRecords {
			return fired, err
		}
	}
}

func (s *sweeper) due(ctx context.Context, known *cursor, budget *int) (int, error) {
	filter := flow.Window(s.plan.Due, s.set, known.at, s.now, s.zone)
	if filter == nil {
		known.at, known.offset = s.now, 0
		return 0, nil
	}
	limit := min(pageRecords, *budget)
	ids, err := s.list(ctx, filter, s.plan.Due.Field, known.offset, limit)
	if err != nil {
		return 0, err
	}
	fired, err := s.fireDue(ctx, ids)
	if err != nil {
		return 0, err
	}
	*budget -= len(ids)
	if len(ids) < limit {
		known.at, known.offset = s.now, 0
	} else {
		known.offset += limit
	}
	return fired, nil
}

func (s *sweeper) fireDue(ctx context.Context, ids []string) (fired int, err error) {
	for _, id := range ids {
		subject := change.Ref{Type: s.entity.Type, ID: id}
		data, err := loadRecord(ctx, subject)
		if err != nil {
			return fired, err
		}
		if data == nil {
			continue
		}
		due := flow.ValueDue(s.plan.Due, data, s.set, s.zone)
		if due == nil {
			continue
		}
		occasion := flow.Occasion(s.plan.Due, data, s.set, due)
		if occasion == "" {
			continue
		}
		started, err := s.fire(ctx, subject, occasion, due.At, map[string]any{
			"field": due.Field, "value": due.Value, "due_at": clock.Text(due.At),
			"fallback": due.Field == flow.CreatedAt && s.plan.Due.Field != flow.CreatedAt,
		})
		if err != nil {
			return fired, err
		}
		if started {
			fired++
		}
	}
	return fired, nil
}

func (s *sweeper) scheduled(ctx context.Context, known *cursor, budget *int) (fired int, err error) {
	if known.occurrence == nil {
		known.occurrence = flow.LatestOccurrence(s.plan.Schedule, known.at, s.now, s.zone)
		if known.occurrence == nil {
			known.at = s.now
			return 0, nil
		}
		known.offset = 0
	}
	occurrence := *known.occurrence
	limit := min(pageRecords, *budget)
	ids, err := s.list(ctx, flow.ScheduleFilter(s.plan.Schedule), flow.CreatedAt, known.offset, limit)
	if err != nil {
		return 0, err
	}
	occurred := clock.Text(occurrence)
	for _, id := range ids {
		started, err := s.fire(ctx, change.Ref{Type: s.entity.Type, ID: id}, occurred, occurrence, map[string]any{
			"occurrence_at": occurred, "cron": s.plan.Schedule.Expression,
		})
		if err != nil {
			return fired, err
		}
		if started {
			fired++
		}
	}
	*budget -= len(ids)
	if len(ids) < limit {
		known.at, known.occurrence, known.offset = occurrence, nil, 0
	} else {
		known.offset += limit
	}
	return fired, nil
}

func (s *sweeper) fire(ctx context.Context, subject change.Ref, occasion string, at time.Time, details map[string]any) (bool, error) {
	written, err := json.Marshal(details)
	if err != nil {
		return false, err
	}
	actor := systemActor
	moment := &automation.Moment{Trigger: s.live.Trigger.Type, OccurredAt: &at, ActorType: &actor, Payload: written}
	_, isNew, err := start(ctx, s.live, "time:"+occasion+":"+subject.ID, subject, moment)
	return isNew, err
}

func catchUpWith(ctx context.Context, event change.Event) error {
	ctx = access.With(ctx, access.System())
	planners, err := module.Extensions[*automation.TimePlanner](ctx)
	if err != nil {
		return err
	}
	for _, planner := range planners {
		policy := planner.CatchUp
		if policy == nil || policy.Event != event.Type {
			continue
		}
		key := policy.EventKey(&event)
		if key == "" {
			continue
		}
		for _, kind := range policy.Types {
			if err := catchUpKind(ctx, planner, kind, policy.Filter(key)); err != nil {
				return err
			}
		}
	}
	return nil
}

func catchUpKind(ctx context.Context, planner *automation.TimePlanner, kind string, filter *query.Filter) error {
	found, err := activeFor(ctx, kind, planner.Trigger)
	if err != nil {
		return err
	}
	for index := range found {
		acting, s, err := prepareSweep(ctx, &found[index].version, clock.Now())
		if err != nil {
			return err
		}
		if s == nil || s.plan.Due == nil {
			continue
		}
		if _, err := s.catchUp(acting, filter); err != nil {
			return err
		}
	}
	return nil
}

func resume(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	resumed := 0
	for range resumeRounds {
		claimed := 0
		if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			due, err := claimDue(ctx, tx, clock.Now(), resumeBatch)
			if err != nil {
				return err
			}
			for index := range due {
				if _, err := jobs.Enqueue(ctx, tx, due[index].resumed().queued()); err != nil {
					return err
				}
			}
			claimed = len(due)
			return nil
		}); err != nil {
			return err
		}
		if resumed += claimed; claimed < resumeBatch {
			break
		}
	}
	if resumed > 0 {
		slog.InfoContext(ctx, "waiting automation runs resumed", "resumed", resumed)
	}
	return nil
}

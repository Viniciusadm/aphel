package automations

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/fields"
	"aphel/modules/automations/flow"
	"aphel/query"
	"aphel/record"
	"aphel/text"
)

const longestError = 1000

type engine struct {
	automationID string
	runID        string
	definition   *flow.Definition
	entity       *record.Entity
	record       change.Ref
	data         map[string]any
	available    bool
	fields       *fields.Set
	values       flow.Scope
	scope        *access.Scope
	actions      []*automation.Action
	dry          bool
	previous     []runStep
	keep         func(ctx context.Context, step *runStep) error
}

type outcome struct {
	failure  string
	failed   bool
	retry    bool
	waiting  string
	resumeAt *time.Time
}

type result struct {
	runStep
	retry    bool
	resumeAt *time.Time
}

func advance(next *string) result {
	return result{runStep: runStep{Next: next, Status: stepSucceeded}}
}

func decided(matched bool, next *string) result {
	draft := advance(next)
	draft.Condition = &matched
	return draft
}

func broken(input any, message string, retry bool) result {
	return result{runStep: runStep{Input: input, Status: stepFailed, Error: &message}, retry: retry}
}

func (d result) with(input, output any) result {
	if d.Input = input; d.Status != stepFailed {
		d.Output = output
	}
	return d
}

func (d result) planned(dry bool) result {
	if dry && d.Status == stepSucceeded {
		d.Status = stepPlanned
	}
	return d
}

func stepError(err error) string {
	known := fault.From(err)
	message := known.Message
	switch {
	case known.Kind == fault.Internal:
		message = "internal error"
	case len(known.Fields) > 0:
		details := make([]string, len(known.Fields))
		for index, problem := range known.Fields {
			details[index] = problem.Field + ": " + problem.Message
		}
		message = fmt.Sprintf("%s (%s)", known.Message, strings.Join(details, "; "))
	case known.Code != "" && known.Details == nil:
		message = known.Code + ": " + known.Message
	}
	return text.Cut(message, longestError)
}

func transient(err error) bool {
	switch fault.From(err).Kind {
	case fault.Persistence, fault.Internal, fault.Configuration, fault.RateLimited:
		return true
	}
	return false
}

func (e *engine) prior(id string) *runStep {
	for index := range e.previous {
		if e.previous[index].StepID == id {
			return &e.previous[index]
		}
	}
	return nil
}

func (e *engine) run(ctx context.Context) (outcome, []runStep, error) {
	steps := []runStep{}
	current := e.definition.Start
	for current != nil {
		step := e.definition.Step(*current)
		if step == nil {
			break
		}
		prior := e.prior(step.ID)
		if prior != nil && prior.Status == stepSucceeded {
			current = prior.Next
			steps = append(steps, *prior)
			continue
		}
		if prior != nil && prior.Status != stepWaiting {
			prior = nil
		}
		started, timer := clock.Moment{Time: clock.Now()}, time.Now()
		if prior != nil {
			started = prior.StartedAt
		}
		draft := e.step(ctx, step, prior)
		done := draft.runStep
		done.id, done.StepID, done.Kind, done.Position, done.StartedAt = clock.NewID(), step.ID, step.Kind, len(steps), started
		if step.Kind == flow.Action {
			done.Action = &step.Action
		}
		done.DurationMS = time.Since(timer).Milliseconds()
		if !e.dry {
			if err := e.keep(ctx, &done); err != nil {
				return outcome{}, nil, err
			}
		}
		steps = append(steps, done)
		if done.Status == stepFailed {
			return outcome{failed: true, failure: *done.Error, retry: draft.retry}, steps, nil
		}
		if draft.resumeAt != nil {
			return outcome{waiting: step.ID, resumeAt: draft.resumeAt}, steps, nil
		}
		current = done.Next
	}
	return outcome{}, steps, nil
}

func (e *engine) step(ctx context.Context, step *flow.Step, waiting *runStep) result {
	switch step.Kind {
	case flow.Condition:
		return e.check(ctx, step.Filter, step.Next)
	case flow.Branch:
		return e.branch(ctx, step)
	case flow.Action:
		return e.act(ctx, step)
	case flow.Wait:
		return e.wait(ctx, step, waiting)
	}
	return e.waitUntil(ctx, step, waiting)
}

func (e *engine) check(ctx context.Context, filter *query.Filter, next *string) result {
	matched, err := e.matches(ctx, filter)
	if err != nil {
		return broken(nil, stepError(err), false)
	}
	if !matched {
		next = nil
	}
	return decided(matched, next)
}

func (e *engine) branch(ctx context.Context, step *flow.Step) result {
	for index := range step.Cases {
		known := &step.Cases[index]
		matched, err := e.matches(ctx, &known.Filter)
		if err != nil {
			return broken(nil, stepError(err), false)
		}
		if matched {
			draft := decided(true, known.Next)
			draft.Output = map[string]any{"case": known.Key}
			return draft
		}
	}
	draft := decided(false, step.Default)
	draft.Output = map[string]any{"case": "default"}
	return draft
}

func (e *engine) matches(ctx context.Context, filter *query.Filter) (bool, error) {
	evaluation := flow.Evaluation{Trigger: e.values.Trigger, Fields: e.fields, Now: e.values.Now, Zone: e.values.Zone, UserID: e.scope.UserID}
	rest, matched := evaluation.Remaining(filter)
	if rest == nil || !e.available {
		return rest == nil && matched, nil
	}
	if err := e.scope.Require(e.entity.Read); err != nil {
		return false, err
	}
	_, total, err := query.List(ctx, e.entity, &query.Query{
		Filter: query.And(*rest, *query.Where("id", query.Eq, e.record.ID)), Archived: query.WithArchived, Limit: 1,
	})
	return total > 0, err
}

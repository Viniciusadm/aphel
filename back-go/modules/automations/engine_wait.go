package automations

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/modules/automations/flow"
)

const pollMinutes = 10

func written(output any, key string) *time.Time {
	members, _ := output.(map[string]any)
	return flow.Instant(members[key])
}

func (e *engine) afterWait(ctx context.Context, step *flow.Step) result {
	if step.Recheck == nil {
		return advance(step.Next)
	}
	return e.check(ctx, step.Recheck, step.Next)
}

func (e *engine) wait(ctx context.Context, step *flow.Step, waiting *runStep) result {
	now := clock.Now()
	input := map[string]any{"duration": step.Duration, "until_field": step.UntilField, "offset": step.Offset}
	if waiting != nil {
		return e.afterWait(ctx, step).with(input, map[string]any{
			"resume_at": clock.OptionalText(written(waiting.Output, "resume_at")), "resumed_at": clock.Text(now),
		})
	}
	resumeAt, err := step.ResumeAt(e.data, e.fields, e.values.Zone, now)
	if err != nil {
		return broken(input, err.Error(), false)
	}
	if resumeAt == nil {
		return decided(false, nil).with(input, map[string]any{"reason": "field_empty"})
	}
	output := map[string]any{"resume_at": clock.Text(*resumeAt)}
	if !e.dry && resumeAt.After(now) {
		return onHoldUntil(*resumeAt, step.Next).with(input, output)
	}
	if !e.dry {
		output["waited"] = false
	}
	return e.afterWait(ctx, step).with(input, output).planned(e.dry)
}

func onHoldUntil(at time.Time, next *string) result {
	held := advance(next)
	held.Status, held.resumeAt = stepWaiting, &at
	return held
}

func (e *engine) waitUntil(ctx context.Context, step *flow.Step, waiting *runStep) result {
	now := clock.Now()
	input := map[string]any{"timeout": step.Timeout}
	limit, valid := automation.ParseDuration(step.Timeout)
	if !valid {
		return broken(input, "timeout "+automation.DurationProblem, false)
	}
	deadline := now.Add(limit)
	if waiting != nil {
		if known := written(waiting.Output, "deadline"); known != nil {
			deadline = *known
		}
	}
	matched, err := e.matches(ctx, step.Filter)
	if err != nil {
		return broken(input, stepError(err), false)
	}
	output := map[string]any{"deadline": clock.Text(deadline)}
	switch {
	case matched:
		output["matched"] = true
		return decided(true, step.Next).with(input, output).planned(e.dry)
	case e.dry:
		output["assumed"] = "timeout"
		return decided(false, step.TimeoutNext).with(input, output).planned(true)
	case !now.Before(deadline):
		output["timed_out"] = true
		return decided(false, step.TimeoutNext).with(input, output)
	}
	resumeAt := now.Add(pollMinutes * time.Minute)
	if deadline.Before(resumeAt) {
		resumeAt = deadline
	}
	output["resume_at"] = clock.Text(resumeAt)
	held := onHoldUntil(resumeAt, nil)
	held.Condition = &matched
	return held.with(input, output)
}

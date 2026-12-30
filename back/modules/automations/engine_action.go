package automations

import (
	"context"
	"fmt"
	"log/slog"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/modules/automations/flow"
)

func (e *engine) act(ctx context.Context, step *flow.Step) result {
	known := actionOf(e.actions, step)
	if known == nil {
		return broken(nil, "unknown action "+step.Action, false)
	}
	permissions, err := needed(ctx, known, e.entity, step.Settings())
	if err != nil {
		return broken(nil, err.Error(), false)
	}
	for _, permission := range permissions {
		if e.scope.Require(permission) != nil {
			return broken(nil, fmt.Sprintf("permission_denied: the publisher of this version lacks %s", permission), false)
		}
	}
	rendered, err := e.values.Render(step.Config)
	if err != nil {
		return broken(nil, err.Error(), false)
	}
	config, _ := rendered.Value.(map[string]any)
	acting := &automation.Step{
		AutomationID: e.automationID, RunID: e.runID, ID: step.ID, Record: e.record, Data: e.data, Fields: e.fields, Now: clock.Now(),
	}
	if err := beforeAction(ctx, &starting{Step: acting, action: step.Action, config: rendered.Value, dry: e.dry}); err != nil {
		return broken(rendered.Masked, stepError(err), false)
	}
	if e.dry {
		return e.describe(ctx, known, acting, config, rendered, step.Next)
	}
	output, err := known.Execute(ctx, acting, config)
	if err != nil {
		if fault.From(err).Kind == fault.Internal {
			slog.WarnContext(ctx, "automation action failed", "step", step.ID, "action", step.Action, "error", err)
		}
		retry := known.RetrySafe != nil && known.RetrySafe(config) && transient(err)
		return broken(rendered.Masked, stepError(err), retry)
	}
	return advance(step.Next).with(rendered.Masked, output)
}

func (e *engine) describe(ctx context.Context, known *automation.Action, acting *automation.Step, config map[string]any, rendered flow.Rendered, next *string) result {
	planned := advance(next)
	planned.Status, planned.Input = stepPlanned, rendered.Masked
	if known.Describe == nil {
		return planned
	}
	details, err := known.Describe(ctx, acting, config)
	if err != nil {
		return broken(rendered.Masked, stepError(err), false)
	}
	if details != nil {
		if rendered.Sensitive {
			details = "[redacted]"
		}
		planned.Output = map[string]any{"details": details}
	}
	return planned
}

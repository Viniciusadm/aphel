package change

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
)

const (
	CodeCycle = "plugin_execution_cycle"

	eventExecutor = "event"
	longestChain  = 16
	deepest       = 64
)

func tooDeep() error {
	return fault.New(fault.Conflict, CodeCycle, "the plugin execution chain is cyclic or exceeds its depth")
}

func (a Actor) Is(kind string) bool { return a.Kind == kind }

func (a Actor) starts() *Actor {
	if a.Kind == systemActor || a.Kind == pluginActor {
		return nil
	}
	return &a
}

func initiator(scope *access.Scope) *Actor {
	if scope == nil {
		return nil
	}
	return ActorOf(scope).starts()
}

func (e *Execution) child(executor, kind, trigger string, starter *Actor) (*Execution, error) {
	id := clock.NewID()
	next := &Execution{ID: id, CorrelationID: id, Executor: executor, ExecutorKind: kind, Trigger: trigger, Initiator: starter, Chain: []string{}}
	if e == nil {
		return next, nil
	}
	next.Depth = e.Depth + 1
	if next.Depth >= deepest {
		return nil, tooDeep()
	}
	next.CorrelationID, next.ParentID, next.EventID, next.Automation = e.CorrelationID, &e.ID, e.EventID, e.Automation
	next.Chain = slices.Clone(e.Chain)
	if e.Initiator != nil {
		next.Initiator = e.Initiator
	}
	return next, nil
}

func ModuleExecution(ctx context.Context, executor, trigger string, starter *Actor) (*Execution, error) {
	return From(ctx).Execution.child(executor, ModuleExecutor, trigger, starter)
}

func PluginExecution(parent *Execution, plugin, trigger string, scope *access.Scope) (*Execution, error) {
	return PluginExecutionBy(parent, plugin, trigger, initiator(scope))
}

func PluginExecutionBy(parent *Execution, plugin, trigger string, starter *Actor) (*Execution, error) {
	next, err := parent.child(plugin, PluginExecutor, trigger, starter)
	if err != nil {
		return nil, err
	}
	if slices.Contains(next.Chain, plugin) || len(next.Chain) >= longestChain {
		return nil, tooDeep()
	}
	next.Chain = append(next.Chain, plugin)
	return next, nil
}

func EventOrigin(event *Event) *Execution {
	origin := &Execution{
		ID: event.ID, CorrelationID: event.ID, EventID: &event.ID, Executor: systemActor, ExecutorKind: eventExecutor, Trigger: eventExecutor,
		Initiator: event.Actor.starts(), Chain: []string{},
	}
	if event.Actor.ID != nil {
		origin.Executor = *event.Actor.ID
	}
	if event.Actor.Kind == pluginActor && event.Actor.ID != nil {
		origin.Chain = []string{*event.Actor.ID}
	}
	return origin
}

func (e *Execution) Continue(executor string) (*Execution, error) {
	next := *e
	next.Depth++
	if next.Depth >= deepest {
		return nil, tooDeep()
	}
	next.ID, next.ParentID, next.Executor, next.ExecutorKind = clock.NewID(), &e.ID, executor, PluginExecutor
	next.Trigger, next.Chain = "http_response", []string{executor}
	return &next, nil
}

func (e *Execution) Within(ctx context.Context) context.Context {
	known := From(ctx)
	known.Execution = e
	return With(ctx, known)
}

func WithReason(ctx context.Context, reason *string) context.Context {
	if reason == nil {
		return ctx
	}
	known := From(ctx)
	known.Reason = reason
	return With(ctx, known)
}

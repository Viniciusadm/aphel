package change

import (
	"context"

	"aphel/access"
)

const (
	userActor   = "user"
	systemActor = "system"
	tokenActor  = "api_token"
	pluginActor = access.PluginService

	PluginExecutor = pluginActor
	ModuleExecutor = "module"
)

type Actor struct {
	Kind string  `json:"kind"`
	ID   *string `json:"id"`
}

func ActorOf(scope *access.Scope) Actor {
	switch {
	case scope.Service != nil:
		return Actor{scope.Service.Kind, &scope.Service.ID}
	case scope.IsSystem():
		return Actor{Kind: systemActor}
	case scope.Token != nil:
		return Actor{tokenActor, &scope.Token.ID}
	}
	return Actor{userActor, &scope.UserID}
}

type Automation struct {
	AutomationID string `json:"automation_id"`
	RunID        string `json:"run_id"`
	StepID       string `json:"step_id"`
}

type Execution struct {
	ID            string      `json:"id"`
	CorrelationID string      `json:"correlation_id"`
	ParentID      *string     `json:"parent_id"`
	EventID       *string     `json:"event_id"`
	Executor      string      `json:"executor"`
	ExecutorKind  string      `json:"executor_kind"`
	Automation    *Automation `json:"automation"`
	Initiator     *Actor      `json:"initiator"`
	Trigger       string      `json:"trigger"`
	Chain         []string    `json:"chain"`
	Depth         uint32      `json:"depth"`
}

type Causation struct {
	ExecutorKind string   `json:"executor_kind"`
	ExecutorID   string   `json:"executor_id"`
	RunID        string   `json:"run_id"`
	Depth        uint32   `json:"depth"`
	Chain        []string `json:"chain"`
}

type Origin struct {
	Kind string
	ID   *string
}

type Circumstances struct {
	IP        *string
	Reason    *string
	Execution *Execution
	Causation *Causation
	Origin    *Origin
	Author    *Actor
}

type contextKey struct{}

func With(ctx context.Context, circumstances Circumstances) context.Context {
	return context.WithValue(ctx, contextKey{}, circumstances)
}

func By(ctx context.Context, author Actor) context.Context {
	known := From(ctx)
	known.Author = &author
	return With(ctx, known)
}

func From(ctx context.Context) Circumstances {
	known, _ := ctx.Value(contextKey{}).(Circumstances)
	return known
}

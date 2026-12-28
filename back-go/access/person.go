package access

import (
	"context"

	"aphel/fault"
)

func Person(ctx context.Context) (*Scope, error) {
	scope, err := From(ctx)
	if err == nil && scope.Plugin() != "" {
		return nil, fault.New(fault.Validation, "", "this operation needs a user actor: call it from a hook or an authenticated route")
	}
	return scope, err
}

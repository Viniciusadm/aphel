package objects

import (
	"context"

	"aphel/access"
	"aphel/module"
	"aphel/record"
)

type Object struct {
	Key          string
	Singular     string
	Plural       string
	Description  *string
	Icon         *string
	Color        *string
	OwnerEnabled *bool
	Definition   *record.Entity
	Module       string
	Reach        *access.Reach
	Internal     bool
}

type Writer interface {
	Create(ctx context.Context, object *Object) error
}

func FindWriter(ctx context.Context) (Writer, error) {
	return module.Require[Writer](ctx, "managed_object_writer_unavailable", "managed object administration is not enabled")
}

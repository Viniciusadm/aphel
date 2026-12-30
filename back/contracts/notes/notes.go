package notes

import (
	"context"

	"aphel/module"
)

type Note struct {
	Type       string
	ID         string
	Body       string
	Visibility *string
	Pinned     *bool
	ParentID   *string
}

type Writer interface {
	Create(ctx context.Context, note Note) (id string, err error)
}

func FindWriter(ctx context.Context) (Writer, error) {
	return module.Require[Writer](ctx, "note_writer_unavailable", "note creation is not enabled")
}

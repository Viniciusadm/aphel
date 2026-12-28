package cleanup

import (
	"context"
	"slices"

	"aphel/database"
	"aphel/module"
)

type Reference struct {
	Kinds   []string
	Removed func(ctx context.Context, tx *database.Tx, kind, id string) error
}

func Removed(ctx context.Context, tx *database.Tx, kind, id string) error {
	declared, err := module.Extensions[*Reference](ctx)
	if err != nil {
		return err
	}
	for _, reference := range declared {
		if !slices.Contains(reference.Kinds, kind) {
			continue
		}
		if err := reference.Removed(ctx, tx, kind, id); err != nil {
			return err
		}
	}
	return nil
}

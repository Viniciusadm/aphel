package search

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/contracts/search"
	"aphel/module"
)

func listens(ctx context.Context, event string) bool {
	if slices.Contains(fieldEvents, event) {
		return true
	}
	sources, err := module.Extensions[*search.Content](ctx)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the indexed contents", "error", err)
		return false
	}
	if slices.ContainsFunc(sources, func(source *search.Content) bool { return slices.Contains(source.Listens, event) }) {
		return true
	}
	at := strings.LastIndex(event, ".")
	if at < 0 || strings.HasPrefix(event, "field.") {
		return false
	}
	return indexable(ctx, event[:at])
}

func indexable(ctx context.Context, kind string) bool {
	app, err := module.From(ctx)
	if err != nil {
		return false
	}
	if app.Custom(kind) {
		return true
	}
	registry, err := module.Registry(ctx)
	return err == nil && registry.Find(kind) != nil
}

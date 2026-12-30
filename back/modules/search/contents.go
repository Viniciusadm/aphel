package search

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/search"
	"aphel/module"
)

func contentsOf(ctx context.Context, kind string) ([]*search.Content, error) {
	declared, err := module.Extensions[*search.Content](ctx)
	if err != nil {
		return nil, err
	}
	var applied []*search.Content
	for _, source := range declared {
		applies, err := source.Applies(ctx, kind)
		if err != nil {
			return nil, err
		}
		if applies {
			applied = append(applied, source)
		}
	}
	return applied, nil
}

func readableContents(ctx context.Context, scope *access.Scope, kind string) ([]string, error) {
	sources, err := contentsOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, source := range sources {
		if source.Read == "" || scope.Has(source.Read) {
			keys = append(keys, contentPrefix+source.Key)
		}
	}
	return keys, nil
}

func loadContents(ctx context.Context, kind string, ids []string) (map[string][]written, error) {
	found := map[string][]written{}
	if len(ids) == 0 {
		return found, nil
	}
	sources, err := contentsOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		texts, err := source.Load(ctx, kind, ids)
		if err != nil {
			return nil, err
		}
		for id, content := range texts {
			if strings.TrimSpace(content) != "" {
				found[id] = append(found[id], written{source.Key, content})
			}
		}
	}
	return found, nil
}

func affected(ctx context.Context, event change.Event) (refreshes []search.Refresh, listened bool, err error) {
	declared, err := module.Extensions[*search.Content](ctx)
	if err != nil {
		return nil, false, err
	}
	for _, source := range declared {
		if !slices.Contains(source.Listens, event.Type) {
			continue
		}
		listened = true
		found, err := source.Affected(ctx, event)
		if err != nil {
			return nil, true, err
		}
		refreshes = append(refreshes, found...)
	}
	return refreshes, listened, nil
}

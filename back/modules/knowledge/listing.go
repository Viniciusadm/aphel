package knowledge

import (
	"context"

	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

func entityIn(ctx context.Context) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(article)
}

func each(ctx context.Context, filter *query.Filter, size int, visit func([]record.Values) (more bool)) error {
	known, err := entityIn(ctx)
	if err != nil {
		return err
	}
	for offset := 0; ; offset += size {
		ids, _, err := query.List(ctx, known, &query.Query{Filter: filter, Offset: offset, Limit: size})
		if err != nil {
			return err
		}
		page, err := records.Listed(ctx, known, ids)
		if err != nil {
			return err
		}
		if !visit(page) || len(ids) < size {
			return nil
		}
	}
}

func readable(ctx context.Context, ids []string) (map[string]content, error) {
	known, err := entityIn(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := query.Among(ctx, db, known, ids)
	if err != nil {
		return nil, err
	}
	loaded, err := records.Listed(ctx, known, visible)
	texts := make(map[string]content, len(loaded))
	for _, values := range loaded {
		if text, ok := published(values); ok {
			texts[written(values, "id")] = text
		}
	}
	return texts, err
}

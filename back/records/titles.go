package records

import (
	"context"

	"aphel/access"
	"aphel/fields"
	"aphel/record"
	"aphel/tenant"
)

func Titles(ctx context.Context, entity *record.Entity, ids []string) (map[string]string, error) {
	titles := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return titles, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	if err != nil {
		return nil, err
	}
	title := titleOf(set)
	if title == nil {
		return titles, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	values, err := systemValues(ctx, db, entity, ids, func(known *record.Field) bool { return known.Key == title.Key }, "")
	for id, value := range values {
		if written, valid := value[title.Key].(string); valid {
			titles[id] = written
		}
	}
	return titles, err
}

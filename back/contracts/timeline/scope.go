package timeline

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/module"
	"aphel/query"
)

func AddEventsOf(ctx context.Context, s *database.Statement, kind, column, id string) error {
	owner, enabled, err := module.EnabledEntity(ctx, kind)
	if err != nil || !enabled || access.Require(ctx, owner.Read) != nil {
		return err
	}
	plan, err := query.Prepare(ctx, owner, &query.Query{Archived: query.WithArchived, Limit: 1})
	if err != nil {
		return err
	}
	plan.Filter = append(plan.Filter, query.Matching("{record}."+database.Quote(column)+" = ?", id))
	if err := plan.Constrain(ctx); err != nil {
		return err
	}
	s.Add(" OR (e.record_type = ? AND e.record_id IN (", kind).Append(plan.IDs()).Add("))")
	return nil
}

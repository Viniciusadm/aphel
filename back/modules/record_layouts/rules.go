package record_layouts

import (
	"context"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/conditions"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/record"
)

func required(ctx context.Context, set *fields.Set, values record.Values, mode record.Mode) (fault.Problems, error) {
	layout, zone, err := ruling(ctx, set.Entity.Type, mode)
	if err != nil || layout == nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	known := &conditions.Context{Now: now, Zone: zone, UserID: scope.UserID, Types: conditions.TypesOf(set)}
	return layout.missing(set, completed(set, values, mode, now), known), nil
}

func (l *FormLayout) missing(set *fields.Set, values record.Values, known *conditions.Context) (problems fault.Problems) {
	for placed := range l.fields() {
		if placed.Required == nil {
			continue
		}
		target := set.Active(placed.Key)
		if target == nil || target.Definition.Required || conditions.HasValue(values[placed.Key]) {
			continue
		}
		if placed.Visible != nil && !known.Matches(placed.Visible, values) || !known.Matches(placed.Required, values) {
			continue
		}
		path := placed.Key
		if target.Custom() {
			path = fields.CustomPath(path)
		}
		problems.Check(path, field.Required)
	}
	return problems
}

func completed(set *fields.Set, values record.Values, mode record.Mode, now time.Time) record.Values {
	filled := make(record.Values, len(values)+3)
	for key, value := range values {
		filled[key] = value
	}
	fill := func(key string, value string) {
		if value != "" && set.Active(key) != nil && !conditions.HasValue(filled[key]) {
			filled[key] = value
		}
	}
	fill("name", strings.TrimSpace(part(values, "first_name")+" "+part(values, "last_name")))
	if mode == record.Creating {
		fill("created_at", clock.Text(now))
	}
	fill("updated_at", clock.Text(now))
	return filled
}

func part(values record.Values, key string) string {
	switch written := values[key].(type) {
	case string:
		return strings.TrimSpace(written)
	case *string:
		if written != nil {
			return strings.TrimSpace(*written)
		}
	}
	return ""
}

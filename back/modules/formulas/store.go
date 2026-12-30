package formulas

import (
	"context"
	"strconv"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/formula"
	"aphel/record"

	"github.com/shopspring/decimal"
)

var everyone = access.Visibility{Reach: access.Organization}

func typesWithFormulas(ctx context.Context, q database.Querier) ([]string, error) {
	return database.All(ctx, q, scanText,
		"SELECT DISTINCT record_type FROM field_definitions WHERE field_type = ? AND is_active ORDER BY record_type", field.Formula)
}

func scanText(row database.Row) (found string, err error) { return found, row.Scan(&found) }

func selected(known *fields.Resolved) string {
	expression := known.System.Expression("r")
	switch kindOf(known.Type) {
	case formula.Number:
		return "CAST(CAST(" + expression + " AS DECIMAL(30,6)) AS CHAR)"
	case formula.Date:
		if known.Type == field.DateTime {
			return "DATE_FORMAT(" + expression + ", '%Y-%m-%d %H:%i:%s')"
		}
	}
	return "CAST(" + expression + " AS CHAR)"
}

type row struct {
	id    string
	cells []*string
}

func systemValues(ctx context.Context, q database.Querier, scope *access.Scope, entity *record.Entity, known []*fields.Resolved, ids []string) ([]row, error) {
	s := database.NewStatement("SELECT r.id")
	for _, wanted := range known {
		s.Add(", " + selected(wanted))
	}
	s.Add(" FROM " + database.Quote(entity.Table) + " r WHERE ")
	entity.Live(s, scope, everyone, "r")
	s.Add(" AND r.id IN ").AddList(ids)
	return database.Select(ctx, q, func(scanned database.Row) (row, error) {
		found := row{cells: make([]*string, len(known))}
		targets := []any{&found.id}
		for index := range found.cells {
			targets = append(targets, &found.cells[index])
		}
		return found, scanned.Scan(targets...)
	}, s)
}

type measure struct {
	parent string
	value  *decimal.Decimal
}

func (r *relation) measured(aggregate formula.Aggregate) string {
	value := "1"
	switch wanted := r.field(aggregate.Field); {
	case aggregate.Function == "count":
		return "COUNT(*)"
	case wanted == nil:
	case wanted.custom != "":
		value = "v.value_number"
	default:
		value = database.Column("t", wanted.column)
	}
	return map[string]string{"sum": "SUM(", "avg": "AVG(", "min": "MIN(", "max": "MAX("}[aggregate.Function] + value + ")"
}

func (r *relation) parentColumn() string {
	switch {
	case r.items != nil:
		return database.Column("t", r.items.ParentColumn)
	case r.path.Kind == record.HasMany:
		return database.Column("t", r.path.IDColumn)
	}
	own, _ := r.path.LinkColumns()
	return "l." + own
}

func (r *relation) aggregated(scope *access.Scope, aggregate formula.Aggregate, ids []string) *database.Statement {
	parent := r.parentColumn()
	s := database.NewStatement("SELECT " + parent + ", CAST(" + r.measured(aggregate) + " AS DECIMAL(30,6)) FROM ")
	if r.items != nil {
		s.Add(database.Quote(r.items.Table) + " t WHERE " + parent + " IN ").AddList(ids)
		if partition := r.items.Partition; partition != nil {
			s.Add(" AND "+database.Column("t", partition.Column)+" = ?", partition.Value)
		}
		return s.Add(" GROUP BY " + parent)
	}
	table := database.Quote(r.target.Table) + " t"
	if r.path.Kind == record.Relationship {
		_, reached := r.path.LinkColumns()
		s.Add("record_relations l JOIN " + table + " ON t.id = l." + reached)
	} else {
		s.Add(table)
	}
	if wanted := r.field(aggregate.Field); wanted != nil && wanted.custom != "" {
		s.Add(" LEFT JOIN custom_field_values v ON v.record_id = t.id AND v.record_type = ? AND v.field_id = ?", r.target.Type, wanted.custom)
	}
	s.Add(" WHERE ")
	if r.path.Kind == record.Relationship {
		s.Add("l.relationship_id = ? AND ", r.path.Relationship)
	}
	r.target.Live(s, scope, everyone, "t")
	return s.Add(" AND " + parent + " IN ").AddList(ids).Add(" GROUP BY " + parent)
}

func aggregateOver(ctx context.Context, q database.Querier, scope *access.Scope, known *relation, aggregate formula.Aggregate, ids []string) (map[string]any, error) {
	rows, err := database.Select(ctx, q, func(scanned database.Row) (found measure, err error) {
		return found, scanned.Scan(&found.parent, &found.value)
	}, known.aggregated(scope, aggregate, ids))
	found := make(map[string]any, len(rows))
	for _, scanned := range rows {
		if scanned.value != nil {
			found[scanned.parent] = *scanned.value
		}
	}
	return found, err
}

func parentsOf(ctx context.Context, q database.Querier, known *relation, children []string) ([]string, error) {
	parent := known.parentColumn()
	s := database.NewStatement("SELECT DISTINCT " + parent + " FROM ")
	if known.path.Kind == record.HasMany {
		s.Add(database.Quote(known.target.Table) + " t WHERE " + parent + " IS NOT NULL AND t.id IN ").AddList(children)
	} else {
		_, reached := known.path.LinkColumns()
		s.Add("record_relations l WHERE l.relationship_id = ? AND l."+reached+" IN ", known.path.Relationship).AddList(children)
	}
	return database.Select(ctx, q, scanText, s)
}

func liveIDs(ctx context.Context, q database.Querier, scope *access.Scope, entity *record.Entity, after string) ([]string, error) {
	s := database.NewStatement("SELECT r.id FROM " + database.Quote(entity.Table) + " r WHERE ")
	entity.Live(s, scope, everyone, "r")
	if after != "" {
		s.Add(" AND r.id > ?", after)
	}
	return database.Select(ctx, q, scanText, s.Add(" ORDER BY r.id LIMIT "+strconv.Itoa(batch)))
}

func markDailyRun(ctx context.Context, q database.Querier, day time.Time) (bool, error) {
	written := day.Format(field.DayLayout)
	updated, err := database.Exec(ctx, q, "UPDATE formula_daily_runs SET local_date = ?, ran_at = ? WHERE id = 1 AND local_date <> ?", written, clock.Now(), written)
	if err != nil || updated > 0 {
		return err == nil, err
	}
	inserted, err := database.Exec(ctx, q, "INSERT IGNORE INTO formula_daily_runs (id, local_date, ran_at) VALUES (1, ?, ?)", written, clock.Now())
	return inserted > 0, err
}

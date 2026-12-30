package query

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"aphel/database"
	"aphel/module"
	"aphel/period"
	"aphel/record"
	"aphel/tenant"
)

type LookupTitle struct {
	Type   string
	Table  string
	Column string
}

func lookupTitle(ctx context.Context, kind string) (*labelSource, error) {
	declared, err := module.Extensions[LookupTitle](ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range declared {
		if known.Type == kind {
			return &labelSource{table: known.Table, column: known.Column}, nil
		}
	}
	return nil, nil
}

func RunAggregate(ctx context.Context, wanted *Aggregate) (*Aggregated, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(wanted.Type)
	if err != nil {
		return nil, err
	}
	a := &aggregation{}
	if a.resolver, err = newResolver(ctx, entity); err != nil {
		return nil, err
	}
	if err := a.scope.Require(entity.Read); err != nil {
		return nil, err
	}
	if err := a.resolve(wanted); err != nil {
		return nil, err
	}
	a.base, err = a.prepare(&Query{Filter: wanted.Filter, Archived: wanted.archived(), Limit: 1})
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.base.Constrain(ctx); err != nil {
		return nil, err
	}
	a.offsets = a.shifts()
	return a.run(db)
}

func (a *aggregation) shifts() []period.Offset {
	if !slices.ContainsFunc(a.groups, func(group groupPlan) bool { return group.column.Granularity != nil && group.column.Type == "datetime" }) {
		return nil
	}
	from, until := time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), a.calendar.now.AddDate(0, 0, 3650)
	if a.period != nil {
		from, until = a.period.Starts, a.period.Ends.AddDate(0, 0, 2)
		if a.previous != nil && a.previous.Starts.Before(from) {
			from = a.previous.Starts
		}
		from = from.AddDate(0, 0, -2)
	}
	return period.Offsets(a.calendar.zone, from, until)
}

func (a *aggregation) during(within *period.Period) *Plan {
	if within == nil {
		return a.base
	}
	known := a.set.Active(a.field)
	until := within.To.AddDate(0, 0, 1)
	tested := between(within.From, within.To)
	if known.Type == "datetime" {
		tested = a.calendar.days(known.Type, &within.From, &until)
	}
	plan := *a.base
	plan.Filter = append(slices.Clone(a.base.Filter), &condition{target: targetOf(known), test: tested})
	return &plan
}

func (a *aggregation) totals(q database.Querier, plan *Plan) (Row, error) {
	rows, err := a.rows(q, plan, nil, 1)
	if err != nil || len(rows) == 0 {
		return Row{Values: a.zeros()}, err
	}
	return rows[0], nil
}

func (a *aggregation) run(q database.Querier) (*Aggregated, error) {
	result := &Aggregated{Type: a.entity.Type, Timezone: a.calendar.zone.String(), Groups: []GroupColumn{}, Period: a.rangeOf(a.period), Previous: a.rangeOf(a.previous)}
	for index := range a.groups {
		result.Groups = append(result.Groups, a.groups[index].column)
	}
	for index := range a.metrics {
		result.Metrics = append(result.Metrics, a.metrics[index].column)
	}
	current := a.during(a.period)
	rows, err := a.rows(q, current, a.groups, a.limit+1)
	if err != nil {
		return nil, err
	}
	result.Truncated = len(rows) > a.limit
	rows = rows[:min(len(rows), a.limit)]
	total := Row{}
	if len(a.groups) == 0 && len(rows) == 1 {
		total = rows[0]
	} else if total, err = a.totals(q, current); err != nil {
		return nil, err
	}
	result.Totals.Values = total.Values
	if a.previous != nil {
		if rows, err = a.compared(q, rows, result); err != nil {
			return nil, err
		}
	}
	result.Rows = a.filled(rows, result.Truncated)
	return result, a.name(q, result.Rows)
}

func (a *aggregation) compared(q database.Querier, rows []Row, result *Aggregated) ([]Row, error) {
	before := a.during(a.previous)
	past, err := a.rows(q, before, a.groups, mostRows+1)
	if err != nil {
		return nil, err
	}
	total, err := a.totals(q, before)
	if err != nil {
		return nil, err
	}
	result.Totals.Previous = total.Values
	return a.assemble(rows, a.moved(past), result.Truncated), nil
}

func (a *aggregation) rangeOf(within *period.Period) *Range {
	if within == nil {
		return nil
	}
	return &Range{a.field, within.Preset, within.From.Format(period.DayLayout), within.To.Format(period.DayLayout)}
}

func (r *Row) key() string {
	var written strings.Builder
	for _, group := range r.Groups {
		if group.Value != nil {
			written.WriteString("=" + *group.Value)
		}
		written.WriteByte(0)
	}
	return written.String()
}

func (a *aggregation) timed(group *groupPlan) bool {
	return group.column.Granularity != nil && group.related == nil && group.column.Key == a.field
}

func (a *aggregation) moved(past []Row) []Row {
	kept := past[:0]
	matching := make([]map[string]string, len(a.groups))
	for index := range a.groups {
		if !a.timed(&a.groups[index]) {
			continue
		}
		granularity := *a.groups[index].column.Granularity
		before, now := granularity.Buckets(a.previous.From, a.previous.To), granularity.Buckets(a.period.From, a.period.To)
		matching[index] = map[string]string{}
		for position := range min(len(before), len(now)) {
			matching[index][before[position]] = now[position]
		}
	}
	for _, row := range past {
		known := true
		for index := range row.Groups {
			if value := row.Groups[index].Value; matching[index] != nil && value != nil {
				current, found := matching[index][*value]
				row.Groups[index].Value, known = &current, known && found
			}
		}
		if known {
			kept = append(kept, row)
		}
	}
	return kept
}

func (a *aggregation) assemble(rows, past []Row, truncated bool) []Row {
	before := make(map[string]Row, len(past))
	for _, row := range past {
		before[row.key()] = row
	}
	for index := range rows {
		key := rows[index].key()
		rows[index].Previous = a.zeros()
		if known, found := before[key]; found {
			rows[index].Previous = known.Values
			delete(before, key)
		}
	}
	if truncated {
		return rows
	}
	for _, row := range past {
		known, left := before[row.key()]
		if left {
			delete(before, row.key())
			rows = append(rows, Row{Groups: row.Groups, Values: a.zeros(), Previous: known.Values})
		}
	}
	return rows
}

func (a *aggregation) filled(rows []Row, truncated bool) []Row {
	byGroup := len(a.order) == 0 || a.order[0].group == 0
	if len(a.groups) != 1 || a.period == nil || truncated || !byGroup || !a.timed(&a.groups[0]) {
		return append([]Row{}, rows...)
	}
	seen := map[string]bool{}
	for index := range rows {
		seen[rows[index].key()] = true
	}
	for _, key := range a.groups[0].column.Granularity.Buckets(a.period.From, a.period.To) {
		row := Row{Groups: []GroupValue{{Value: &key}}, Values: a.zeros()}
		if a.previous != nil {
			row.Previous = a.zeros()
		}
		if !seen[row.key()] {
			rows = append(rows, row)
		}
	}
	direction := 1
	if len(a.order) > 0 && a.order[0].descending {
		direction = -1
	}
	slices.SortStableFunc(rows, func(left, right Row) int { return direction * cmp.Compare(left.key(), right.key()) })
	return rows
}

func (a *aggregation) name(q database.Querier, rows []Row) error {
	for index := range a.groups {
		labels := a.groups[index].labels
		if labels == nil {
			continue
		}
		wanted := map[string]bool{}
		for _, row := range rows {
			if value := row.Groups[index].Value; value != nil {
				wanted[*value] = true
			}
		}
		if len(wanted) == 0 {
			continue
		}
		names, err := labels.names(a.ctx, q, a.scope, slices.Sorted(maps.Keys(wanted)))
		if err != nil {
			return err
		}
		for _, row := range rows {
			value := &row.Groups[index]
			if value.Value == nil {
				continue
			}
			if name, found := names[*value.Value]; found {
				value.Label = &name
			}
		}
	}
	return nil
}

type AggregateField struct {
	Key       string     `json:"key"`
	Label     string     `json:"label"`
	Type      string     `json:"field_type"`
	Virtual   bool       `json:"is_virtual"`
	Groupable bool       `json:"groupable"`
	Temporal  bool       `json:"temporal"`
	Functions []Function `json:"functions"`
}

type AggregateRelation struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Target   string `json:"target_record_type"`
	Single   bool   `json:"single"`
	Readable bool   `json:"readable"`
}

type AggregateSchema struct {
	Type          string               `json:"record_type"`
	Granularities []period.Granularity `json:"granularities"`
	Fields        []AggregateField     `json:"fields"`
	Relations     []AggregateRelation  `json:"relations"`
}

func DescribeAggregate(ctx context.Context, kind string) (*AggregateSchema, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	r, err := newResolver(ctx, entity)
	if err != nil {
		return nil, err
	}
	if err := r.scope.Require(entity.Read); err != nil {
		return nil, err
	}
	schema := &AggregateSchema{Type: entity.Type, Granularities: period.Granularities, Fields: r.aggregated(), Relations: []AggregateRelation{}}
	for index := range entity.Relations {
		relation := &entity.Relations[index]
		schema.Relations = append(schema.Relations, AggregateRelation{relation.Key, relation.Labels.Text(), relation.Target, relation.Join() != nil, r.readable(relation)})
	}
	return schema, nil
}

func (r *resolver) readable(relation *record.Relation) bool {
	target := r.registry.Find(relation.Target)
	return target != nil && r.scope.Has(target.Read)
}

func (r *resolver) aggregated() []AggregateField {
	described := []AggregateField{}
	for index := range r.set.Fields {
		if known := &r.set.Fields[index]; known.Usable() {
			described = append(described, AggregateField{
				Key: known.Key, Label: known.Label, Type: string(known.Type), Groupable: groupable(known.Type), Temporal: temporal(known.Type), Functions: functionsOf(known.Type),
			})
		}
	}
	virtual := func(key, label, kind string) {
		if r.set.Find(key) == nil {
			described = append(described, AggregateField{Key: key, Label: label, Type: kind, Virtual: true, Groupable: true, Functions: []Function{}})
		}
	}
	if r.labels != nil {
		virtual(r.labels.Key, r.labels.Label, "multi_select")
	}
	if r.entity.OwnerColumn != "" {
		virtual(ownerTeam, ownerTeamLabel, "record")
	}
	return described
}

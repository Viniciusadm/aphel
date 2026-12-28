package query

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/database"
	"aphel/field"
	"aphel/period"
	"aphel/record"

	"github.com/shopspring/decimal"
)

func valueJoin(s *database.Statement, table, alias, kind, source, fieldID string) {
	s.Add(" LEFT JOIN "+table+" "+alias+" ON "+alias+".record_type = ? AND "+alias+".record_id = "+source+".id AND "+alias+".field_id = ?", kind, fieldID)
}

func (g *groupPlan) source(index int) string {
	if g.related != nil {
		return fmt.Sprintf("gr%d", index)
	}
	return recordAlias
}

func (g *groupPlan) value(index int) string {
	join := fmt.Sprintf("gj%d.", index)
	switch {
	case g.target.system != nil:
		return g.target.system.Expression(g.source(index))
	case g.target.custom != nil:
		return join + string(g.target.custom.Type.Column())
	case g.target.ownerTeam:
		return join + "team_id"
	}
	return join + "value_id"
}

func shift(s *database.Statement, expression string, kind field.Type, offsets []period.Offset) {
	if kind != field.DateTime || len(offsets) == 0 {
		s.Add(expression)
		return
	}
	s.Add("DATE_ADD(" + expression + ", INTERVAL ")
	if len(offsets) == 1 {
		s.Add("? SECOND)", offsets[0].Seconds)
		return
	}
	s.Add("(CASE")
	for _, offset := range offsets {
		if offset.Until == nil {
			s.Add(" ELSE ?", offset.Seconds)
			continue
		}
		s.Add(" WHEN "+expression+" < ? THEN ?", *offset.Until, offset.Seconds)
	}
	s.Add(" END) SECOND)")
}

var bucketFormats = map[period.Granularity][]string{
	period.ByDay:     {"DATE_FORMAT(", ", '%Y-%m-%d')"},
	period.ByWeek:    {"DATE_FORMAT(DATE_SUB(DATE(", "), INTERVAL WEEKDAY(", ") DAY), '%Y-%m-%d')"},
	period.ByMonth:   {"DATE_FORMAT(", ", '%Y-%m-01')"},
	period.ByQuarter: {"CONCAT(YEAR(", "), '-', LPAD((QUARTER(", ") - 1) * 3 + 1, 2, '0'), '-01')"},
	period.ByYear:    {"DATE_FORMAT(", ", '%Y-01-01')"},
}

func (g *groupPlan) key(s *database.Statement, index int, offsets []period.Offset) {
	expression := g.value(index)
	if g.column.Granularity == nil {
		s.Add("CAST(" + expression + " AS CHAR)")
		return
	}
	for position, part := range bucketFormats[*g.column.Granularity] {
		if position > 0 {
			shift(s, expression, g.column.Type, offsets)
		}
		s.Add(part)
	}
}

func (g *groupPlan) join(s *database.Statement, plan *Plan, index int) {
	entity, source := plan.Entity, g.source(index)
	if g.related != nil {
		entity = g.related.target
		path := g.related.relation.Join()
		reached := database.Column(recordAlias, path.IDColumn)
		if path.Kind == record.Relationship {
			link := fmt.Sprintf("grl%d", index)
			own, other := path.LinkColumns()
			s.Add(" LEFT JOIN record_relations "+link+" ON "+link+".relationship_id = ? AND "+link+"."+own+" = r.id", path.Relationship)
			reached = link + "." + other
		}
		s.Add(" LEFT JOIN " + database.Quote(entity.Table) + " " + source + " ON " + source + ".id = " + reached + " AND ")
		entity.Live(s, plan.Scope, g.related.visible, source)
	}
	alias := fmt.Sprintf("gj%d", index)
	switch {
	case g.target.custom != nil:
		table := "custom_field_values"
		if g.target.custom.Type.Column() == field.OptionsColumn {
			table = "custom_field_multi_values"
		}
		valueJoin(s, table, alias, entity.Type, source, g.target.custom.ID)
	case g.target.ownerTeam:
		s.Add(" LEFT JOIN team_memberships " + alias + " ON " + alias + ".user_id = " + database.Column(recordAlias, entity.OwnerColumn))
	case g.target.set:
		s.Add(" LEFT JOIN (SELECT record_type, record_id, "+database.Quote(plan.set.ValueColumn)+" AS value_id FROM "+database.Quote(plan.set.Links)+") "+alias+
			" ON "+alias+".record_type = ? AND "+alias+".record_id = "+source+".id", entity.Type)
	}
}

func (g *groupPlan) sort(s *database.Statement, index int, descending bool) {
	alias, direction := fmt.Sprintf("g%d", index), " ASC"
	if descending {
		direction = " DESC"
	}
	s.Add("(" + alias + " IS NULL) ASC, ")
	if g.labels != nil && len(g.labels.options) > 0 {
		values := make([]any, len(g.labels.options))
		for position, option := range g.labels.options {
			values[position] = option.Value
		}
		place := "FIELD(" + alias + ", " + database.Marks(len(values)) + ")"
		s.Add("("+place+" = 0) ASC, ", values...).Add(place+direction+", ", values...)
	}
	if g.column.Type.Among(field.Number, field.Currency) {
		alias = "CAST(" + alias + " AS DECIMAL(30,6))"
	}
	s.Add(alias + direction)
}

func (m *measure) value(alias string) string {
	if m.target.system != nil {
		return m.target.system.Expression(recordAlias)
	}
	return alias + "." + m.column
}

func (m *measure) join(s *database.Statement, plan *Plan, alias string) {
	if m != nil && m.target.custom != nil {
		valueJoin(s, "custom_field_values", alias, plan.Entity.Type, recordAlias, m.target.custom.ID)
	}
}

func (m *metricPlan) expression(index int) string {
	if m.from == nil {
		return "COUNT(DISTINCT r.id)"
	}
	alias := fmt.Sprintf("mv%d", index)
	value := m.from.value(alias)
	if m.to != nil {
		value = "(TIMESTAMPDIFF(SECOND, " + value + ", " + m.to.value(alias+"t") + ") / " + m.column.Unit.seconds() + ")"
	}
	if m.column.Function == Count {
		return "COUNT(DISTINCT CASE WHEN " + value + " IS NOT NULL THEN r.id END)"
	}
	return "CAST(" + strings.ToUpper(string(m.column.Function)) + "(" + value + ") AS DECIMAL(30,6))"
}

func (a *aggregation) statement(plan *Plan, groups []groupPlan, limit int) *database.Statement {
	s := database.NewStatement("SELECT ")
	for index := range groups {
		groups[index].key(s, index, a.offsets)
		s.Add(fmt.Sprintf(" AS g%d, ", index))
	}
	for index := range a.metrics {
		if index > 0 {
			s.Add(", ")
		}
		s.Add(a.metrics[index].expression(index) + fmt.Sprintf(" AS m%d", index))
	}
	plan.from(s)
	for index := range groups {
		groups[index].join(s, plan, index)
	}
	for index := range a.metrics {
		alias := fmt.Sprintf("mv%d", index)
		a.metrics[index].from.join(s, plan, alias)
		a.metrics[index].to.join(s, plan, alias+"t")
	}
	plan.where(s, false)
	if len(groups) > 0 {
		a.arrange(s, groups)
	}
	return s.Add(" LIMIT ?", limit)
}

func (a *aggregation) arrange(s *database.Statement, groups []groupPlan) {
	names := make([]string, len(groups))
	for index := range groups {
		names[index] = fmt.Sprintf("g%d", index)
	}
	s.Add(" GROUP BY " + strings.Join(names, ", ") + " ORDER BY ")
	var arranged []int
	for _, order := range a.order {
		if order.group >= 0 {
			groups[order.group].sort(s, order.group, order.descending)
			arranged = append(arranged, order.group)
		} else {
			alias, direction := fmt.Sprintf("m%d", order.metric), " ASC"
			if order.descending {
				direction = " DESC"
			}
			s.Add("(" + alias + " IS NULL) ASC, " + alias + direction)
		}
		s.Add(", ")
	}
	for index := range groups {
		if !slices.Contains(arranged, index) {
			groups[index].sort(s, index, false)
			s.Add(", ")
		}
	}
	s.Add("NULL")
}

func (a *aggregation) rows(q database.Querier, plan *Plan, groups []groupPlan, limit int) ([]Row, error) {
	return database.Select(a.ctx, q, func(row database.Row) (found Row, err error) {
		found = Row{Groups: make([]GroupValue, len(groups)), Values: make([]*decimal.Decimal, len(a.metrics))}
		targets := make([]any, 0, len(groups)+len(a.metrics))
		for index := range groups {
			targets = append(targets, &found.Groups[index].Value)
		}
		for index := range a.metrics {
			targets = append(targets, &found.Values[index])
		}
		if err := row.Scan(targets...); err != nil {
			return found, err
		}
		for index := range groups {
			found.Groups[index].Value = tidyKey(groups[index].column.Type, found.Groups[index].Value)
		}
		a.fillZeros(found.Values)
		return found, nil
	}, a.statement(plan, groups, limit))
}

func (a *aggregation) fillZeros(values []*decimal.Decimal) {
	for index := range values {
		if values[index] == nil && a.metrics[index].column.Function.additive() {
			values[index] = &decimal.Decimal{}
		}
	}
}

func (a *aggregation) zeros() []*decimal.Decimal {
	values := make([]*decimal.Decimal, len(a.metrics))
	a.fillZeros(values)
	return values
}

func tidyKey(kind field.Type, value *string) *string {
	if value == nil {
		return nil
	}
	switch {
	case kind == field.Checkbox:
		checked := fmt.Sprint(*value == "1")
		return &checked
	case kind.Among(field.Number, field.Currency):
		if number, err := decimal.NewFromString(*value); err == nil {
			written := number.String()
			return &written
		}
	case *value == "":
		return nil
	}
	return value
}

func (l *labelSource) names(ctx context.Context, q database.Querier, scope *access.Scope, ids []string) (map[string]string, error) {
	names := map[string]string{}
	if l.table == "" {
		for _, option := range l.options {
			names[option.Value] = option.Labels.Text()
		}
		return names, nil
	}
	s := database.NewStatement("SELECT r.id, " + database.Column("r", l.column) + " FROM " + database.Quote(l.table) + " r WHERE ")
	if l.entity != nil {
		l.entity.Live(s, scope, l.visible, "r")
		s.Add(" AND ")
	}
	_, err := database.Select(ctx, q, func(row database.Row) (id string, err error) {
		var name *string
		if err = row.Scan(&id, &name); name != nil {
			names[id] = *name
		}
		return id, err
	}, s.Add("r.id IN ").AddList(ids))
	return names, err
}

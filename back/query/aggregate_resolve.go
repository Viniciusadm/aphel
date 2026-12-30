package query

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"aphel/access"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/period"
	"aphel/record"
)

type measure struct {
	target target
	column string
}

type metricPlan struct {
	column   MetricColumn
	from, to *measure
}

type labelSource struct {
	table   string
	column  string
	entity  *record.Entity
	visible access.Visibility
	options []field.Choice
}

type groupPlan struct {
	column  GroupColumn
	target  target
	related *related
	labels  *labelSource
}

type aggregateOrder struct {
	group, metric int
	descending    bool
}

type aggregation struct {
	*resolver
	base     *Plan
	groups   []groupPlan
	metrics  []metricPlan
	order    []aggregateOrder
	limit    int
	field    string
	period   *period.Period
	previous *period.Period
	offsets  []period.Offset
}

func groupable(kind field.Type) bool { return kind != field.LongText }

func temporal(kind field.Type) bool { return kind.Among(field.Date, field.DateTime) }

func functionsOf(kind field.Type) []Function {
	switch {
	case kind.Among(field.Number, field.Currency):
		return []Function{Count, Sum, Average, Minimum, Maximum}
	case kind.HoldsFiles() || kind.Among(field.MultiSelect, field.References):
		return []Function{}
	}
	return []Function{Count}
}

func (a *aggregation) resolve(wanted *Aggregate) error {
	metrics := wanted.metrics()
	if len(wanted.Groups) > mostGroups {
		a.problems.Check("group_by", fmt.Sprintf("at most %d groups are allowed", mostGroups))
	}
	if len(metrics) == 0 || len(metrics) > mostMetrics {
		a.problems.Check("metrics", fmt.Sprintf("must have between 1 and %d metrics", mostMetrics))
	}
	a.limit = defaultRows
	if wanted.Limit != nil {
		a.limit = int(*wanted.Limit)
	}
	if a.limit < 1 || a.limit > mostRows {
		a.problems.Check("limit", fmt.Sprintf("must be between 1 and %d", mostRows))
	}
	for index, by := range wanted.Groups[:min(len(wanted.Groups), mostGroups)] {
		planned, err := a.group(&by, fmt.Sprintf("group_by.%d", index))
		if err != nil {
			return err
		}
		if planned != nil {
			a.groups = append(a.groups, *planned)
		}
	}
	for index := range metrics[:min(len(metrics), mostMetrics)] {
		path := fmt.Sprintf("metrics.%d", index)
		planned := a.metric(&metrics[index], path)
		switch {
		case planned == nil:
		case slices.ContainsFunc(a.metrics, func(known metricPlan) bool { return known.column.Key == planned.column.Key }):
			a.problems.Check(path, "is repeated")
		default:
			a.metrics = append(a.metrics, *planned)
		}
	}
	a.orders(wanted.Sort)
	if wanted.Period != nil {
		a.within(wanted.Period)
	}
	if wanted.Compare && a.period == nil {
		a.problems.Check("compare_to_previous", "requires a period")
	} else if wanted.Compare {
		previous := a.period.Previous()
		a.previous = &previous
	}
	return fields.QueryFailure(invalidAggregate, a.problems)
}

func (a *aggregation) group(by *GroupBy, path string) (*groupPlan, error) {
	relation, name, dotted := Relation(by.Field)
	if !dotted {
		return a.fieldGroup(a.resolver, by.Field, by, path, true)
	}
	known := a.entity.Relation(relation)
	if known != nil && a.registry.Find(known.Target) != nil && known.Join() == nil {
		a.problems.Check(path+".field", "only fields of a single related record can be used as groups")
		return nil, nil
	}
	inner, link, err := a.reach(relation, path+".field", unknownField)
	if err != nil || inner == nil {
		return nil, err
	}
	planned, err := a.fieldGroup(inner, name, by, path, false)
	if err != nil || planned == nil {
		return nil, err
	}
	planned.column.Key, planned.related = by.Field, link
	planned.column.Label = link.relation.Labels.Text() + " › " + planned.column.Label
	return planned, nil
}

func (a *aggregation) fieldGroup(r *resolver, key string, by *GroupBy, path string, virtual bool) (*groupPlan, error) {
	if virtual && r.set.Find(key) == nil {
		switch {
		case r.labels != nil && key == r.labels.Key:
			return &groupPlan{
				column: GroupColumn{Key: key, Label: r.labels.Label, Type: field.MultiSelect}, target: target{set: true},
				labels: &labelSource{table: r.labels.Labels, column: "name"},
			}, nil
		case key == ownerTeam && r.entity.OwnerColumn != "":
			return &groupPlan{column: GroupColumn{Key: key, Label: ownerTeamLabel, Type: field.Record}, target: target{ownerTeam: true}, labels: teamNames}, nil
		}
	}
	known := r.set.Active(key)
	switch {
	case r.set.Hides(key):
		a.problems.Check(path+".field", fields.NotAccessible)
		return nil, nil
	case known == nil:
		a.problems.Check(path+".field", unknownField)
		return nil, nil
	case !groupable(known.Type):
		a.problems.Check(path+".field", "cannot be used as a group")
		return nil, nil
	}
	planned := &groupPlan{column: GroupColumn{Key: key, Label: known.Label, Type: known.Type}, target: targetOf(known)}
	if temporal(known.Type) {
		granularity := period.ByDay
		if by.Granularity != nil {
			granularity = *by.Granularity
		}
		planned.column.Granularity = &granularity
	} else if by.Granularity != nil {
		a.problems.Check(path+".granularity", "can only be used with date fields")
	}
	labels, err := a.labelsOf(known)
	planned.labels = labels
	return planned, err
}

var (
	userNames = &labelSource{table: "users", column: "display_name"}
	teamNames = &labelSource{table: "teams", column: "name"}
)

func (a *aggregation) labelsOf(known *fields.Resolved) (*labelSource, error) {
	switch known.Type {
	case field.Select, field.MultiSelect:
		return &labelSource{options: choicesOf(known)}, nil
	case field.User:
		return userNames, nil
	case field.Team:
		return teamNames, nil
	case field.Record:
		if known.Config.Target == "" {
			return nil, nil
		}
		entity := a.registry.Find(known.Config.Target)
		if entity == nil {
			return lookupTitle(a.ctx, known.Config.Target)
		}
		title := entity.Field(entity.Title)
		if !a.scope.Has(entity.Read) || title == nil {
			return nil, nil
		}
		visible, err := a.scope.Visible(entity.Read)
		return &labelSource{table: entity.Table, column: title.StoredIn(), entity: entity, visible: visible}, err
	}
	return nil, nil
}

func choicesOf(known *fields.Resolved) []field.Choice {
	options := slices.Clone(known.Options)
	slices.SortStableFunc(options, func(left, right field.Option) int { return cmp.Compare(left.Position, right.Position) })
	choices := make([]field.Choice, 0, len(options))
	for _, option := range options {
		key := option.Value
		if known.Custom() {
			key = option.ID
		}
		choices = append(choices, field.Choice{Value: key, Labels: field.Label(option.Label)})
	}
	if known.System == nil {
		return choices
	}
	for _, declared := range known.System.Options {
		if !slices.ContainsFunc(choices, func(choice field.Choice) bool { return choice.Value == declared.Value }) {
			choices = append(choices, declared)
		}
	}
	return choices
}

func (a *aggregation) measured(key, path string) *fields.Resolved {
	if _, _, dotted := Relation(key); dotted {
		a.problems.Check(path, "metrics can only use fields of the record type itself")
		return nil
	}
	known := a.set.Active(key)
	if a.set.Hides(key) {
		a.problems.Check(path, fields.NotAccessible)
	} else if known == nil {
		a.problems.Check(path, unknownField)
	}
	return known
}

func measureOf(known *fields.Resolved) *measure {
	return &measure{target: targetOf(known), column: string(known.Type.Column())}
}

func (a *aggregation) metric(wanted *Metric, path string) *metricPlan {
	planned := &metricPlan{column: MetricColumn{Key: wanted.Key(), Function: wanted.Function, Field: wanted.Field}}
	switch {
	case wanted.Field == nil && wanted.Function != Count:
		a.problems.Check(path+".field", "is required")
		return nil
	case wanted.Field == nil && (wanted.To != nil || wanted.Unit != nil):
		a.problems.Check(path+".field", "is required to measure a duration")
		return nil
	case wanted.Field == nil:
		return planned
	case wanted.To != nil:
		return a.duration(wanted, planned, path)
	case wanted.Unit != nil:
		a.problems.Check(path+".unit", "is only accepted together with to")
		return nil
	}
	known := a.measured(*wanted.Field, path+".field")
	if known == nil {
		return nil
	}
	if !slices.Contains(functionsOf(known.Type), wanted.Function) {
		a.problems.Check(path+".fn", fmt.Sprintf("%s is not supported by %s fields", wanted.Function, known.Type))
		return nil
	}
	planned.column.FieldLabel, planned.column.FieldType, planned.from = &known.Label, &known.Type, measureOf(known)
	return planned
}

func (a *aggregation) duration(wanted *Metric, planned *metricPlan, path string) *metricPlan {
	from, to := a.measured(*wanted.Field, path+".field"), a.measured(*wanted.To, path+".to")
	if from == nil || to == nil {
		return nil
	}
	before := len(a.problems)
	for _, side := range []struct {
		known *fields.Resolved
		path  string
	}{{from, path + ".field"}, {to, path + ".to"}} {
		if !temporal(side.known.Type) {
			a.problems.Check(side.path, "must be a date or date and time field to measure a duration")
		}
	}
	if *wanted.Field == *wanted.To {
		a.problems.Check(path+".to", "must be a different field than field")
	}
	if len(a.problems) > before {
		return nil
	}
	number, unit := field.Number, wanted.unit()
	planned.column.FieldLabel, planned.column.FieldType = &from.Label, &number
	planned.column.To, planned.column.ToLabel, planned.column.Unit = wanted.To, &to.Label, &unit
	planned.from, planned.to = measureOf(from), measureOf(to)
	return planned
}

func (a *aggregation) orders(wanted []AggregateSort) {
	if len(wanted) > mostSorts {
		a.problems.Check("sort", fmt.Sprintf("at most %d sort keys are allowed", mostSorts))
		return
	}
	for index, sort := range wanted {
		group := slices.IndexFunc(a.groups, func(known groupPlan) bool { return known.column.Key == sort.Key })
		metric := slices.IndexFunc(a.metrics, func(known metricPlan) bool { return known.column.Key == sort.Key })
		if group < 0 && metric < 0 {
			a.problems.Check(fmt.Sprintf("sort.%d.key", index), "must be the field of a group or the key of a metric")
			continue
		}
		a.order = append(a.order, aggregateOrder{group, metric, sort.Direction == "desc"})
	}
}

func (a *aggregation) within(wanted *AggregatePeriod) {
	known := a.set.Active(wanted.Field)
	dated := known != nil && temporal(known.Type) && known.Filterable()
	switch {
	case a.set.Hides(wanted.Field):
		a.problems.Check("period.field", fields.NotAccessible)
	case known == nil:
		a.problems.Check("period.field", unknownField)
	case !dated:
		a.problems.Check("period.field", "must be a date or date and time field")
	}
	selection, named := wanted.selection(&a.problems)
	if !dated || !named {
		return
	}
	if selection.Preset == period.Custom && (selection.From == nil || selection.To == nil) {
		a.problems.Check("period", period.ErrMissingRange.Error())
		return
	}
	resolved, err := selection.Resolve(a.calendar.now, a.calendar.zone)
	if err != nil {
		a.problems.Check("period", fmt.Sprintf("must be a valid range of at most %d days", period.LongestCustom))
		return
	}
	a.field, a.period = wanted.Field, &resolved
}

func (p *AggregatePeriod) selection(problems *fault.Problems) (selected period.Selection, named bool) {
	selected.Preset, named = period.Month, true
	if p.Preset != nil {
		selected.Preset = period.Preset(trimmed(*p.Preset))
		if named = selected.Preset.Known(); !named {
			problems.Check("period.preset", "is not a known period")
		}
	} else if p.From != nil || p.To != nil {
		selected.Preset = period.Custom
	}
	day := func(written *string, path string) *time.Time {
		if written == nil {
			return nil
		}
		parsed, err := time.Parse(period.DayLayout, trimmed(*written))
		if err != nil {
			problems.Check(path, "must be a date in the format YYYY-MM-DD")
			return nil
		}
		return &parsed
	}
	selected.From, selected.To = day(p.From, "period.from"), day(p.To, "period.to")
	return selected, named
}

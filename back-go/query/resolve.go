package query

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
)

const (
	ownerTeam    = "owner_team"
	unknownField = "is not a known field"
)

type expansion int

const (
	expandSaved expansion = iota
	acceptSaved
	rejectSaved
)

type counter struct {
	conditions int
	problems   fault.Problems
}

type resolver struct {
	*counter
	ctx      context.Context
	scope    *access.Scope
	registry *record.Registry
	calendar calendar
	set      *fields.Set
	entity   *record.Entity
	labels   *ReferenceSet
	saved    expansion
	nested   bool
}

func newResolver(ctx context.Context, entity *record.Entity) (*resolver, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	if err != nil {
		return nil, err
	}
	labels, err := ReferenceSetOf(ctx)
	if err != nil {
		return nil, err
	}
	now, err := calendarNow(ctx)
	return &resolver{counter: &counter{}, ctx: ctx, scope: scope, registry: registry, calendar: now, set: set, entity: entity, labels: labels}, err
}

func Prepare(ctx context.Context, entity *record.Entity, query *Query) (*Plan, error) {
	r, err := newResolver(ctx, entity)
	if err != nil {
		return nil, err
	}
	return r.prepare(query)
}

func (r *resolver) prepare(query *Query) (*Plan, error) {
	entity := r.entity
	visible, err := r.scope.Visible(entity.Read)
	if err != nil {
		return nil, err
	}
	plan := &Plan{Entity: entity, Scope: r.scope, Visible: visible, Archived: query.Archived, Offset: query.Offset, Limit: query.Limit, set: r.labels}
	if query.Filter != nil {
		node, err := r.node(query.Filter, "filter", 1)
		if err != nil {
			return nil, err
		}
		if node != nil {
			plan.Filter = append(plan.Filter, node)
		}
	}
	plan.Sort = r.sorts(query.Sort)
	plan.search = r.search(query.Search)
	if entity.ArchivedColumn == "" && query.Archived == OnlyArchived {
		r.problems.Check("archived", "records of this type cannot be archived")
	}
	return plan, fields.QueryFailure("invalid query", r.problems)
}

func Check(ctx context.Context, entity *record.Entity, filter *Filter, sort []Sort) (fault.Problems, error) {
	r, err := newResolver(ctx, entity)
	if err != nil {
		return nil, err
	}
	return r.check(filter, sort)
}

func CheckAmong(ctx context.Context, set *fields.Set, filter *Filter, sort []Sort) (fault.Problems, error) {
	r, err := newResolver(ctx, set.Entity)
	if err != nil {
		return nil, err
	}
	r.set, r.nested = set, true
	return r.check(filter, sort)
}

func (r *resolver) check(filter *Filter, sort []Sort) (fault.Problems, error) {
	r.saved = acceptSaved
	if filter != nil {
		if _, err := r.node(filter, "filter", 1); err != nil {
			return nil, err
		}
	}
	r.sorts(sort)
	return r.problems, nil
}

func CheckSaved(ctx context.Context, entity *record.Entity, filter *Filter) (fault.Problems, error) {
	r, err := newResolver(ctx, entity)
	if err != nil {
		return nil, err
	}
	r.saved = rejectSaved
	node, err := r.node(filter, "filter", 1)
	if err != nil {
		return nil, err
	}
	if node == nil && len(r.problems) == 0 {
		r.problems.Check("filter", "must have at least one condition")
	}
	return r.problems, nil
}

func (r *resolver) node(filter *Filter, path string, depth int) (Node, error) {
	if filter.Field == "" && filter.Operator == "" && depth > deepest {
		r.problems.Check(path, fmt.Sprintf("groups can be nested at most %d levels deep", deepest))
		return nil, nil
	}
	switch {
	case filter.Op != "":
		return r.group(filter, path, depth)
	case filter.Inner != nil:
		return r.related(filter, path+".related", depth)
	}
	r.conditions++
	if r.conditions == mostConditions+1 {
		r.problems.Check("filter", fmt.Sprintf("a filter can have at most %d conditions", mostConditions))
	}
	if r.conditions > mostConditions {
		return nil, nil
	}
	return r.condition(filter, path)
}

func (r *resolver) group(filter *Filter, path string, depth int) (Node, error) {
	var nodes []Node
	for index := range filter.Conditions {
		node, err := r.node(&filter.Conditions[index], fmt.Sprintf("%s.conditions.%d", path, index), depth+1)
		if err != nil {
			return nil, err
		}
		if node != nil {
			nodes = append(nodes, node)
		}
	}
	switch len(nodes) {
	case 0:
		return nil, nil
	case 1:
		return nodes[0], nil
	}
	return Group{Or: filter.Op == "or", Nodes: nodes}, nil
}

func (r *resolver) condition(filter *Filter, path string) (Node, error) {
	if filter.Operator == InSavedFilter {
		return r.expanded(filter, path)
	}
	known := r.set.Find(filter.Field)
	if known == nil {
		if node, handled, err := r.virtual(filter, path); handled {
			return node, err
		}
	}
	switch {
	case r.set.Hides(filter.Field):
		r.problems.Check(path+".field", fields.NotAccessible)
		return nil, nil
	case known == nil || !known.Usable():
		r.problems.Check(path+".field", unknownField)
		return nil, nil
	case !known.Filterable():
		r.problems.Check(path+".field", "cannot be used in filters")
		return nil, nil
	case !slices.Contains(Operators(r.registry, known.Definition), filter.Operator):
		r.problems.Check(path+".operator", fmt.Sprintf("%s is not supported by %s fields", filter.Operator, known.Type))
		return nil, nil
	}
	tested, negated, err := r.test(known, filter.Operator, filter.Value)
	if err != nil {
		r.problems.Check(path+".value", err.Error())
		return nil, nil
	}
	return &condition{target: targetOf(known), test: tested, negated: negated}, nil
}

func targetOf(known *fields.Resolved) target {
	if known.System != nil {
		return target{system: known.System}
	}
	return target{custom: known.Definition}
}

func (r *resolver) virtual(filter *Filter, path string) (node Node, handled bool, err error) {
	if relation, name, dotted := strings.Cut(filter.Field, "."); dotted && relation != "" && name != "" {
		node, err = r.through(filter, relation, name, path)
		return node, true, err
	}
	switch {
	case r.labels != nil && filter.Field == r.labels.Key:
		return r.belonging(filter, path, filter.Field, target{set: true}), true, nil
	case filter.Field == "id":
		return r.identity(filter, path), true, nil
	case filter.Field == ownerTeam && r.entity.OwnerColumn != "":
		return r.belonging(filter, path, ownerTeam, target{ownerTeam: true}), true, nil
	}
	return nil, false, nil
}

func (r *resolver) unsupported(filter *Filter, path, kind string) {
	r.problems.Check(path+".operator", fmt.Sprintf("%s is not supported by the %s filter", filter.Operator, kind))
}

func (r *resolver) belonging(filter *Filter, path, kind string, at target) Node {
	switch filter.Operator {
	case IsEmpty, IsNotEmpty:
		if filter.Value != nil {
			r.problems.Check(path+".value", omitted(filter.Operator))
			return nil
		}
		return &condition{target: at, negated: filter.Operator == IsEmpty}
	case In, NotIn:
		ids, err := idsOf(filter.Value)
		if err != nil {
			r.problems.Check(path+".value", err.Error())
			return nil
		}
		return &condition{target: at, test: among(ids), negated: filter.Operator == NotIn}
	}
	r.unsupported(filter, path, kind)
	return nil
}

func omitted(operator Operator) string { return "must be omitted for " + string(operator) }

var identityField = &record.Field{Key: "id", Type: field.Record}

func (r *resolver) identity(filter *Filter, path string) Node {
	built := &condition{target: target{system: identityField}, negated: filter.Operator == NotIn || filter.Operator == Neq}
	var problem string
	switch {
	case filter.Operator == In || filter.Operator == NotIn:
		ids, err := idsOf(filter.Value)
		if err != nil {
			problem = err.Error()
		}
		built.test = among(ids)
	case filter.Operator == Eq || filter.Operator == Neq:
		id, wrong := singleID(filter.Value)
		built.test, problem = compare("=", id), wrong
	case filter.Operator == InGroup && r.entity.Grouped():
		id, wrong := singleID(filter.Value)
		built.test, problem = descending(r.entity, id), wrong
	default:
		r.unsupported(filter, path, "id")
		return nil
	}
	if problem != "" {
		r.problems.Check(path+".value", problem)
		return nil
	}
	return built
}

func (r *resolver) reach(relation, path, unknown string) (*resolver, *related, error) {
	known := r.entity.Relation(relation)
	var target *record.Entity
	if known != nil && !r.nested {
		target = r.registry.Find(known.Target)
	}
	if target == nil {
		r.problems.Check(path, unknown)
		return nil, nil, nil
	}
	if !r.scope.Has(target.Read) {
		r.problems.Check(path, fields.NotAccessible)
		return nil, nil, nil
	}
	visible, err := r.scope.Visible(target.Read)
	if err != nil {
		return nil, nil, err
	}
	set, err := fields.VisibleTo(r.ctx, r.scope, target)
	inner := *r
	inner.set, inner.entity, inner.saved, inner.nested = set, target, rejectSaved, true
	return &inner, &related{relation: known, target: target, visible: visible}, err
}

func (r *resolver) through(filter *Filter, relation, name, path string) (Node, error) {
	inner, link, err := r.reach(relation, path+".field", unknownField)
	if err != nil || inner == nil {
		return nil, err
	}
	link.node, err = inner.condition(&Filter{Field: name, Operator: filter.Operator, Value: filter.Value}, path)
	if err != nil || link.node == nil {
		return nil, err
	}
	return link, nil
}

func (r *resolver) related(filter *Filter, path string, depth int) (Node, error) {
	inner, link, err := r.reach(filter.Related, path+".relationship", "is not a known relation")
	if err != nil || inner == nil {
		return nil, err
	}
	node, err := inner.node(filter.Inner, path+".filter", depth+1)
	if node == nil {
		node = Group{}
	}
	link.node, link.negated = node, filter.None
	return link, err
}

func (r *resolver) expanded(filter *Filter, path string) (Node, error) {
	source, err := SavedFiltersOf(r.ctx)
	if err != nil {
		return nil, err
	}
	if source == nil || source.Field != filter.Field {
		r.problems.Check(path+".field", "must use a contributed saved-filter field")
		return nil, nil
	}
	if r.saved == rejectSaved {
		r.problems.Check(path+".operator", "saved-filter conditions cannot be used here")
		return nil, nil
	}
	id, problem := singleID(filter.Value)
	if problem != "" {
		r.problems.Check(path+".value", problem)
		return nil, nil
	}
	if r.saved == acceptSaved {
		return nil, nil
	}
	found, err := source.Find(r.ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil || found.Type != r.entity.Type {
		r.problems.Check(path+".value", "saved filter was not found")
		return nil, nil
	}
	inner := *r
	inner.counter, inner.saved, inner.nested = &counter{}, rejectSaved, true
	node, err := inner.node(found.Filter, "filter", 1)
	if err == nil && len(inner.problems) > 0 {
		r.problems.Check(path+".value", "the saved filter is no longer valid")
		return nil, nil
	}
	return node, err
}

func (r *resolver) sorts(wanted []Sort) []Order {
	if len(wanted) > mostSorts {
		r.problems.Check("sort", fmt.Sprintf("at most %d sort fields are allowed", mostSorts))
		return nil
	}
	orders := make([]Order, 0, len(wanted))
	for index, sort := range wanted {
		path := fmt.Sprintf("sort.%d.field", index)
		known := r.set.Active(sort.Field)
		switch {
		case known != nil && known.Sortable():
			orders = append(orders, Order{target: targetOf(known), kind: known.Type, descending: sort.Descending, options: optionOrder(known)})
		case known != nil:
			r.problems.Check(path, "cannot be used to sort")
		case sort.Field == "id":
			orders = append(orders, Order{target: target{system: identityField}, kind: field.Text, descending: sort.Descending})
		case r.set.Hides(sort.Field):
			r.problems.Check(path, fields.NotAccessible)
		default:
			r.problems.Check(path, unknownField)
		}
	}
	return orders
}

func optionOrder(known *fields.Resolved) []string {
	if known.Custom() || known.Type != field.Select {
		return nil
	}
	options := slices.DeleteFunc(slices.Clone(known.Options), func(option field.Option) bool { return !option.Active })
	slices.SortStableFunc(options, func(left, right field.Option) int { return cmp.Compare(left.Position, right.Position) })
	values := make([]string, len(options))
	for index, option := range options {
		values[index] = option.Value
	}
	return values
}

func (r *resolver) search(written string) *search {
	term := strings.TrimSpace(written)
	if term == "" {
		return nil
	}
	if utf8.RuneCountInString(term) > longestSearch {
		r.problems.Check("search", fmt.Sprintf("must have at most %d characters", longestSearch))
		return nil
	}
	plan := &search{pattern: "%" + escaping.Replace(term) + "%"}
	for index := range r.set.Fields {
		known := &r.set.Fields[index]
		if !known.Usable() || !known.Searchable && !known.Config.TitleCode || !known.Type.Textual() {
			continue
		}
		if known.System == nil {
			plan.custom = append(plan.custom, known.ID)
		} else if known.System.Computed == "" {
			plan.columns = append(plan.columns, known.System)
		}
	}
	return plan
}

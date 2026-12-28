package settings

import (
	"cmp"
	"context"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

type OptionView struct {
	ID       string  `json:"id"`
	Value    string  `json:"value"`
	Label    string  `json:"label"`
	Color    *string `json:"color"`
	Position int     `json:"position"`
	Active   bool    `json:"is_active"`
}

type View struct {
	Labels     field.Labels     `json:"labels"`
	ID         string           `json:"id"`
	RecordType string           `json:"record_type"`
	Key        string           `json:"key"`
	Label      string           `json:"label"`
	Type       string           `json:"field_type"`
	System     bool             `json:"is_system"`
	Required   bool             `json:"is_required"`
	Unique     bool             `json:"is_unique"`
	Searchable bool             `json:"is_searchable"`
	Personal   bool             `json:"is_personal"`
	Sensitive  bool             `json:"is_sensitive"`
	Module     *string          `json:"module_key"`
	Active     bool             `json:"is_active"`
	Filterable bool             `json:"is_filterable"`
	Sortable   bool             `json:"is_sortable"`
	Position   int              `json:"position"`
	Config     map[string]any   `json:"config"`
	Options    []OptionView     `json:"options"`
	Operators  []query.Operator `json:"operators"`
	UpdatedAt  clock.Moment     `json:"updated_at"`
	Access     fields.Access    `json:"access"`
}

type OperatorView struct {
	Operator query.Operator `json:"operator"`
	Operand  query.Operand  `json:"operand"`
}

type Schema struct {
	RecordType string         `json:"record_type"`
	Fields     []View         `json:"fields"`
	Operators  []OperatorView `json:"operators"`
}

func sortedOptions(options []field.Option) []field.Option {
	return slices.SortedStableFunc(slices.Values(options), func(left, right field.Option) int {
		return cmp.Compare(left.Position, right.Position)
	})
}

func viewOf(registry *record.Registry, known *fields.Resolved) View {
	view := View{
		Labels: known.Labels, ID: known.ID, RecordType: known.RecordType, Key: known.Key, Label: known.Label, Type: known.TypeName(),
		System: known.Definition.System, Required: known.Required, Unique: known.Unique, Searchable: known.Searchable,
		Personal: known.Personal, Sensitive: known.Sensitive, Module: known.Module, Active: known.Active,
		Filterable: known.Filterable(), Sortable: known.Sortable(), Position: known.Position, Config: known.Config.JSON(),
		Options: make([]OptionView, 0, len(known.Options)), Operators: []query.Operator{},
		UpdatedAt: clock.Moment{Time: known.UpdatedAt}, Access: known.Access,
	}
	for _, option := range sortedOptions(known.Options) {
		view.Options = append(view.Options, OptionView(option))
	}
	if view.Filterable {
		view.Operators = query.Operators(registry, known.Definition)
	}
	return view
}

func views(registry *record.Registry, set *fields.Set) []View {
	found := make([]View, len(set.Fields))
	for index := range set.Fields {
		found[index] = viewOf(registry, &set.Fields[index])
	}
	return found
}

func readable(ctx context.Context, kind string) (*record.Registry, *fields.Set, *access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, nil, nil, err
	}
	if !scope.Has(access.SettingsManage) && !scope.Has(entity.Read) {
		return nil, nil, nil, fault.Newf(fault.Forbidden, access.CodePermissionDenied,
			"missing one of the permissions %s, %s", access.SettingsManage, entity.Read)
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	return registry, set, scope, err
}

func list(ctx context.Context, kind string, inactive bool) ([]View, error) {
	registry, set, scope, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	manages := scope.Has(access.SettingsManage)
	set.Fields = slices.DeleteFunc(set.Fields, func(known fields.Resolved) bool {
		return !known.Active && !inactive || known.Access == fields.Hidden && !manages
	})
	return views(registry, set), nil
}

func SchemaOf(ctx context.Context, kind string) (*Schema, error) {
	registry, set, _, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	schema := &Schema{RecordType: set.Entity.Type, Fields: []View{}, Operators: operators}
	for index := range set.Fields {
		known := &set.Fields[index]
		if !known.Usable() {
			continue
		}
		view := viewOf(registry, known)
		view.Options = slices.DeleteFunc(view.Options, func(option OptionView) bool { return !option.Active })
		schema.Fields = append(schema.Fields, view)
	}
	return schema, nil
}

var operators = everyOperator()

func everyOperator() []OperatorView {
	var found []OperatorView
	for _, operator := range query.EveryOperator() {
		found = append(found, OperatorView{operator, operator.Operand()})
	}
	return found
}

type managed struct {
	db       *database.DB
	registry *record.Registry
	set      *fields.Set
}

func manage(ctx context.Context, kind string) (*managed, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return current(ctx, kind)
}

func current(ctx context.Context, kind string) (*managed, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	set, err := fields.Current(ctx, db, entity)
	return &managed{db, registry, set}, err
}

func (m *managed) find(id string) (*fields.Resolved, error) {
	parsed, ok := clock.ParseID(id)
	index := slices.IndexFunc(m.set.Fields, func(known fields.Resolved) bool { return known.ID == parsed })
	if !ok || index < 0 {
		return nil, fault.New(fault.NotFound, "field_not_found", "field was not found")
	}
	return &m.set.Fields[index], nil
}

func (m *managed) editable(id string) (*fields.Resolved, error) {
	known, err := m.find(id)
	if err == nil && known.Module != nil {
		err = fault.Newf(fault.Conflict, "field_managed_by_module",
			"the field %s is managed by the module %s and cannot be changed", known.Key, *known.Module)
	}
	return known, err
}

func (m *managed) refreshed(ctx context.Context, id string) (*View, error) {
	set, err := fields.Current(ctx, m.db, m.set.Entity)
	if err != nil {
		return nil, err
	}
	m.set = set
	known, err := m.find(id)
	if err != nil {
		return nil, err
	}
	view := viewOf(m.registry, known)
	return &view, nil
}

func (m *managed) unchanged(known *fields.Resolved) *View {
	view := viewOf(m.registry, known)
	return &view
}

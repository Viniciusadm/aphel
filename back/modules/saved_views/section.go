package saved_views

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	contract "aphel/contracts/views"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
	"aphel/query"
	"aphel/record"
)

const (
	sectionKey = "views"
	mostViews  = 200
)

type packageView struct {
	_          payload.Strict
	Key        string         `json:"key"`
	RecordType string         `json:"record_type"`
	Name       string         `json:"name"`
	Type       string         `json:"view_type,default"`
	Filter     *query.Filter  `json:"filter,omitempty"`
	Sort       []query.Sort   `json:"sort,default,omitempty"`
	Columns    []string       `json:"columns,default,omitempty"`
	Settings   map[string]any `json:"settings,default,omitempty"`
	Default    bool           `json:"default,default,omitempty"`
}

func (v *packageView) Defaults() { v.Type = string(contract.Table) }

var section = &portable.Section[[]packageView]{Name: sectionKey, Place: 120, Read: exported, Check: checkSection, Steps: steps, Drop: dropFields}

type keyedView struct {
	*View
	configuration.Keyed
}

func keyedByType(ctx context.Context) (map[string][]keyedView, error) {
	known, err := shared(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := keys.Keys(ctx, contract.View)
	if err != nil {
		return nil, err
	}
	grouped := map[string][]keyedView{}
	for start := 0; start < len(known); {
		end := start + 1
		for end < len(known) && known[end].RecordType == known[start].RecordType {
			end++
		}
		names := make([]configuration.Named, 0, end-start)
		for index := start; index < end; index++ {
			names = append(names, configuration.Named{ID: known[index].ID, Name: known[index].Name})
		}
		kind := known[start].RecordType
		for offset, keyed := range configuration.AssignKeys(names, stored) {
			grouped[kind] = append(grouped[kind], keyedView{&known[start+offset], keyed})
		}
		start = end
	}
	return grouped, nil
}

func exported(ctx context.Context) (any, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	grouped, err := keyedByType(ctx)
	if err != nil {
		return nil, err
	}
	written := []packageView{}
	for _, kind := range slices.Sorted(maps.Keys(grouped)) {
		if registry.Find(kind) == nil {
			continue
		}
		for _, view := range grouped[kind] {
			written = append(written, packageView{
				Key: view.Key, RecordType: kind, Name: view.Name, Type: string(view.Type), Filter: view.Filter,
				Sort: view.Sort, Columns: view.Columns, Settings: view.Settings, Default: view.Default,
			})
		}
	}
	return written, nil
}

func checkSection(ctx context.Context, whole *configuration.Package, content []packageView, issues *portable.Issues) error {
	if len(content) > mostViews {
		issues.Add("", "too_many_views", fmt.Sprintf("a package can have at most %d views", mostViews))
	}
	ctx, registry, err := portable.Within(ctx, whole)
	if err != nil {
		return err
	}
	declared, keys, defaults, sets := portable.Fields(whole), map[string]map[string]bool{}, map[string]bool{}, map[string]*fields.Set{}
	for index := range content {
		view, path := &content[index], strconv.Itoa(index)
		entity := registry.Find(view.RecordType)
		if entity == nil {
			issues.Add(path+".record_type", "unknown_record_type", "is not a registered record type")
			continue
		}
		if keys[entity.Type] == nil {
			keys[entity.Type] = map[string]bool{}
			stored, err := fields.Definitions(ctx, entity.Type)
			if err != nil {
				return err
			}
			sets[entity.Type] = portable.ProjectedFields(entity, stored, declared)
		}
		issues.Key(view.Key, path+".key", keys[entity.Type])
		if err := view.check(ctx, sets[entity.Type], path, defaults, issues); err != nil {
			return err
		}
	}
	return nil
}

func (v *packageView) check(ctx context.Context, set *fields.Set, path string, defaults map[string]bool, issues *portable.Issues) error {
	if problem := nameProblem(strings.TrimSpace(v.Name)); problem != "" {
		issues.Add(path+".name", "invalid_name", problem)
	}
	if !slices.Contains(contract.Type("").Choices(), v.Type) {
		issues.Add(path+".view_type", "invalid_view_type", typeProblem)
	}
	written, err := payload.Encode(v.Settings)
	if err != nil {
		return err
	}
	if len(written) > contract.WidestSettings {
		issues.Add(path+".settings", "settings_too_large", fmt.Sprintf("must have at most %d bytes", contract.WidestSettings))
	}
	if v.Default {
		if defaults[v.RecordType] {
			issues.Add(path+".default", "multiple_defaults", "only one view per record type can be the default")
		}
		defaults[v.RecordType] = true
	}
	problems, err := query.CheckAmong(ctx, set, v.Filter, v.Sort)
	if err != nil {
		return err
	}
	for _, problem := range problems {
		issues.Add(path+"."+problem.Field, "invalid_view", problem.Message)
	}
	if len(v.Columns) > mostColumns {
		issues.Add(path+".columns", "too_many_columns", fmt.Sprintf("at most %d columns are allowed", mostColumns))
	}
	for index, column := range v.Columns {
		at := path + ".columns." + strconv.Itoa(index)
		if set.Active(column) == nil {
			issues.Add(at, "unknown_field", columnUnknown)
		} else if slices.Contains(v.Columns[:index], column) {
			issues.Add(at, "duplicated_column", columnRepeated)
		}
	}
	return nil
}

func (v *View) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: v.Name}, {Name: "view_type", Value: v.Type}, {Name: "filter", Value: v.Filter}, {Name: "sort", Value: v.Sort},
		{Name: "columns", Value: v.Columns}, {Name: "settings", Value: v.Settings}, {Name: "default", Value: v.Default},
	}
}

func (v *packageView) onto(view *View) {
	view.Name, view.Type = strings.TrimSpace(v.Name), contract.Type(v.Type)
	if !slices.Contains(view.Type.Choices(), v.Type) {
		view.Type = contract.Table
	}
	view.Filter, view.Default = v.Filter, v.Default
	view.Sort, view.Columns, view.Settings = append([]query.Sort{}, v.Sort...), append([]string{}, v.Columns...), v.Settings
	if view.Settings == nil {
		view.Settings = map[string]any{}
	}
}

func steps(ctx context.Context, whole *configuration.Package, content []packageView, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	ctx, registry, err := portable.Within(ctx, whole)
	if err != nil {
		return nil, err
	}
	grouped, err := keyedByType(ctx)
	if err != nil {
		return nil, err
	}
	positions, err := nextPositions(ctx, "")
	if err != nil {
		return nil, err
	}
	planned := make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		entity, err := registry.Require(entry.RecordType)
		if err != nil {
			return nil, err
		}
		planned[index] = entry.step(entity, grouped[entity.Type], scope, at)
		if view := planned[index].Subject.(*View); planned[index].Item.Action == configuration.Create || view.CreatedAt.IsZero() {
			view.Position = positions[entity.Type]
			positions[entity.Type]++
		}
	}
	return planned, nil
}

func (v *packageView) step(entity *record.Entity, known []keyedView, scope *access.Scope, at time.Time) portable.Step {
	item := configuration.NewItem(sectionKey, "view", v.RecordType+"."+v.Key, strings.TrimSpace(v.Name))
	place := slices.IndexFunc(known, func(view keyedView) bool { return view.Key == v.Key })
	view, write := &View{ID: clock.NewID(), RecordType: entity.Type, OwnerID: &scope.UserID, Visibility: contract.Organization}, views.Insert
	if place >= 0 {
		copied := *known[place].View
		view, write = &copied, views.Update
		v.onto(view)
		item = item.Compared(configuration.Diff(known[place].snapshot(), view.snapshot()))
	} else {
		v.onto(view)
		item = item.Created(view.snapshot().New())
	}
	conflicts := item.Action != configuration.Unchanged && view.Filter != nil && tied(view.Filter)
	if conflicts {
		item = item.Conflicting(item.Changes, "non_portable_reference",
			"the filter references users, teams, records, tags, stages or segments by id, which do not exist in another organization; applying keeps the view without those conditions", true)
	}
	return portable.Step{
		Item: item, Reference: contract.View, Named: &portable.Naming{Resolved: v.Key, Stored: v.Key}, ID: view.ID, Subject: view,
		Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			if conflicts {
				view.Filter = untied(view.Filter)
			}
			views.Touch(view, at, place < 0)
			if err := write(ctx, tx, view); err != nil {
				return err
			}
			return onlyDefault(ctx, tx, view)
		},
	}
}

func tied(filter *query.Filter) bool {
	switch {
	case filter.Op != "":
		return slices.ContainsFunc(filter.Conditions, func(inner query.Filter) bool { return tied(&inner) })
	case filter.Inner != nil:
		return tied(filter.Inner)
	}
	return filter.Operator == query.InSavedFilter || identifies(filter.Value)
}

func identifies(value any) bool {
	switch written := value.(type) {
	case string:
		text := strings.TrimSpace(written)
		_, valid := clock.ParseID(text)
		return valid && len(text) == 36
	case []any:
		return slices.ContainsFunc(written, identifies)
	}
	return false
}

func untied(filter *query.Filter) *query.Filter {
	kept := *filter
	switch {
	case filter.Op != "":
		kept.Conditions = []query.Filter{}
		for index := range filter.Conditions {
			if inner := untied(&filter.Conditions[index]); inner != nil {
				kept.Conditions = append(kept.Conditions, *inner)
			}
		}
		if len(filter.Conditions) > 0 && len(kept.Conditions) == 0 {
			return nil
		}
	case filter.Inner != nil:
		if kept.Inner = untied(filter.Inner); kept.Inner == nil {
			return nil
		}
	case tied(filter):
		return nil
	}
	return &kept
}

func dropFields(_ context.Context, content []packageView, unavailable configuration.UnavailableFields) (any, []string) {
	var removed []string
	kept := slices.DeleteFunc(content, func(view packageView) bool {
		if view.Filter == nil {
			return false
		}
		plain, err := portable.Plain(view.Filter)
		key := unavailable.ReferencedIn(view.RecordType, plain)
		if err != nil || key == "" {
			return false
		}
		removed = append(removed, configuration.FieldReference(view.RecordType, key))
		return true
	})
	for index := range kept {
		view := &kept[index]
		gone := func(key string) bool {
			missing := unavailable.Holds(view.RecordType, key)
			if missing {
				removed = append(removed, configuration.FieldReference(view.RecordType, key))
			}
			return missing
		}
		view.Columns = slices.DeleteFunc(view.Columns, gone)
		view.Sort = slices.DeleteFunc(view.Sort, func(sort query.Sort) bool { return gone(sort.Field) })
	}
	return kept, removed
}

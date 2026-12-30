package fields

import (
	"context"
	"maps"
	"reflect"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/record"
)

const invalidValues = "invalid custom field values"

type Rules func(ctx context.Context, set *Set, values record.Values, mode record.Mode) (fault.Problems, error)

type pendingWrite struct {
	field *field.Definition
	value any
	old   any
}

func CustomPath(key string) string { return CustomPrefix + "." + key }

type Input struct {
	Entity  *record.Entity
	Record  change.Ref
	Mode    record.Mode
	Values  record.Values
	Current record.Values
	System  record.Values
}

type writer struct {
	*Input
	set      *Set
	problems fault.Problems
	refusals attempts
	writes   []pendingWrite
}

func Prepare(ctx context.Context, tx *database.Tx, input *Input) (*Prepared, error) {
	set, err := Visible(ctx, input.Entity)
	if err != nil {
		return nil, err
	}
	w := &writer{Input: input, set: set}
	for _, key := range slices.Sorted(maps.Keys(input.Values)) {
		w.accept(key, input.Values[key])
	}
	if err := w.refusals.failure(); err != nil {
		return nil, err
	}
	if input.Mode == record.Creating {
		w.fillDefaults()
	}
	w.dropCleared()
	if err := w.check(ctx, tx); err != nil {
		return nil, err
	}
	SortProblems(w.problems)
	return &Prepared{input: input, writes: w.writes, Problems: w.problems}, nil
}

func (w *writer) accept(key string, value any) {
	path := CustomPath(key)
	known := w.set.Find(key)
	switch {
	case known == nil:
		w.problems.Check(path, "is not a known field")
		return
	case known.System != nil:
		w.problems.Check(path, "is a system field")
		return
	case !known.Definition.Active:
		w.problems.Check(path, "is inactive")
		return
	case known.Access == Hidden:
		w.refusals.refuse(Hidden, path)
		return
	}
	old := w.Current[key]
	updating := w.Mode == record.Updating
	if updating && reflect.DeepEqual(value, old) {
		return
	}
	parsed, err := known.Parse(value)
	switch {
	case err != nil && known.Access == ReadOnly:
		w.refusals.refuse(ReadOnly, path)
	case err != nil:
		w.problems.Check(path, err.Error())
	case updating && reflect.DeepEqual(known.JSON(parsed), old):
	case known.Access == ReadOnly:
		if updating || parsed != nil {
			w.refusals.refuse(ReadOnly, path)
		}
	default:
		w.writes = append(w.writes, pendingWrite{known.Definition, parsed, old})
	}
}

func (w *writer) fillDefaults() {
	for index := range w.set.Fields {
		known := &w.set.Fields[index]
		if _, given := w.Values[known.Key]; given || !known.Custom() || !known.Definition.Active || known.IsFormula() {
			continue
		}
		if known.Config.Default == nil {
			if known.Required {
				w.problems.Check(CustomPath(known.Key), field.Required)
			}
			continue
		}
		parsed, err := known.Parse(known.Config.Default)
		if err != nil {
			w.problems.Check(CustomPath(known.Key), err.Error())
			continue
		}
		w.writes = append(w.writes, pendingWrite{field: known.Definition, value: parsed})
	}
}

func (w *writer) dropCleared() {
	w.writes = slices.DeleteFunc(w.writes, func(write pendingWrite) bool {
		if write.value != nil {
			return false
		}
		if write.field.Required {
			w.problems.Check(CustomPath(write.field.Key), field.Required)
			return true
		}
		return w.Mode == record.Creating
	})
}

func (w *writer) check(ctx context.Context, tx *database.Tx) error {
	if err := w.checkReferences(ctx, tx); err != nil {
		return err
	}
	for index := range w.writes {
		write := &w.writes[index]
		if !write.field.Unique || write.value == nil {
			continue
		}
		used, err := taken(ctx, tx, w.Entity, w.Record, write)
		if err != nil {
			return err
		}
		if used {
			w.problems.Check(CustomPath(write.field.Key), field.NotUnique)
		}
	}
	rules, err := module.Extensions[Rules](ctx)
	if err != nil {
		return err
	}
	merged := w.merged()
	for _, rule := range rules {
		problems, err := rule(ctx, w.set, merged, w.Mode)
		if err != nil {
			return err
		}
		w.problems = append(w.problems, problems...)
	}
	return nil
}

func (w *writer) merged() record.Values {
	merged := maps.Clone(w.System)
	if merged == nil {
		merged = record.Values{}
	}
	for index := range w.set.Fields {
		if known := &w.set.Fields[index]; known.Custom() && known.Definition.Active {
			merged[known.Key] = w.Current[known.Key]
		}
	}
	for index := range w.writes {
		merged[w.writes[index].field.Key] = w.writes[index].field.JSON(w.writes[index].value)
	}
	return merged
}

func (w *writer) checkReferences(ctx context.Context, tx *database.Tx) error {
	wanted := map[string][]*pendingWrite{}
	for index := range w.writes {
		write := &w.writes[index]
		if _, single := write.value.(string); single && write.field.Type.Among(field.User, field.Team, field.Record, field.File, field.Image) {
			target := targetOf(write.field)
			wanted[target] = append(wanted[target], write)
		}
	}
	for _, target := range slices.Sorted(maps.Keys(wanted)) {
		ids := make([]string, len(wanted[target]))
		for index, write := range wanted[target] {
			ids[index] = write.value.(string)
		}
		found, err := Existing(ctx, tx, target, ids)
		if err != nil {
			return err
		}
		for index, write := range wanted[target] {
			if !slices.Contains(found, ids[index]) {
				w.problems.Check(CustomPath(write.field.Key), field.ReferenceNotFound)
			}
		}
	}
	return nil
}

func targetOf(known *field.Definition) string {
	if known.Type.Among(field.User, field.Team) {
		return string(known.Type)
	}
	return known.Config.Target
}

func Existing(ctx context.Context, q database.Querier, target string, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	people := map[string]string{string(field.User): "users", string(field.Team): "teams"}
	if table := people[target]; table != "" {
		return database.Select(ctx, q, database.Value[string], database.NewStatement("SELECT id FROM "+table+" WHERE id IN ").AddList(ids))
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(target)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(entity.Read)
	if err != nil {
		return nil, err
	}
	query := database.NewStatement("SELECT r.id FROM " + database.Quote(entity.Table) + " r WHERE r.id IN ").AddList(ids).Add(" AND ")
	entity.Live(query, scope, visible, "r")
	return database.Select(ctx, q, database.Value[string], query)
}

type Prepared struct {
	input    *Input
	writes   []pendingWrite
	Problems fault.Problems
}

func (p *Prepared) Empty() bool { return len(p.writes) == 0 }

func (p *Prepared) Tolerate() {
	refused := map[string]bool{}
	for _, problem := range p.Problems {
		refused[problem.Field] = true
	}
	p.writes = slices.DeleteFunc(p.writes, func(write pendingWrite) bool { return refused[CustomPath(write.field.Key)] })
	p.Problems = nil
}

func (p *Prepared) Failure() error { return p.Problems.Failure(invalidValues) }

func (p *Prepared) Changes() []change.Field {
	changes := make([]change.Field, 0, len(p.writes))
	for index := range p.writes {
		write := &p.writes[index]
		path := CustomPath(write.field.Key)
		if write.field.Sensitive {
			changes = append(changes, change.Redacted(path))
			continue
		}
		changes = append(changes, change.Field{Field: path, Old: write.old, New: write.field.JSON(write.value)})
	}
	return changes
}

func (p *Prepared) Store(ctx context.Context, tx *database.Tx) error {
	if p.Empty() {
		return nil
	}
	if err := saveValues(ctx, tx, p.input.Record, p.writes); err != nil {
		return err
	}
	for index := range p.writes {
		write := &p.writes[index]
		if !write.field.Unique {
			continue
		}
		settle := func() error { return reserve(ctx, tx, p.input.Entity, p.input.Record, write.field) }
		if write.value == nil {
			settle = func() error { return releaseUnique(ctx, tx, p.input.Record, write.field.ID) }
		}
		if err := settle(); err != nil {
			return err
		}
	}
	return nil
}

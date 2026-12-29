package config_packages

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/formulas"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/fields/settings"
	"aphel/jobs"
	"aphel/module"
	"aphel/portable"
	"aphel/record"
	"aphel/tenant"
)

const (
	fieldItem              = "field"
	codeFieldTypeMismatch  = "field_type_mismatch"
	codeFieldRepeatsValues = "field_duplicate_values"
)

var fieldsSection = &portable.Section[[]portable.Field]{
	Name: portable.FieldsSection, Place: 20, Read: readFields, Check: checkFields, Steps: fieldSteps, Finish: finishFields,
}

var fieldFragments = &configuration.FragmentLayout{
	Section: portable.FieldsSection, Collections: []configuration.FragmentCollection{{Kind: fieldItem, Fields: []string{"record_type", "key"}}},
}

type fieldCatalog map[string][]field.Definition

func (c fieldCatalog) load(ctx context.Context, kind string) ([]field.Definition, error) {
	if known, loaded := c[kind]; loaded {
		return known, nil
	}
	if fields.Founded(ctx, kind) {
		return nil, nil
	}
	found, err := fields.Definitions(ctx, kind)
	c[kind] = found
	return found, err
}

func withKey(definitions []field.Definition, key string) *field.Definition {
	place := slices.IndexFunc(definitions, func(known field.Definition) bool { return known.Key == key })
	if place < 0 {
		return nil
	}
	return &definitions[place]
}

func readFields(ctx context.Context) (any, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	custom, err := fields.CustomDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	written := []portable.Field{}
	for _, entity := range registry.All() {
		own := slices.DeleteFunc(custom[entity.Type], func(known field.Definition) bool { return !known.Active })
		slices.SortStableFunc(own, func(left, right field.Definition) int {
			return cmp.Or(cmp.Compare(left.Position, right.Position), cmp.Compare(left.ID, right.ID))
		})
		for index := range own {
			written = append(written, portable.FieldOf(&own[index]))
		}
	}
	return written, nil
}

type fieldChecker struct {
	registry *record.Registry
	stored   fieldCatalog
	seen     map[[2]string]bool
	created  map[string]int
	sound    []formulas.Projected
	issues   *portable.Issues
}

func checkFields(ctx context.Context, whole *configuration.Package, declared []portable.Field, issues *portable.Issues) error {
	ctx, registry, err := portable.Within(ctx, whole)
	if err != nil {
		return err
	}
	checker := &fieldChecker{registry, fieldCatalog{}, map[[2]string]bool{}, map[string]int{}, nil, issues}
	for index := range declared {
		if err := checker.check(ctx, index, &declared[index]); err != nil {
			return err
		}
	}
	if len(*issues) == 0 {
		if err := checker.formulas(ctx); err != nil {
			return err
		}
	}
	checker.limits()
	return nil
}

func (c *fieldChecker) check(ctx context.Context, index int, written *portable.Field) error {
	path := strconv.Itoa(index)
	entity := c.registry.Find(written.RecordType)
	if entity == nil {
		c.issues.Add(path+".record_type", "unknown_record_type", "is not a registered record type")
		return nil
	}
	stored, err := c.stored.load(ctx, written.RecordType)
	if err != nil {
		return err
	}
	place := [2]string{written.RecordType, written.Key}
	if c.seen[place] {
		c.issues.Add(path+".key", configuration.CodeDuplicatedKey, "is declared more than once for this record type")
	}
	c.seen[place] = true
	if entity.Field(written.Key) != nil {
		c.issues.Add(path+".key", "reserved_key", "is reserved by a system field")
		return nil
	}
	id := clock.NewID()
	current := withKey(stored, written.Key)
	if current != nil {
		id = current.ID
	} else {
		c.created[written.RecordType]++
	}
	definition, issues := written.Definition(id, 0)
	if len(issues) > 0 {
		*c.issues = append(*c.issues, configuration.Under(path, issues)...)
		return nil
	}
	c.sound = append(c.sound, formulas.Projected{Index: index, Field: definition})
	for _, problem := range settings.Problems(c.registry, definition) {
		c.issues.Add(path+"."+packageProperty(problem.Field), "invalid_field", problem.Message)
	}
	return nil
}

func packageProperty(property string) string {
	switch property {
	case "is_unique", "is_searchable", "is_required":
		return property[len("is_"):]
	}
	return property
}

func (c *fieldChecker) formulas(ctx context.Context) error {
	if !slices.ContainsFunc(c.sound, func(known formulas.Projected) bool { return known.Field.IsFormula() }) {
		return nil
	}
	planner, err := formulas.PlannerOf(ctx)
	if err != nil {
		return err
	}
	found, err := planner.Issues(ctx, c.sound)
	for _, issue := range found {
		c.issues.Add(fmt.Sprintf("%d.config.%s", issue.Index, issue.Property), issue.Code, issue.Message)
	}
	return err
}

func (c *fieldChecker) limits() {
	for _, kind := range sorted(c.created) {
		custom := c.created[kind]
		for index := range c.stored[kind] {
			if !c.stored[kind][index].System {
				custom++
			}
		}
		if custom > settings.MostCustom {
			c.issues.Add("", "too_many_fields", fmt.Sprintf("%s would have more than %d custom fields", kind, settings.MostCustom))
		}
	}
}

func fieldSnapshot(known *field.Definition) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "label", Value: known.Label}, {Name: "type", Value: string(known.Type)}, {Name: "required", Value: known.Required},
		{Name: "unique", Value: known.Unique}, {Name: "searchable", Value: known.Searchable}, {Name: "active", Value: known.Active},
		{Name: "config", Value: known.Config.JSON()},
	}
}

func optionSnapshot(option *field.Option) any {
	var color any
	if option.Color != nil {
		color = *option.Color
	}
	return map[string]any{"label": option.Label, "color": color, "active": option.Active}
}

func fieldSteps(ctx context.Context, whole *configuration.Package, declared []portable.Field, _ time.Time) ([]portable.Step, error) {
	registry, err := portable.Registry(ctx, whole)
	if err != nil {
		return nil, err
	}
	stored, positions := fieldCatalog{}, map[string]int{}
	steps := make([]portable.Step, len(declared))
	for index := range declared {
		written := &declared[index]
		entity, err := registry.Require(written.RecordType)
		if err != nil {
			return nil, err
		}
		known, err := stored.load(ctx, written.RecordType)
		if err != nil {
			return nil, err
		}
		if _, counted := positions[written.RecordType]; !counted {
			positions[written.RecordType] = -1
			for place := range known {
				positions[written.RecordType] = max(positions[written.RecordType], known[place].Position)
			}
		}
		proposed, issues := written.Definition(clock.NewID(), positions[written.RecordType]+1)
		if len(issues) > 0 {
			return nil, invalid("invalid field " + written.Key)
		}
		item := configuration.NewItem(portable.FieldsSection, fieldItem, written.RecordType+"."+written.Key, written.Label)
		if current := withKey(known, written.Key); current != nil {
			if steps[index], err = revisedField(ctx, entity, item, current, proposed); err != nil {
				return nil, err
			}
			continue
		}
		positions[written.RecordType]++
		steps[index] = newField(item, proposed)
	}
	return steps, nil
}

func newField(item configuration.Item, proposed *field.Definition) portable.Step {
	changes := fieldSnapshot(proposed).New()
	for index := range proposed.Options {
		changes = append(changes, configuration.Change{Property: "options." + proposed.Options[index].Value, Proposed: optionSnapshot(&proposed.Options[index])})
	}
	return portable.Step{Item: item.Created(changes), Subject: proposed, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return settings.Insert(ctx, tx, proposed)
	}}
}

func finishFields(ctx context.Context, tx *database.Tx, written []portable.Step) error {
	fields.Changing(tx)
	affected := map[string]bool{}
	for _, step := range written {
		if known := step.Subject.(*field.Definition); known.IsFormula() {
			affected[known.RecordType] = true
		}
	}
	if len(affected) == 0 {
		return nil
	}
	planner, err := formulas.PlannerOf(ctx)
	if err != nil {
		return err
	}
	for _, kind := range sorted(affected) {
		if _, err := jobs.Enqueue(ctx, tx, planner.Recalculation(kind)); err != nil {
			return err
		}
	}
	return nil
}

type fieldRevision struct {
	entity  *record.Entity
	updated field.Definition
	added   []field.Option
	changed []field.Option
}

func revisedField(ctx context.Context, entity *record.Entity, item configuration.Item, current, proposed *field.Definition) (portable.Step, error) {
	revision := &fieldRevision{entity: entity, updated: *current}
	updated := &revision.updated
	updated.Label, updated.Type, updated.Required, updated.Unique = proposed.Label, proposed.Type, proposed.Required, proposed.Unique
	updated.Searchable, updated.Active, updated.Config = proposed.Searchable, true, proposed.Config
	changes := append(configuration.Diff(fieldSnapshot(current), fieldSnapshot(updated)), revision.options(current, proposed)...)
	step := portable.Step{Item: item.Compared(changes), Subject: updated, Write: revision.write}
	if current.Type != proposed.Type {
		step.Item = item.Conflicting(changes, codeFieldTypeMismatch,
			fmt.Sprintf("the organization already has this field as %s and the package defines it as %s", current.Type, proposed.Type), current.Type.Becomes(proposed.Type))
		return step, nil
	}
	if updated.Unique && !current.Unique {
		db, err := tenant.DB(ctx)
		if err != nil {
			return step, err
		}
		repeated, err := fields.Duplicates(ctx, db, entity, updated)
		if err != nil {
			return step, err
		}
		if repeated {
			step.Item = item.Conflicting(changes, codeFieldRepeatsValues, "existing records share values of this field, so it cannot become unique", false)
		}
	}
	return step, nil
}

func (r *fieldRevision) options(current, proposed *field.Definition) (changes []configuration.Change) {
	next := -1
	for _, option := range current.Options {
		next = max(next, option.Position)
	}
	for _, option := range proposed.Options {
		change := configuration.Change{Property: "options." + option.Value}
		known := current.OptionWith(option.Value)
		if known == nil {
			next++
			option.Position = next
			change.Proposed = optionSnapshot(&option)
			r.added = append(r.added, option)
			changes = append(changes, change)
			continue
		}
		renewed := *known
		renewed.Label, renewed.Color, renewed.Active = option.Label, option.Color, true
		if known.Active && known.Label == option.Label && sameText(known.Color, option.Color) {
			continue
		}
		change.Current, change.Proposed = optionSnapshot(known), optionSnapshot(&renewed)
		r.changed = append(r.changed, renewed)
		changes = append(changes, change)
	}
	return changes
}

func (r *fieldRevision) write(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
	if err := settings.UpdateField(ctx, tx, &r.updated); err != nil {
		return err
	}
	if r.updated.Type.Unique() {
		if err := fields.RebuildUnique(ctx, tx, r.entity, &r.updated); err != nil {
			return err
		}
	}
	if err := settings.InsertOptions(ctx, tx, r.updated.ID, r.added); err != nil {
		return err
	}
	for index := range r.changed {
		if err := settings.UpdateOption(ctx, tx, r.updated.ID, &r.changed[index]); err != nil {
			return err
		}
	}
	return nil
}

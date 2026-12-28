package record_layouts

import (
	"context"
	"strconv"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
	"aphel/record"
)

const sectionKey = "layouts"

type packageLayout struct {
	_          payload.Strict
	RecordType string     `json:"record_type"`
	Context    Context    `json:"context"`
	FormLayout FormLayout `json:"layout"`
}

var section = &portable.Section[[]packageLayout]{Name: sectionKey, Place: 110, Read: exported, Check: checkSection, Steps: steps, Drop: dropFields}

func exported(ctx context.Context) (any, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	known, err := every(ctx)
	if err != nil {
		return nil, err
	}
	written := []packageLayout{}
	for index := range known {
		if registry.Find(known[index].RecordType) != nil {
			known[index].FormLayout.normalized()
			written = append(written, packageLayout{RecordType: known[index].RecordType, Context: known[index].Context, FormLayout: known[index].FormLayout})
		}
	}
	return written, nil
}

func projections(ctx context.Context, whole *configuration.Package) func(*record.Entity) (*fields.Set, error) {
	declared, sets := portable.Fields(whole), map[string]*fields.Set{}
	return func(entity *record.Entity) (*fields.Set, error) {
		if known := sets[entity.Type]; known != nil {
			return known, nil
		}
		existing, err := fields.Definitions(ctx, entity.Type)
		if err != nil {
			return nil, err
		}
		sets[entity.Type] = portable.ProjectedFields(entity, existing, declared)
		return sets[entity.Type], nil
	}
}

func checkSection(ctx context.Context, whole *configuration.Package, content []packageLayout, issues *portable.Issues) error {
	ctx, registry, err := portable.Within(ctx, whole)
	if err != nil {
		return err
	}
	projected, seen := projections(ctx, whole), map[[2]string]bool{}
	for index := range content {
		entry, path := &content[index], strconv.Itoa(index)
		entity := registry.Find(entry.RecordType)
		if entity == nil {
			issues.Add(path+".record_type", "unknown_record_type", "is not a registered record type")
			continue
		}
		place := [2]string{entry.RecordType, string(entry.Context)}
		if seen[place] {
			issues.Add(path+".context", "duplicated_layout", "is declared more than once for this record type")
		}
		seen[place] = true
		set, err := projected(entity)
		if err != nil {
			return err
		}
		problems, err := entry.FormLayout.check(ctx, set, entry.Context)
		if err != nil {
			return err
		}
		for _, problem := range problems {
			issues.Add(path+"."+problem.Field, "invalid_layout", problem.Message)
		}
	}
	return nil
}

func steps(ctx context.Context, whole *configuration.Package, content []packageLayout, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	ctx, registry, err := portable.Within(ctx, whole)
	if err != nil {
		return nil, err
	}
	known, err := every(ctx)
	if err != nil {
		return nil, err
	}
	current := make(map[[2]string]*Stored, len(known))
	for index := range known {
		known[index].FormLayout.normalized()
		current[[2]string{known[index].RecordType, string(known[index].Context)}] = &known[index]
	}
	projected, planned := projections(ctx, whole), make([]portable.Step, len(content))
	for index := range content {
		entry := &content[index]
		entity, err := registry.Require(entry.RecordType)
		if err != nil {
			return nil, err
		}
		entry.FormLayout.normalized()
		if entry.Context == creating {
			set, err := projected(entity)
			if err != nil {
				return nil, err
			}
			entry.FormLayout.complete(set)
		}
		planned[index] = entry.step(entity, current[[2]string{entity.Type, string(entry.Context)}], scope, at)
	}
	return planned, nil
}

func (l *packageLayout) step(entity *record.Entity, current *Stored, scope *access.Scope, at time.Time) portable.Step {
	item := configuration.NewItem(sectionKey, "layout", l.RecordType+"."+string(l.Context), l.RecordType+" · "+string(l.Context))
	next, write := &Stored{ID: clock.NewID(), RecordType: entity.Type, Context: l.Context}, layouts.Insert
	proposed := configuration.Snapshot{{Name: "layout", Value: l.FormLayout}}
	if current == nil {
		item = item.Created(proposed.New())
	} else {
		*next, write = *current, layouts.Update
		item = item.Compared(configuration.Diff(configuration.Snapshot{{Name: "layout", Value: current.FormLayout}}, proposed))
	}
	next.FormLayout, next.UpdatedBy = l.FormLayout, &scope.UserID
	return portable.Step{Item: item, ID: next.ID, Subject: next, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		layouts.Touch(next, at, current == nil)
		return write(ctx, tx, next)
	}}
}

func dropFields(_ context.Context, content []packageLayout, unavailable configuration.UnavailableFields) (any, []string) {
	var removed []string
	for index := range content {
		entry := &content[index]
		for column := range entry.FormLayout.columns() {
			kept := []Field{}
			for _, field := range column.Fields {
				if unavailable.Holds(entry.RecordType, field.Key) {
					removed = append(removed, configuration.FieldReference(entry.RecordType, field.Key))
				} else {
					kept = append(kept, field)
				}
			}
			for place := range kept {
				if kept[place].Required == nil {
					continue
				}
				plain, err := portable.Plain(kept[place].Required)
				if key := unavailable.ReferencedIn(entry.RecordType, plain); err == nil && key != "" {
					removed = append(removed, configuration.FieldReference(entry.RecordType, key))
					kept[place].Required = nil
				}
			}
			column.Fields = kept
		}
	}
	return content, removed
}

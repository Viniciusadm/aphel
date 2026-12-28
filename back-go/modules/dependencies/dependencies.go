package dependencies

import (
	"context"
	"maps"
	"slices"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/dependencies"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/records"
	"aphel/tenant"
)

const (
	mostDependencies = 50
	longestWalk      = 2000

	codeNotFound  = "dependency_not_found"
	codeCycle     = "dependency_cycle"
	codeNotStaged = "dependency_not_staged"
	codeTooMany   = "too_many_dependencies"
)

func requireStaged(ctx context.Context, subjects ...change.Ref) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	for _, subject := range subjects {
		entity := registry.Find(subject.Type)
		if entity != nil {
			if _, staged := workflow.MappingOf(entity); staged {
				continue
			}
		}
		return fault.Newf(fault.Validation, codeNotStaged, "%s has no stages, so it cannot take part in a dependency", subject.Type)
	}
	return nil
}

func reaches(from, wanted change.Ref, next func([]change.Ref) (map[change.Ref][]change.Ref, error)) (bool, error) {
	seen := map[change.Ref]bool{from: true}
	for frontier := []change.Ref{from}; len(frontier) > 0 && len(seen) < longestWalk; {
		targets, err := next(frontier)
		if err != nil {
			return false, err
		}
		frontier = nil
		for _, found := range targets {
			for _, target := range found {
				if target == wanted {
					return true, nil
				}
				if !seen[target] {
					seen[target] = true
					frontier = append(frontier, target)
				}
			}
		}
	}
	return false, nil
}

func (d *dependency) announce(ctx context.Context, tx *database.Tx, event string) error {
	of, target := d.record(), reference(d.target())
	changed := change.Field{Field: "depends_on", New: target}
	if event == dependencies.Removed {
		changed = change.Field{Field: "depends_on", Old: target}
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &of, Type: event, Payload: map[string]any{"dependency_id": d.ID, "depends_on": target}, Changes: []change.Field{changed},
	})
}

func reference(of change.Ref) map[string]string {
	return map[string]string{"record_type": of.Type, "record_id": of.ID}
}

type writer struct{}

var _ dependencies.Writer = writer{}

func (writer) Add(ctx context.Context, tx *database.Tx, of, target change.Ref) error {
	if err := requireStaged(ctx, of, target); err != nil {
		return err
	}
	if of == target {
		return fault.New(fault.Validation, codeCycle, "a record cannot depend on itself")
	}
	total, err := countOf(ctx, tx, of)
	if err != nil {
		return err
	}
	if total >= mostDependencies {
		return fault.Newf(fault.Validation, codeTooMany, "a record can depend on at most %d records", mostDependencies)
	}
	cycle, err := reaches(target, of, func(from []change.Ref) (map[change.Ref][]change.Ref, error) { return edges(ctx, tx, from) })
	if err != nil {
		return err
	}
	if cycle {
		return fault.New(fault.Validation, codeCycle, "the other record already depends on this one, directly or through other records")
	}
	row := &dependency{
		ID: clock.NewID(), RecordType: of.Type, RecordID: of.ID, TargetType: target.Type, TargetID: target.ID,
		CreatedBy: records.Creator(ctx), CreatedAt: clock.Moment{Time: clock.Now()},
	}
	added, err := insert(ctx, tx, row)
	if err != nil || !added {
		return err
	}
	return row.announce(ctx, tx, dependencies.Added)
}

func (writer) DependsOn(ctx context.Context, of change.Ref) ([]change.Ref, error) {
	found, err := targetsOf(ctx, of)
	return ends(found, (*dependency).target), err
}

func (writer) Dependents(ctx context.Context, of change.Ref) ([]change.Ref, error) {
	found, err := dependentsOf(ctx, of)
	return ends(found, (*dependency).record), err
}

func ends(found []dependency, end func(*dependency) change.Ref) []change.Ref {
	others := make([]change.Ref, len(found))
	for index := range found {
		others[index] = end(&found[index])
	}
	return others
}

func add(ctx context.Context, of, target change.Ref) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return writer{}.Add(ctx, tx, of, target) })
}

func drop(ctx context.Context, written string) error {
	missing := fault.New(fault.NotFound, codeNotFound, "dependency not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	row, err := find(ctx, id)
	if err != nil {
		return err
	}
	if row == nil {
		return missing
	}
	if _, err := records.Accessible(ctx, row.RecordType, row.RecordID, records.Updating); err != nil {
		return missing
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		removed, err := remove(ctx, tx, id)
		if err != nil || !removed {
			return err
		}
		return row.announce(ctx, tx, dependencies.Removed)
	})
}

func stagesOf(ctx context.Context, subjects []change.Ref) (map[change.Ref]*workflow.PipelineStage, error) {
	stages := map[change.Ref]*workflow.PipelineStage{}
	if len(subjects) == 0 {
		return stages, nil
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]*workflow.PipelineStage{}
	for _, subject := range subjects {
		if _, read := stages[subject]; read {
			continue
		}
		location, err := workflow.LocationOf(ctx, subject.Type, subject.ID)
		if err != nil {
			return nil, err
		}
		if location == nil {
			stages[subject] = nil
			continue
		}
		stage, read := known[location.StageID]
		if !read {
			if stage, err = catalog.Stage(ctx, location.StageID); err != nil {
				return nil, err
			}
			known[location.StageID] = stage
		}
		stages[subject] = stage
	}
	return stages, nil
}

func isOpen(stage *workflow.PipelineStage) bool { return stage != nil && stage.Kind == workflow.Open }

func openAmong(stages map[change.Ref]*workflow.PipelineStage, subjects []change.Ref) (open int) {
	for _, subject := range subjects {
		if isOpen(stages[subject]) {
			open++
		}
	}
	return open
}

type linked struct {
	*dependency
	other change.Ref
	label *records.Label
	stage *workflow.PipelineStage
}

type overview struct {
	of         change.Ref
	dependsOn  []linked
	dependents []linked
}

func overviewOf(ctx context.Context, of change.Ref) (*overview, error) {
	targets, err := targetsOf(ctx, of)
	if err != nil {
		return nil, err
	}
	dependents, err := dependentsOf(ctx, of)
	if err != nil {
		return nil, err
	}
	forward, backward := ends(targets, (*dependency).target), ends(dependents, (*dependency).record)
	others := slices.Concat(forward, backward)
	stages, err := stagesOf(ctx, others)
	if err != nil {
		return nil, err
	}
	labels, err := records.LabelsOf(ctx, others)
	if err != nil {
		return nil, err
	}
	link := func(rows []dependency, others []change.Ref) []linked {
		found := make([]linked, len(rows))
		for index, other := range others {
			found[index] = linked{dependency: &rows[index], other: other, stage: stages[other]}
			if label, visible := labels[other]; visible {
				found[index].label = &label
			}
		}
		return found
	}
	return &overview{of, link(targets, forward), link(dependents, backward)}, nil
}

func (o *overview) open() (open int) {
	for _, one := range o.dependsOn {
		if isOpen(one.stage) {
			open++
		}
	}
	return open
}

func remaining(ctx context.Context, dependents []dependency, done change.Ref) (map[change.Ref]int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	targets, err := edges(ctx, db, ends(dependents, (*dependency).record))
	if err != nil {
		return nil, err
	}
	for of := range targets {
		targets[of] = slices.DeleteFunc(targets[of], func(target change.Ref) bool { return target == done })
	}
	stages, err := stagesOf(ctx, slices.Concat(slices.Collect(maps.Values(targets))...))
	if err != nil {
		return nil, err
	}
	open := make(map[change.Ref]int, len(targets))
	for of, others := range targets {
		open[of] = openAmong(stages, others)
	}
	return open, nil
}

package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/portable"
	"aphel/record"
)

const (
	pipelineItem = "pipeline"
	stageItem    = "stage"

	codeKindMismatch = "stage_kind_mismatch"
)

type packagePipelineList = []contract.PackagePipeline

var pipelinesSection = &portable.Section[packagePipelineList]{
	Name: contract.Section, Place: 30, Read: exportPipelines, Check: validatePipelines, Steps: pipelineSteps, Drop: dropRequired,
}

func exportPipelines(ctx context.Context) (any, error) {
	pipelines, err := keyedWorkflow(ctx)
	if err != nil {
		return nil, err
	}
	exported := packagePipelineList{}
	for index := range pipelines {
		pipeline := &pipelines[index]
		if !pipeline.Active {
			continue
		}
		written := contract.PackagePipeline{
			Key: pipeline.Key, RecordType: pipeline.RecordType, Name: pipeline.Pipeline.Name, Default: pipeline.IsDefault, Stages: []contract.PackageStage{},
		}
		for _, stage := range pipeline.stages {
			if stage.Active {
				written.Stages = append(written.Stages, exportStage(&stage))
			}
		}
		exported = append(exported, written)
	}
	return exported, nil
}

func exportStage(stage *keyedStage) contract.PackageStage {
	written := contract.PackageStage{
		Key: stage.Key, Name: stage.PipelineStage.Name, Kind: string(stage.Kind), Probability: int64(stage.Probability),
		EntryRequired: stage.EntryRequired, ExitRequired: stage.ExitRequired,
	}
	if stage.RottingDays != nil {
		days := int64(*stage.RottingDays)
		written.RottingDays = &days
	}
	return written
}

func dropRequired(ctx context.Context, content packagePipelineList, unavailable configuration.UnavailableFields) (any, []string) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return content, nil
	}
	var removed []string
	gone := func(key string) bool {
		missing := slices.ContainsFunc(registry.With(contract.Staged), func(entity *record.Entity) bool { return unavailable.Holds(entity.Type, key) })
		if missing {
			removed = append(removed, key)
		}
		return missing
	}
	for _, pipeline := range content {
		for index := range pipeline.Stages {
			stage := &pipeline.Stages[index]
			stage.EntryRequired = slices.DeleteFunc(stage.EntryRequired, gone)
			stage.ExitRequired = slices.DeleteFunc(stage.ExitRequired, gone)
		}
	}
	return content, removed
}

func recordFields(ctx context.Context, registry *record.Registry, whole *configuration.Package) (map[string]bool, error) {
	declared, known := portable.Fields(whole), map[string]bool{}
	for _, entity := range registry.With(contract.Staged) {
		stored, err := fields.Definitions(ctx, entity.Type)
		if err != nil {
			return nil, err
		}
		set := portable.ProjectedFields(entity, stored, declared)
		for index := range set.Fields {
			if set.Fields[index].Definition.Active {
				known[set.Fields[index].Key] = true
			}
		}
	}
	return known, nil
}

func validatePipelines(ctx context.Context, whole *configuration.Package, content packagePipelineList, issues *portable.Issues) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	known, err := recordFields(ctx, registry, whole)
	if err != nil {
		return err
	}
	existing, err := keyedPipelines(ctx)
	if err != nil {
		return err
	}
	defaults := map[string]bool{}
	for _, pipeline := range content {
		if pipeline.Default && defaults[pipeline.RecordType] {
			issues.Add("", "multiple_defaults", "only one pipeline of "+pipeline.RecordType+" can be the default")
		}
		defaults[pipeline.RecordType] = defaults[pipeline.RecordType] || pipeline.Default
	}
	if len(content) > mostPipelines {
		issues.Add("", "too_many_pipelines", fmt.Sprintf("a package can have at most %d workflow", mostPipelines))
	}
	keys, created := map[string]bool{}, 0
	for index := range content {
		pipeline, path := &content[index], strconv.Itoa(index)
		issues.Key(pipeline.Key, path+".key", keys)
		validatePipeline(registry, pipeline, path, issues)
		validateStages(pipeline.Stages, path, known, issues)
		if pipelineKeyed(existing, pipeline.Key) == nil {
			created++
		}
	}
	if len(existing)+created > mostPipelines {
		issues.Add("", "too_many_pipelines", fmt.Sprintf("the organization would have more than %d workflow", mostPipelines))
	}
	return nil
}

func validatePipeline(registry *record.Registry, pipeline *contract.PackagePipeline, path string, issues *portable.Issues) {
	if _, ok := tidyName(pipeline.Name); !ok {
		issues.Add(path+".name", "invalid_name", nameProblem)
	}
	if len(pipeline.Stages) > mostStages {
		issues.Add(path+".stages", "too_many_stages", fmt.Sprintf("a pipeline can have at most %d stages", mostStages))
	}
	mapping, staged := contract.MappingOf(registry.Find(strings.TrimSpace(pipeline.RecordType)))
	if !staged {
		issues.Add(path+".record_type", "invalid_record_type", "must be a record type that moves through stages")
		return
	}
	for _, kind := range mapping.RequiredKinds {
		if !slices.ContainsFunc(pipeline.Stages, func(stage contract.PackageStage) bool { return stage.Kind == string(kind) }) {
			issues.Add(path+".stages", "missing_closing_stages", fmt.Sprintf("a pipeline of %s needs stages of each kind: %s", pipeline.RecordType, kindNames(mapping.RequiredKinds)))
			return
		}
	}
}

func validateStages(stages []contract.PackageStage, path string, known map[string]bool, issues *portable.Issues) {
	keys := map[string]bool{}
	for index := range stages {
		stage, at := &stages[index], path+".stages."+strconv.Itoa(index)
		issues.Key(stage.Key, at+".key", keys)
		if _, ok := tidyName(stage.Name); !ok {
			issues.Add(at+".name", "invalid_name", nameProblem)
		}
		if !contract.Kind(stage.Kind).Known() {
			issues.Add(at+".kind", "invalid_stage_kind", "must be open, done or canceled")
		}
		if !validProbability(stage.Probability) {
			issues.Add(at+".probability", "invalid_probability", "must be between 0 and 100")
		}
		if stage.RottingDays != nil && !validRotting(*stage.RottingDays) {
			issues.Add(at+".rotting_days", "invalid_rotting_days", rottingProblem)
		}
		validateRequired(stage.EntryRequired, at+".entry_required_fields", known, issues)
		validateRequired(stage.ExitRequired, at+".exit_required_fields", known, issues)
	}
}

func validateRequired(keys []string, path string, known map[string]bool, issues *portable.Issues) {
	if len(keys) > mostRequired {
		issues.Add(path, "too_many_required_fields", fmt.Sprintf("at most %d fields", mostRequired))
	}
	for index, key := range keys {
		if !known[key] {
			issues.Add(path+"."+strconv.Itoa(index), "unknown_field", "record field "+key+" exists neither in the package nor in the organization")
		}
	}
}

type reconciliation struct {
	existing []keyedPipeline
	used     map[string]bool
	created  []*contract.Pipeline
	at       time.Time
}

func pipelineSteps(ctx context.Context, _ *configuration.Package, content packagePipelineList, at time.Time) ([]portable.Step, error) {
	existing, err := keyedWorkflow(ctx)
	if err != nil {
		return nil, err
	}
	plan := &reconciliation{existing: existing, used: map[string]bool{}, at: at}
	var steps []portable.Step
	for index := range content {
		entry := &content[index]
		if current := plan.match(entry); current != nil {
			steps = append(steps, plan.change(entry, current)...)
		} else {
			steps = append(steps, plan.create(entry)...)
		}
	}
	return steps, nil
}

func (r *reconciliation) match(entry *contract.PackagePipeline) *keyedPipeline {
	matched := found(r.existing, func(known *keyedPipeline) bool { return known.Key == entry.Key && !r.used[known.Pipeline.ID] })
	if matched == nil && entry.Default {
		matched = found(r.existing, func(known *keyedPipeline) bool {
			return known.RecordType == entry.RecordType && known.IsDefault && !known.Explicit && !r.used[known.Pipeline.ID]
		})
	}
	if matched != nil {
		r.used[matched.Pipeline.ID] = true
	}
	return matched
}

func packagedName(written string) string {
	if name, ok := tidyName(written); ok {
		return name
	}
	return written
}

func (r *reconciliation) create(entry *contract.PackagePipeline) []portable.Step {
	pipeline := &contract.Pipeline{
		ID: clock.NewID(), RecordType: entry.RecordType, Name: packagedName(entry.Name), IsDefault: entry.Default, Active: true, TeamIDs: []string{},
	}
	for index := range r.existing {
		if known := r.existing[index].Pipeline; known.RecordType == entry.RecordType {
			pipeline.Position = max(pipeline.Position, known.Position+1)
			pipeline.IsDefault = pipeline.IsDefault && !known.IsDefault
		}
	}
	for _, known := range r.created {
		if known.RecordType == entry.RecordType {
			pipeline.Position = max(pipeline.Position, known.Position+1)
			pipeline.IsDefault = pipeline.IsDefault && !known.IsDefault
		}
	}
	r.created = append(r.created, pipeline)
	names := make([]string, len(entry.Stages))
	for index := range entry.Stages {
		names[index] = entry.Stages[index].Name
	}
	step := portable.Step{
		Item: configuration.NewItem(contract.Section, pipelineItem, entry.Key, pipeline.Name).Created([]configuration.Change{
			{Property: "name", Proposed: pipeline.Name}, {Property: "stages", Proposed: names},
		}),
		Reference: contract.Pipelines, ID: pipeline.ID,
		Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			return insertPipeline(ctx, tx, pipeline, r.at)
		},
	}
	return append([]portable.Step{step}, r.stages(entry, pipeline.ID, nil)...)
}

func (r *reconciliation) change(entry *contract.PackagePipeline, current *keyedPipeline) []portable.Step {
	updated := *current.Pipeline
	updated.Name, updated.Active = packagedName(entry.Name), true
	steps := r.stages(entry, updated.ID, current.stages)
	changes := configuration.Diff(pipelineSnapshot(current.Pipeline), pipelineSnapshot(&updated))
	renamed := len(changes) > 0
	order := mergedOrder(current.stages, steps)
	if order != nil {
		changes = append(changes, orderChange(current.stages, steps, order))
		for index := range steps {
			steps[index].Subject.(*contract.PipelineStage).Position = slices.Index(order, steps[index].ID)
		}
	}
	return append([]portable.Step{{
		Item:      configuration.NewItem(contract.Section, pipelineItem, entry.Key, updated.Name).Compared(changes),
		Reference: contract.Pipelines, ID: updated.ID,
		Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			if renamed {
				pipelines.Touch(&updated, r.at, false)
				if err := pipelines.Update(ctx, tx, &updated); err != nil {
					return err
				}
			}
			return reorder(ctx, tx, "workflow_stages", order)
		},
	}}, steps...)
}

func pipelineSnapshot(pipeline *contract.Pipeline) configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: pipeline.Name}, {Name: "active", Value: pipeline.Active}}
}

func (r *reconciliation) stages(entry *contract.PackagePipeline, pipelineID string, current []keyedStage) []portable.Step {
	steps := make([]portable.Step, len(entry.Stages))
	for index := range entry.Stages {
		written := &entry.Stages[index]
		known := found(current, func(stage *keyedStage) bool { return stage.Key == written.Key })
		steps[index] = r.stage(entry.Key, written, known, pipelineID, index)
	}
	return steps
}

func (r *reconciliation) stage(pipelineKey string, written *contract.PackageStage, current *keyedStage, pipelineID string, position int) portable.Step {
	stage := &contract.PipelineStage{ID: clock.NewID(), PipelineID: pipelineID, Position: position}
	if current != nil {
		copied := *current.PipelineStage
		stage = &copied
	}
	describe(stage, written)
	item := configuration.NewItem(contract.Section, stageItem, pipelineKey+"."+written.Key, stage.Name)
	step := portable.Step{Reference: contract.Stages, ID: stage.ID, Subject: stage, Named: &portable.Naming{Resolved: contract.StageKey(pipelineKey, written.Key), Stored: written.Key}}
	if current == nil {
		step.Item = item.Created(stageSnapshot(stage).New())
		step.Write = func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			return insertStage(ctx, tx, stage, r.at)
		}
		return step
	}
	changes := configuration.Diff(stageSnapshot(current.PipelineStage), stageSnapshot(stage))
	step.Item = item.Compared(changes)
	if current.Kind != stage.Kind {
		step.Item = item.Conflicting(changes, codeKindMismatch,
			fmt.Sprintf("the organization already has this stage as %s and the package defines it as %s", current.Kind, stage.Kind), false)
	}
	step.Write = func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		stages.Touch(stage, r.at, false)
		return stages.Update(ctx, tx, stage)
	}
	return step
}

func describe(stage *contract.PipelineStage, written *contract.PackageStage) {
	stage.Name, stage.Kind, stage.Active, stage.Probability = packagedName(written.Name), contract.Kind(written.Kind), true, 0
	if !stage.Kind.Known() {
		stage.Kind = contract.Open
	}
	if validProbability(written.Probability) {
		stage.Probability = int(written.Probability)
	}
	if written.RottingDays != nil && validRotting(*written.RottingDays) {
		days := int(*written.RottingDays)
		stage.RottingDays = &days
	}
	if stage.Kind != contract.Open {
		stage.RottingDays = nil
	}
	stage.EntryRequired, stage.ExitRequired = append([]string{}, written.EntryRequired...), append([]string{}, written.ExitRequired...)
}

func stageSnapshot(stage *contract.PipelineStage) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: stage.Name}, {Name: "kind", Value: stage.Kind}, {Name: "probability", Value: stage.Probability},
		{Name: "rotting_days", Value: stage.RottingDays}, {Name: "active", Value: stage.Active},
		{Name: "entry_required_fields", Value: stage.EntryRequired}, {Name: "exit_required_fields", Value: stage.ExitRequired},
	}
}

func mergedOrder(current []keyedStage, steps []portable.Step) []string {
	packaged := idsOf(steps, func(step *portable.Step) string { return step.ID })
	before := idsOf(current, func(stage *keyedStage) string { return stage.PipelineStage.ID })
	order, anchor := slices.Clone(packaged), ""
	for _, id := range before {
		if !slices.Contains(packaged, id) {
			order = slices.Insert(order, slices.Index(order, anchor)+1, id)
		}
		anchor = id
	}
	if slices.Equal(order, before) {
		return nil
	}
	return order
}

func orderChange(current []keyedStage, steps []portable.Step, order []string) configuration.Change {
	names := map[string]string{}
	before := make([]string, len(current))
	for index := range current {
		before[index] = current[index].PipelineStage.Name
		names[current[index].PipelineStage.ID] = before[index]
	}
	for index := range steps {
		names[steps[index].ID] = steps[index].Subject.(*contract.PipelineStage).Name
	}
	after := make([]string, len(order))
	for index, id := range order {
		after[index] = names[id]
	}
	return configuration.Change{Property: "stage_order", Current: before, Proposed: after}
}

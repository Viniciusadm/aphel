package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/organization"
)

type NewStage struct {
	Name        string         `json:"name"`
	Probability *int64         `json:"probability"`
	Kind        *contract.Kind `json:"kind"`
}

type CreatePipelineRequest struct {
	RecordType string     `json:"record_type"`
	Name       string     `json:"name"`
	TeamIDs    []string   `json:"team_ids,default"`
	Stages     []NewStage `json:"stages,default"`
}

type UpdatePipelineRequest struct {
	Name    *string   `json:"name"`
	TeamIDs *[]string `json:"team_ids"`
}

type OrderRequest struct {
	IDs []string `json:"ids"`
}

var genericStages = []contract.DefaultStage{
	{Name: field.Localized("New", "Nova"), Kind: contract.Open},
	{Name: field.Localized("In progress", "Em andamento"), Kind: contract.Open},
	{Name: field.Localized("Done", "Concluída"), Kind: contract.Done},
	{Name: field.Localized("Canceled", "Cancelada"), Kind: contract.Canceled},
}

func findPipeline(ctx context.Context, written string) (*contract.Pipeline, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsed(written, contract.PipelineMissing())
	if err != nil {
		return nil, err
	}
	pipeline, err := pipelineByID(ctx, id)
	if err == nil && (pipeline == nil || !pipeline.VisibleTo(scope)) {
		return nil, contract.PipelineMissing()
	}
	return pipeline, err
}

func managedPipeline(ctx context.Context, written string) (*contract.Pipeline, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return findPipeline(ctx, written)
}

func onlyVisible(scope *access.Scope, known []contract.Pipeline) []contract.Pipeline {
	return slices.DeleteFunc(known, func(pipeline contract.Pipeline) bool { return !pipeline.VisibleTo(scope) })
}

func listPipelines(ctx context.Context, recordType string) ([]contract.PipelineView, error) {
	scope, err := requireReader(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := mappingOf(ctx, recordType); err != nil {
		return nil, err
	}
	known, err := pipelinesOf(ctx, recordType)
	if err != nil {
		return nil, err
	}
	return views(ctx, onlyVisible(scope, known))
}

func views(ctx context.Context, known []contract.Pipeline) ([]contract.PipelineView, error) {
	found, err := stagesOf(ctx, pipelineIDs(known)...)
	if err != nil {
		return nil, err
	}
	counts, err := recordCounts(ctx, found)
	if err != nil {
		return nil, err
	}
	built := make([]contract.PipelineView, len(known))
	places := make(map[string]*contract.PipelineView, len(known))
	for index := range known {
		built[index] = contract.PipelineView{Pipeline: known[index], Stages: []contract.StageView{}}
		places[known[index].ID] = &built[index]
	}
	for _, stage := range found {
		view := places[stage.PipelineID]
		view.Stages = append(view.Stages, contract.StageView{PipelineStage: stage, Records: counts[stage.ID]})
	}
	return built, nil
}

func recordCounts(ctx context.Context, known []contract.PipelineStage) (map[string]int, error) {
	counts := map[string]int{}
	if len(known) == 0 {
		return counts, nil
	}
	sources, err := contract.Sources(ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		found, err := source.Counts(ctx, known)
		if err != nil {
			return nil, err
		}
		for stage, count := range found {
			counts[stage] += count
		}
	}
	return counts, nil
}

func view(ctx context.Context, pipeline *contract.Pipeline) (*contract.PipelineView, error) {
	built, err := views(ctx, []contract.Pipeline{*pipeline})
	if err != nil {
		return nil, err
	}
	return &built[0], nil
}

func showPipeline(ctx context.Context, id string) (*contract.PipelineView, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	pipeline, err := findPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	return view(ctx, pipeline)
}

func checkTeams(ctx context.Context, written []string, problems *fault.Problems) ([]string, error) {
	ids := []string{}
	for _, text := range written {
		id, ok := clock.ParseID(text)
		if !ok {
			problems.Check("team_ids", "must list valid team ids")
			return []string{}, nil
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > mostTeams {
		problems.Check("team_ids", fmt.Sprintf("a pipeline can be restricted to at most %d teams", mostTeams))
		return []string{}, nil
	}
	if len(ids) == 0 {
		return ids, nil
	}
	existing, err := existingTeams(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(existing) != len(ids) {
		problems.Check("team_ids", "must list teams of the organization")
		return []string{}, nil
	}
	slices.Sort(ids)
	return ids, nil
}

func usualStages(ctx context.Context, mapping *contract.Mapping) ([]NewStage, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	declared := mapping.DefaultStages
	if len(declared) == 0 {
		declared = genericStages
	}
	built := make([]NewStage, len(declared))
	for index := range declared {
		stage := &declared[index]
		probability := int64(stage.Probability)
		built[index] = NewStage{stage.Name.In(profile.Locale), &probability, &stage.Kind}
	}
	return built, nil
}

func draftStages(written []NewStage, pipelineID string, mapping *contract.Mapping, problems *fault.Problems) []contract.PipelineStage {
	if len(written) > mostStages {
		problems.Check("stages", fmt.Sprintf("a pipeline can have at most %d stages", mostStages))
	}
	drafts := make([]contract.PipelineStage, len(written))
	for index, entry := range written {
		var wrong fault.Problems
		kind := contract.Open
		if entry.Kind != nil {
			kind = *entry.Kind
		}
		stage := contract.PipelineStage{
			ID: clock.NewID(), PipelineID: pipelineID, Name: checkName(entry.Name, &wrong), Position: index, Kind: kind, Active: true,
			Probability: usualProbability(kind, mapping), EntryRequired: []string{}, ExitRequired: []string{},
		}
		if probability := checkProbability(entry.Probability, &wrong); probability != nil {
			stage.Probability = *probability
		}
		for _, problem := range wrong {
			problems.Check("stages."+strconv.Itoa(index)+"."+problem.Field, problem.Message)
		}
		drafts[index] = stage
	}
	return drafts
}

func createPipeline(ctx context.Context, request CreatePipelineRequest) (*contract.PipelineView, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	pipeline := &contract.Pipeline{ID: clock.NewID(), RecordType: strings.TrimSpace(request.RecordType), Active: true}
	mapping, err := mappingOf(ctx, pipeline.RecordType)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	pipeline.Name = checkName(request.Name, &problems)
	if pipeline.TeamIDs, err = checkTeams(ctx, request.TeamIDs, &problems); err != nil {
		return nil, err
	}
	written := request.Stages
	if len(written) == 0 {
		if written, err = usualStages(ctx, mapping); err != nil {
			return nil, err
		}
	}
	drafts := draftStages(written, pipeline.ID, mapping, &problems)
	if err := problems.Failure(invalidPipeline); err != nil {
		return nil, err
	}
	if err := checkClosing(drafts, mapping); err != nil {
		return nil, err
	}
	existing, err := pipelinesOf(ctx, pipeline.RecordType)
	if err != nil {
		return nil, err
	}
	if len(existing) >= mostPipelines {
		return nil, fault.Newf(fault.Conflict, codePipelineLimit, "the organization can have at most %d workflow", mostPipelines)
	}
	pipeline.IsDefault = len(existing) == 0
	for _, known := range existing {
		pipeline.Position = max(pipeline.Position, known.Position+1)
	}
	if err := storePipeline(ctx, pipeline, drafts); err != nil {
		return nil, err
	}
	built := &contract.PipelineView{Pipeline: *pipeline, Stages: make([]contract.StageView, len(drafts))}
	for index := range drafts {
		built.Stages[index].PipelineStage = drafts[index]
	}
	return built, nil
}

func storePipeline(ctx context.Context, pipeline *contract.Pipeline, drafts []contract.PipelineStage) error {
	refs := make([]contract.Ref, len(drafts))
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		now := clock.Now()
		if err := insertPipeline(ctx, tx, pipeline, now); err != nil {
			return err
		}
		for index := range drafts {
			refs[index] = drafts[index].Ref()
			if err := insertStage(ctx, tx, &drafts[index], now); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: pipelineRef(pipeline.ID), Type: "pipeline.created", Changes: pipelines.Changes(nil, pipeline),
			Payload: map[string]any{"name": pipeline.Name, "team_ids": pipeline.TeamIDs, "stages": refs},
		})
	})
}

func insertPipeline(ctx context.Context, tx *database.Tx, pipeline *contract.Pipeline, now time.Time) error {
	pipelines.Touch(pipeline, now, true)
	if err := pipelines.Insert(ctx, tx, pipeline); err != nil {
		return err
	}
	return restrict(ctx, tx, pipeline.ID, pipeline.TeamIDs)
}

func insertStage(ctx context.Context, tx *database.Tx, stage *contract.PipelineStage, now time.Time) error {
	stages.Touch(stage, now, true)
	return stages.Insert(ctx, tx, stage)
}

func updatePipeline(ctx context.Context, id string, expected *time.Time, request UpdatePipelineRequest) (*contract.PipelineView, error) {
	current, err := managedPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	updated := *current
	var problems fault.Problems
	if request.Name != nil {
		updated.Name = checkName(*request.Name, &problems)
	}
	if request.TeamIDs != nil {
		if updated.TeamIDs, err = checkTeams(ctx, *request.TeamIDs, &problems); err != nil {
			return nil, err
		}
	}
	if err := problems.Failure(invalidPipeline); err != nil {
		return nil, err
	}
	return savePipeline(ctx, current, &updated, "updated", map[string]any{"name": updated.Name, "team_ids": updated.TeamIDs})
}

func savePipeline(ctx context.Context, current, updated *contract.Pipeline, verb string, payload any) (*contract.PipelineView, error) {
	changes := pipelines.Changes(current, updated)
	if len(changes) == 0 {
		return view(ctx, current)
	}
	err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		pipelines.Touch(updated, clock.Now(), false)
		if err := pipelines.Update(ctx, tx, updated); err != nil {
			return err
		}
		if !slices.Equal(current.TeamIDs, updated.TeamIDs) {
			if err := replaceTeams(ctx, tx, updated.ID, updated.TeamIDs); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{Record: pipelineRef(updated.ID), Type: "pipeline." + verb, Payload: payload, Changes: changes})
	})
	if err != nil {
		return nil, err
	}
	return view(ctx, updated)
}

func setPipelineActive(ctx context.Context, id string, active bool) (*contract.PipelineView, error) {
	current, err := managedPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Active && !active && current.IsDefault {
		return nil, fault.New(fault.Conflict, codeDefaultRequired, "the default pipeline cannot be deactivated; choose another default first")
	}
	updated, verb := *current, "deactivated"
	updated.Active = active
	if active {
		verb = "activated"
	}
	return savePipeline(ctx, current, &updated, verb, map[string]any{"name": updated.Name})
}

func setDefaultPipeline(ctx context.Context, id string) (*contract.PipelineView, error) {
	pipeline, err := managedPipeline(ctx, id)
	if err != nil {
		return nil, err
	}
	if pipeline.IsDefault {
		return view(ctx, pipeline)
	}
	if !pipeline.Active {
		return nil, fault.New(fault.Conflict, codeDefaultRequired, "an inactive pipeline cannot be the default one")
	}
	known, err := pipelinesOf(ctx, pipeline.RecordType)
	if err != nil {
		return nil, err
	}
	var previous *contract.Ref
	changed := change.Field{Field: "default_pipeline_id", New: pipeline.ID}
	if index := slices.IndexFunc(known, func(other contract.Pipeline) bool { return other.IsDefault }); index >= 0 {
		ref := known[index].Ref()
		previous, changed.Old = &ref, ref.ID
	}
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := makeDefault(ctx, tx, pipeline); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: pipelineRef(pipeline.ID), Type: "pipeline.default_changed", Changes: []change.Field{changed},
			Payload: map[string]any{"pipeline": pipeline.Ref(), "previous": previous},
		})
	})
	if err != nil {
		return nil, err
	}
	return showPipeline(ctx, pipeline.ID)
}

func reorderPipelines(ctx context.Context, request OrderRequest) ([]contract.PipelineView, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	if len(request.IDs) == 0 {
		return nil, wrongOrder()
	}
	id, err := parsed(request.IDs[0], wrongOrder())
	if err != nil {
		return nil, err
	}
	leading, err := pipelineByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if leading == nil {
		return nil, contract.PipelineMissing()
	}
	known, err := pipelinesOf(ctx, leading.RecordType)
	if err != nil {
		return nil, err
	}
	current := pipelineIDs(known)
	if err := applyOrder(ctx, ordering{
		table: "workflow", current: current, written: request.IDs, record: organization.Ref(), event: "pipeline.reordered", payload: "pipeline_ids", field: "pipeline_order",
	}); err != nil {
		return nil, err
	}
	return listPipelines(ctx, leading.RecordType)
}

type ordering struct {
	table   string
	current []string
	written []string
	record  *change.Ref
	event   string
	payload string
	field   string
}

func applyOrder(ctx context.Context, wanted ordering) error {
	ordered, err := parseOrder(wanted.written, wanted.current)
	if err != nil || slices.Equal(ordered, wanted.current) {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := reorder(ctx, tx, wanted.table, ordered); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: wanted.record, Type: wanted.event, Payload: map[string]any{wanted.payload: ordered},
			Changes: []change.Field{{Field: wanted.field, Old: wanted.current, New: ordered}},
		})
	})
}

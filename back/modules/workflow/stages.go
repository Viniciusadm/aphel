package workflow

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
)

type CreateStageRequest struct {
	Name          string         `json:"name"`
	Probability   *int64         `json:"probability"`
	RottingDays   *int64         `json:"rotting_days"`
	Kind          *contract.Kind `json:"kind"`
	EntryRequired []string       `json:"entry_required_fields,default"`
	ExitRequired  []string       `json:"exit_required_fields,default"`
}

type UpdateStageRequest struct {
	Name          *string                 `json:"name"`
	Probability   *int64                  `json:"probability"`
	RottingDays   payload.Optional[int64] `json:"rotting_days"`
	Kind          *contract.Kind          `json:"kind"`
	EntryRequired *[]string               `json:"entry_required_fields"`
	ExitRequired  *[]string               `json:"exit_required_fields"`
}

type FieldChoice struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type placedStage struct {
	*contract.PipelineStage
	pipeline *contract.Pipeline
}

func findStage(ctx context.Context, written string) (*placedStage, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsed(written, stageMissing())
	if err != nil {
		return nil, err
	}
	stage, err := stageByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if stage == nil {
		return nil, stageMissing()
	}
	pipeline, err := pipelineByID(ctx, stage.PipelineID)
	if err == nil && (pipeline == nil || !pipeline.VisibleTo(scope)) {
		err = stageMissing()
	}
	return &placedStage{stage, pipeline}, err
}

func managedStage(ctx context.Context, written string) (*placedStage, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return findStage(ctx, written)
}

func showStage(ctx context.Context, id string) (*contract.PipelineStage, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	stage, err := findStage(ctx, id)
	if err != nil {
		return nil, err
	}
	return stage.PipelineStage, nil
}

func listStages(ctx context.Context, pipelineID *string, inactive bool, search *string) ([]contract.PipelineStage, error) {
	scope, err := requireReader(ctx)
	if err != nil {
		return nil, err
	}
	var known []contract.Pipeline
	if pipelineID != nil && strings.TrimSpace(*pipelineID) != "" {
		pipeline, err := findPipeline(ctx, *pipelineID)
		if err != nil {
			return nil, err
		}
		known = []contract.Pipeline{*pipeline}
	} else if known, err = allPipelines(ctx); err != nil {
		return nil, err
	}
	known = onlyVisible(scope, known)
	found, err := stagesOf(ctx, pipelineIDs(known)...)
	if err != nil {
		return nil, err
	}
	grouped := map[string][]contract.PipelineStage{}
	for _, stage := range found {
		if (inactive || stage.Active) && matches(stage.Name, search) {
			grouped[stage.PipelineID] = append(grouped[stage.PipelineID], stage)
		}
	}
	listed := []contract.PipelineStage{}
	for _, pipeline := range known {
		listed = append(listed, grouped[pipeline.ID]...)
	}
	return listed, nil
}

func requirable(set *fields.Set, key string) bool {
	known := set.Active(key)
	return known != nil && known.Access == fields.Editable && !slices.Contains([]string{"id", "created_at", "updated_at"}, key)
}

func checkRequired(ctx context.Context, written []string, path string, problems *fault.Problems) ([]string, error) {
	keys := tidyKeys(written)
	if len(keys) == 0 {
		return keys, nil
	}
	if len(keys) > mostRequired {
		problems.Check(path, fmt.Sprintf("can list at most %d fields", mostRequired))
		return []string{}, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	available := map[string]bool{}
	for _, entity := range registry.With(contract.Staged) {
		set, err := fields.All(ctx, entity)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			available[key] = available[key] || requirable(set, key)
		}
	}
	for _, key := range keys {
		if !available[key] {
			problems.Check(path+"."+key, "is not a field that can be required")
		}
	}
	return keys, nil
}

func requirableFields(ctx context.Context) ([]FieldChoice, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.SettingsManage); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	labels := map[string]string{}
	for _, entity := range registry.With(contract.Staged) {
		if _, err := scope.Visible(entity.Read); err != nil {
			continue
		}
		set, err := fields.VisibleTo(ctx, scope, entity)
		if err != nil {
			return nil, err
		}
		for index := range set.Fields {
			known := &set.Fields[index]
			if _, taken := labels[known.Key]; !taken && requirable(set, known.Key) {
				labels[known.Key] = known.Label
			}
		}
	}
	choices := make([]FieldChoice, 0, len(labels))
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		choices = append(choices, FieldChoice{key, labels[key]})
	}
	return choices, nil
}

func createStage(ctx context.Context, pipelineID string, request CreateStageRequest) (*contract.PipelineStage, error) {
	pipeline, err := managedPipeline(ctx, pipelineID)
	if err != nil {
		return nil, err
	}
	stage, err := draftStage(ctx, pipeline, &request)
	if err != nil {
		return nil, err
	}
	known, err := stagesOf(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	if len(known) >= mostStages {
		return nil, fault.Field(invalidStage, "name", fmt.Sprintf("a pipeline can have at most %d stages", mostStages))
	}
	stage.Position = len(known)
	place := len(known)
	if stage.Kind == contract.Open {
		place = afterOpen(known)
	}
	ordered := slices.Insert(stageIDs(known), place, stage.ID)
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insertStage(ctx, tx, stage, clock.Now()); err != nil {
			return err
		}
		if err := reorder(ctx, tx, "workflow_stages", ordered); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: stageRef(stage.ID), Type: "pipeline_stage.created", Changes: stages.Changes(nil, stage),
			Payload: map[string]any{
				"pipeline_id": pipeline.ID, "name": stage.Name, "kind": stage.Kind, "probability": stage.Probability, "rotting_days": stage.RottingDays,
			},
		})
	})
	if err != nil {
		return nil, err
	}
	return stageByID(ctx, stage.ID)
}

func draftStage(ctx context.Context, pipeline *contract.Pipeline, request *CreateStageRequest) (*contract.PipelineStage, error) {
	stage := &contract.PipelineStage{ID: clock.NewID(), PipelineID: pipeline.ID, Kind: contract.Open, Active: true}
	if request.Kind != nil {
		stage.Kind = *request.Kind
	}
	var problems fault.Problems
	stage.Name = checkName(request.Name, &problems)
	probability, rotting := checkProbability(request.Probability, &problems), checkRotting(request.RottingDays, &problems)
	if stage.Kind == contract.Open {
		stage.RottingDays = rotting
	}
	var err error
	if stage.EntryRequired, err = checkRequired(ctx, request.EntryRequired, "entry_required_fields", &problems); err != nil {
		return nil, err
	}
	if stage.ExitRequired, err = checkRequired(ctx, request.ExitRequired, "exit_required_fields", &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure(invalidStage); err != nil {
		return nil, err
	}
	if probability != nil {
		stage.Probability = *probability
		return stage, nil
	}
	if stage.Kind == contract.Done {
		mapping, err := mappingOf(ctx, pipeline.RecordType)
		if err != nil {
			return nil, err
		}
		stage.Probability = usualProbability(stage.Kind, mapping)
	}
	return stage, nil
}

func updateStage(ctx context.Context, id string, expected *time.Time, request UpdateStageRequest) (*contract.PipelineStage, error) {
	current, err := managedStage(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	updated, err := editedStage(ctx, current.PipelineStage, &request)
	if err != nil {
		return nil, err
	}
	if updated.Kind != current.Kind {
		if err := checkKindChange(ctx, current, updated); err != nil {
			return nil, err
		}
	}
	return saveStage(ctx, current.PipelineStage, updated)
}

func editedStage(ctx context.Context, current *contract.PipelineStage, request *UpdateStageRequest) (*contract.PipelineStage, error) {
	updated := *current
	var problems fault.Problems
	var err error
	if request.Name != nil {
		updated.Name = checkName(*request.Name, &problems)
	}
	if probability := checkProbability(request.Probability, &problems); probability != nil {
		updated.Probability = *probability
	}
	if request.Kind != nil {
		updated.Kind = *request.Kind
	}
	if request.RottingDays.Set {
		updated.RottingDays = checkRotting(request.RottingDays.Value, &problems)
	}
	if updated.Kind != contract.Open {
		updated.RottingDays = nil
	}
	if request.EntryRequired != nil {
		if updated.EntryRequired, err = checkRequired(ctx, *request.EntryRequired, "entry_required_fields", &problems); err != nil {
			return nil, err
		}
	}
	if request.ExitRequired != nil {
		if updated.ExitRequired, err = checkRequired(ctx, *request.ExitRequired, "exit_required_fields", &problems); err != nil {
			return nil, err
		}
	}
	return &updated, problems.Failure(invalidStage)
}

func checkKindChange(ctx context.Context, current *placedStage, updated *contract.PipelineStage) error {
	used, err := stageUsage(ctx, current.ID)
	if err != nil {
		return err
	}
	if used.Total > 0 {
		return fault.New(fault.Conflict, codeStageHasRecords, "the kind of a stage with records cannot change")
	}
	known, err := stagesOf(ctx, current.PipelineID)
	if err != nil {
		return err
	}
	return current.checkRemaining(ctx, replaced(known, updated))
}

func (s *placedStage) checkRemaining(ctx context.Context, remaining []contract.PipelineStage) error {
	mapping, err := mappingOf(ctx, s.pipeline.RecordType)
	if err != nil {
		return err
	}
	return checkClosing(remaining, mapping)
}

func replaced(known []contract.PipelineStage, updated *contract.PipelineStage) []contract.PipelineStage {
	changed := slices.Clone(known)
	for index := range changed {
		if changed[index].ID == updated.ID {
			changed[index].Kind, changed[index].Active = updated.Kind, updated.Active
		}
	}
	return changed
}

func activateStage(ctx context.Context, id string) (*contract.PipelineStage, error) {
	current, err := managedStage(ctx, id)
	if err != nil {
		return nil, err
	}
	updated := *current.PipelineStage
	updated.Active = true
	return saveStage(ctx, current.PipelineStage, &updated)
}

func saveStage(ctx context.Context, current, updated *contract.PipelineStage) (*contract.PipelineStage, error) {
	changes := stages.Changes(current, updated)
	if len(changes) == 0 {
		return current, nil
	}
	return updated, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		stages.Touch(updated, clock.Now(), false)
		if err := stages.Update(ctx, tx, updated); err != nil {
			return err
		}
		if err := change.Record(ctx, tx, change.Mutation{
			Record: stageRef(updated.ID), Type: "pipeline_stage.updated", Changes: changes,
			Payload: map[string]any{
				"pipeline_id": updated.PipelineID, "name": updated.Name, "kind": updated.Kind, "probability": updated.Probability, "rotting_days": updated.RottingDays,
				"is_active": updated.Active, "entry_required_fields": updated.EntryRequired, "exit_required_fields": updated.ExitRequired,
			},
		}); err != nil || !tightened(current.RottingDays, updated.RottingDays) {
			return err
		}
		return change.Publish(ctx, tx, change.Mutation{Record: stageRef(updated.ID), Type: contract.RottingTightened, Payload: map[string]any{
			"pipeline_id": updated.PipelineID, "stage_id": updated.ID, "old": current.RottingDays, "new": updated.RottingDays,
		}})
	})
}

func reorderStages(ctx context.Context, pipelineID string, request OrderRequest) (*contract.PipelineView, error) {
	pipeline, err := managedPipeline(ctx, pipelineID)
	if err != nil {
		return nil, err
	}
	known, err := stagesOf(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	if err := applyOrder(ctx, ordering{
		table: "workflow_stages", current: stageIDs(known), written: request.IDs, record: pipelineRef(pipeline.ID),
		event: "pipeline_stage.reordered", payload: "stage_ids", field: "stage_order",
	}); err != nil {
		return nil, err
	}
	return view(ctx, pipeline)
}

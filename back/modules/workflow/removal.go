package workflow

import (
	"context"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	cleanup "aphel/contracts/reference_cleanup"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
)

type RemovePipelineRequest struct {
	Target  *string           `json:"target_pipeline_id"`
	Mapping map[string]string `json:"stage_mapping,default"`
}

type RemoveStageRequest struct {
	Target *string `json:"target_stage_id" query:"target_stage_id"`
}

type stageMove struct{ from, to *contract.PipelineStage }

type movedRefs struct {
	From contract.Ref `json:"from"`
	To   contract.Ref `json:"to"`
}

type removal struct {
	pipeline *contract.Pipeline
	target   *contract.Pipeline
	moves    []stageMove
}

func usageOf(ctx context.Context, pipelineID string, stageIDs []string) (map[string]contract.Usage, error) {
	sources, err := contract.EverySource(ctx)
	if err != nil {
		return nil, err
	}
	total := map[string]contract.Usage{}
	for _, source := range sources {
		found, err := source.Usage(ctx, pipelineID, stageIDs)
		if err != nil {
			return nil, err
		}
		for stage, used := range found {
			total[stage] = contract.Usage{Total: total[stage].Total + used.Total, Active: total[stage].Active + used.Active}
		}
	}
	return total, nil
}

func stageUsage(ctx context.Context, id string) (contract.Usage, error) {
	used, err := usageOf(ctx, "", []string{id})
	return used[id], err
}

func deletePipeline(ctx context.Context, id string, request RemovePipelineRequest) error {
	pipeline, err := managedPipeline(ctx, id)
	if err != nil {
		return err
	}
	if pipeline.IsDefault {
		return fault.New(fault.Conflict, codeDefaultRequired, "the default pipeline cannot be deleted; choose another default first")
	}
	plan, err := planRemoval(ctx, pipeline, &request)
	if err != nil {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return plan.apply(ctx, tx) })
}

func planRemoval(ctx context.Context, pipeline *contract.Pipeline, request *RemovePipelineRequest) (*removal, error) {
	plan := &removal{pipeline: pipeline}
	leaving, err := stagesOf(ctx, pipeline.ID)
	if err != nil {
		return nil, err
	}
	used, err := usageOf(ctx, pipeline.ID, stageIDs(leaving))
	if err != nil || len(used) == 0 {
		return plan, err
	}
	if request.Target == nil || strings.TrimSpace(*request.Target) == "" {
		return nil, fault.New(fault.Conflict, codeHasRecords, "the pipeline has records; choose a target pipeline to move them to")
	}
	if plan.target, err = removalPipeline(ctx, pipeline, *request.Target); err != nil {
		return nil, err
	}
	arriving, err := stagesOf(ctx, plan.target.ID)
	if err != nil {
		return nil, err
	}
	plan.moves, err = matchStages(leaving, arriving, used, request.Mapping)
	return plan, err
}

func removalPipeline(ctx context.Context, leaving *contract.Pipeline, written string) (*contract.Pipeline, error) {
	wrong := fault.Field("invalid target pipeline", "target_pipeline_id", "must be another active pipeline")
	id, err := parsed(written, wrong)
	if err != nil || id == leaving.ID {
		return nil, wrong
	}
	target, err := pipelineByID(ctx, id)
	if err == nil && (target == nil || !target.Active || target.RecordType != leaving.RecordType) {
		return nil, wrong
	}
	return target, err
}

func matchStages(leaving, arriving []contract.PipelineStage, used map[string]contract.Usage, chosen map[string]string) ([]stageMove, error) {
	var moves []stageMove
	var problems fault.Problems
	for index := range leaving {
		from := &leaving[index]
		if used[from.ID].Total == 0 {
			continue
		}
		to := contract.FirstActive(arriving, from.Kind)
		if written, given := chosen[from.ID]; given {
			to = activeStage(arriving, written)
		}
		if to == nil || to.Kind != from.Kind {
			problems.Check("stage_mapping."+from.ID, "must be an active stage of the target pipeline with the same kind")
			continue
		}
		moves = append(moves, stageMove{from, to})
	}
	return moves, problems.Failure("invalid stage mapping")
}

func activeStage(known []contract.PipelineStage, written string) *contract.PipelineStage {
	id, ok := clock.ParseID(written)
	index := slices.IndexFunc(known, func(stage contract.PipelineStage) bool { return stage.ID == id && stage.Active })
	if !ok || index < 0 {
		return nil
	}
	return &known[index]
}

func (r *removal) apply(ctx context.Context, tx *database.Tx) error {
	moved, mapping := 0, []movedRefs{}
	var target *contract.Ref
	if r.target != nil {
		ref := r.target.Ref()
		target = &ref
	}
	for _, move := range r.moves {
		count, err := moveRecords(ctx, tx, move.from, move.to, &[2]contract.Ref{r.pipeline.Ref(), *target})
		if err != nil {
			return err
		}
		moved += count
		mapping = append(mapping, movedRefs{move.from.Ref(), move.to.Ref()})
	}
	if err := pipelines.Delete(ctx, tx, r.pipeline); err != nil {
		return err
	}
	if err := cleanup.Removed(ctx, tx, contract.Pipelines, r.pipeline.ID); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: pipelineRef(r.pipeline.ID), Type: "pipeline.deleted", Changes: pipelines.Changes(r.pipeline, nil),
		Payload: map[string]any{
			"name": r.pipeline.Name, "target_pipeline": target, "stage_mapping": mapping, "moved_records": moved, "deleted_at": clock.Text(clock.Now()),
		},
	})
}

func moveRecords(ctx context.Context, tx *database.Tx, from, to *contract.PipelineStage, between *[2]contract.Ref) (int, error) {
	if to == nil {
		return 0, nil
	}
	sources, err := contract.EverySource(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, source := range sources {
		moved, err := source.Move(ctx, tx, contract.Movement{From: from.Ref(), To: to.Ref(), TargetPipeline: to.PipelineID, Pipelines: between})
		if err != nil {
			return 0, err
		}
		total += moved
	}
	return total, nil
}

func removalStage(current *contract.PipelineStage, known []contract.PipelineStage, written *string, records int) (*contract.PipelineStage, error) {
	if written == nil || strings.TrimSpace(*written) == "" {
		if records > 0 {
			return nil, fault.New(fault.Conflict, codeStageHasRecords, "the stage has records; choose a target stage to move them to")
		}
		return nil, nil
	}
	target := activeStage(known, *written)
	if target == nil || target.ID == current.ID || target.Kind != current.Kind {
		return nil, fault.Field("invalid target stage", "target_stage_id", "must be another active stage of the same pipeline and kind")
	}
	return target, nil
}

func (s *placedStage) removed(target *contract.PipelineStage, moved int) map[string]any {
	var ref *contract.Ref
	if target != nil {
		known := target.Ref()
		ref = &known
	}
	return map[string]any{"pipeline_id": s.PipelineID, "name": s.Name, "target_stage": ref, "moved_records": moved}
}

func deactivateStage(ctx context.Context, id string, request RemoveStageRequest) (*contract.PipelineStage, error) {
	current, err := managedStage(ctx, id)
	if err != nil || !current.Active {
		return stageIn(current), err
	}
	known, err := stagesOf(ctx, current.PipelineID)
	if err != nil {
		return nil, err
	}
	updated := *current.PipelineStage
	updated.Active = false
	if err := current.checkRemaining(ctx, replaced(known, &updated)); err != nil {
		return nil, err
	}
	used, err := stageUsage(ctx, current.ID)
	if err != nil {
		return nil, err
	}
	target, err := removalStage(current.PipelineStage, known, request.Target, used.Active)
	if err != nil {
		return nil, err
	}
	return &updated, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		stages.Touch(&updated, clock.Now(), false)
		if err := stages.Update(ctx, tx, &updated); err != nil {
			return err
		}
		moved, err := moveRecords(ctx, tx, current.PipelineStage, target, nil)
		if err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: stageRef(current.ID), Type: "pipeline_stage.deactivated", Payload: current.removed(target, moved),
			Changes: []change.Field{{Field: "is_active", Old: true, New: false}},
		})
	})
}

func stageIn(placed *placedStage) *contract.PipelineStage {
	if placed == nil {
		return nil
	}
	return placed.PipelineStage
}

func deleteStage(ctx context.Context, id string, request RemoveStageRequest) error {
	current, err := managedStage(ctx, id)
	if err != nil {
		return err
	}
	known, err := stagesOf(ctx, current.PipelineID)
	if err != nil {
		return err
	}
	remaining := slices.DeleteFunc(slices.Clone(known), func(stage contract.PipelineStage) bool { return stage.ID == current.ID })
	if err := current.checkRemaining(ctx, remaining); err != nil {
		return err
	}
	used, err := stageUsage(ctx, current.ID)
	if err != nil {
		return err
	}
	target, err := removalStage(current.PipelineStage, known, request.Target, used.Total)
	if err != nil {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		moved, err := moveRecords(ctx, tx, current.PipelineStage, target, nil)
		if err != nil {
			return err
		}
		if err := stages.Delete(ctx, tx, current.PipelineStage); err != nil {
			return err
		}
		if err := cleanup.Removed(ctx, tx, contract.Stages, current.ID); err != nil {
			return err
		}
		if err := reorder(ctx, tx, "workflow_stages", stageIDs(remaining)); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: stageRef(current.ID), Type: "pipeline_stage.deleted", Payload: current.removed(target, moved), Changes: stages.Changes(current.PipelineStage, nil),
		})
	})
}

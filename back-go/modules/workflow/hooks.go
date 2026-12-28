package workflow

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
)

const (
	codeStageRequired       = "stage_required"
	codeCompletionByTeam    = "stage_completion_by_team"
	codeChecklistIncomplete = "stage_checklist_incomplete"
)

var requirements = &record.Hooks{Priority: 5, Saving: fillStage, Validating: checkMovement}

var guidanceHooks = &record.Hooks{Priority: 20, Validating: checkChecklist}

var forgetting = &record.Hooks{Priority: module.UsualPriority, Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	return forgetProgress(ctx, tx, subject)
}}

func checkMovement(ctx context.Context, tx *database.Tx, write *record.Write) error {
	mapping, staged := contract.MappingOf(write.Entity)
	if !staged {
		return nil
	}
	if err := checkRequirements(ctx, tx, write); err != nil {
		return err
	}
	if err := checkOwner(joining(ctx, tx), &mapping, write); err != nil {
		return err
	}
	if err := checkCompletion(joining(ctx, tx), &mapping, write); err != nil {
		return err
	}
	return checkKept(&mapping, write)
}

func chosen(write *record.Write, key string) string {
	if changed := contract.Changed(write, key); changed != nil {
		return idIn(changed.New)
	}
	return ""
}

func checkOwner(ctx context.Context, mapping *contract.Mapping, write *record.Write) error {
	pipelineID, stageID := chosen(write, mapping.PipelineField), chosen(write, mapping.StageField)
	if pipelineID == "" && stageID == "" {
		return nil
	}
	owners, err := ownersOf(ctx, pipelineID, stageID)
	if err != nil {
		return err
	}
	var problems fault.Problems
	for index, key := range []string{mapping.PipelineField, mapping.StageField} {
		if owners[index] != nil && *owners[index] != write.Entity.Type {
			problems.Check(key, "the pipeline belongs to another kind of record")
		}
	}
	return problems.Failure(invalidPipeline)
}

func violation(code, message, key, problem string) error {
	refused := fault.Field(message, key, problem)
	refused.Code = code
	return refused
}

func checkKept(mapping *contract.Mapping, write *record.Write) error {
	if write.Mode != record.Updating {
		return nil
	}
	moved := contract.ChangeOf(write)
	if moved == nil || idIn(moved.From) == "" || idIn(moved.To) != "" {
		return nil
	}
	return violation(codeStageRequired, "a record in a pipeline always has a stage", mapping.StageField,
		"choose the stage to move the record to; it cannot be left without a stage")
}

func checkCompletion(ctx context.Context, mapping *contract.Mapping, write *record.Write) error {
	if !mapping.CompletionByTeam || write.Entity.TeamColumn == "" || write.Mode == record.Creating {
		return nil
	}
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() || scope.Has(access.SettingsManage) {
		return err
	}
	moved := contract.ChangeOf(write)
	if moved == nil || idIn(moved.To) == "" {
		return nil
	}
	stage, err := stageByID(ctx, idIn(moved.To))
	if err != nil || stage == nil || stage.Kind == contract.Open {
		return err
	}
	team, written := contract.ValueIn(write.Values, teamKey(write.Entity)).(string)
	if !written || slices.Contains(scope.TeamIDs, team) {
		return nil
	}
	return violation(codeCompletionByTeam, "only the responsible team can close this record", mapping.StageField,
		"only members of the responsible team can move the record to this stage")
}

func teamKey(entity *record.Entity) string {
	known := found(entity.Fields, func(field *record.Field) bool { return field.StoredIn() == entity.TeamColumn })
	if known == nil {
		return entity.TeamColumn
	}
	return known.Key
}

type advance struct {
	from, to      string
	before, after string
	mapping       *contract.Mapping
}

func advanceOf(mapping *contract.Mapping, write *record.Write) *advance {
	moved := &advance{mapping: mapping}
	state := ""
	if mapping.StateField != nil {
		state = *mapping.StateField
	}
	stage, status := contract.Changed(write, mapping.StageField), contract.Changed(write, state)
	if stage == nil && status == nil {
		return nil
	}
	moved.to = idIn(contract.ValueIn(write.Values, mapping.StageField))
	moved.from = moved.to
	if stage != nil {
		moved.from = idIn(stage.Old)
	}
	if moved.to == "" || moved.from == "" {
		return nil
	}
	moved.after, _ = contract.ValueIn(write.Values, state).(string)
	moved.before = moved.after
	if status != nil {
		if old, written := status.Old.(string); written {
			moved.before = old
		}
	}
	return moved
}

func (a *advance) completes() (completes, decided bool) {
	if slices.Contains(a.mapping.CompletedStates, a.after) {
		return !slices.Contains(a.mapping.CompletedStates, a.before), true
	}
	active := a.mapping.ActiveState
	return false, active != nil && (a.before != *active || a.after != *active) || a.from == a.to
}

func (a *advance) happens(ctx context.Context) (bool, error) {
	if completes, decided := a.completes(); decided {
		return completes, nil
	}
	known, err := stagesByID(ctx, a.from, a.to)
	if err != nil {
		return false, err
	}
	from, to := known[a.from], known[a.to]
	return from != nil && to != nil && from.PipelineID == to.PipelineID && to.Position > from.Position, nil
}

func checkChecklist(ctx context.Context, tx *database.Tx, write *record.Write) error {
	mapping, staged := contract.MappingOf(write.Entity)
	if !staged || write.Mode != record.Updating {
		return nil
	}
	moved := advanceOf(&mapping, write)
	if moved == nil {
		return nil
	}
	ctx = joining(ctx, tx)
	if advances, err := moved.happens(ctx); err != nil || !advances {
		return err
	}
	items, err := itemsOf(ctx, moved.from)
	if err != nil {
		return err
	}
	items = slices.DeleteFunc(items, func(item checklistItem) bool { return !item.Required })
	if len(items) == 0 {
		return nil
	}
	done, err := progressOf(ctx, write.Record)
	if err != nil {
		return err
	}
	var problems []fault.Violation
	for _, item := range items {
		if _, checked := done[item.ID]; !checked {
			problems = append(problems, fault.Violation{Field: checklistPrefix + item.Key, Message: item.Label})
		}
	}
	if len(problems) == 0 {
		return nil
	}
	refused := fault.Fields("the checklist of the current stage has required items that are not done", problems...)
	refused.Code = codeChecklistIncomplete
	return refused
}

func fillStage(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	mapping, staged := contract.MappingOf(draft.Entity)
	if !staged || mapping.StateField != nil || draft.Entity.Field(mapping.StageField) == nil || draft.Entity.Field(mapping.PipelineField) == nil {
		return nil
	}
	ctx = joining(ctx, tx)
	if id := idIn(draft.Values[mapping.StageField]); id != "" {
		stage, err := stageByID(ctx, id)
		if err != nil {
			return err
		}
		if stage != nil {
			draft.Values[mapping.PipelineField] = stage.PipelineID
		}
		enter(&mapping, draft)
		return nil
	}
	if draft.Mode != record.Creating || draft.Values[mapping.StageField] != nil {
		return nil
	}
	pipeline, err := initialPipeline(ctx, draft.Entity.Type, idIn(draft.Values[mapping.PipelineField]))
	if err != nil || pipeline == nil {
		return err
	}
	known, err := stagesOf(ctx, pipeline.ID)
	if err != nil {
		return err
	}
	stage := contract.FirstActive(known, contract.Open)
	if stage == nil {
		return nil
	}
	draft.Values[mapping.PipelineField], draft.Values[mapping.StageField] = pipeline.ID, stage.ID
	enter(&mapping, draft)
	return nil
}

func enter(mapping *contract.Mapping, draft *record.Draft) {
	if draft.Entity.Field(mapping.EnteredAtField) != nil && draft.Values[mapping.EnteredAtField] == nil {
		draft.Values[mapping.EnteredAtField] = clock.Micros(clock.Now())
	}
}

func initialPipeline(ctx context.Context, recordType, pipelineID string) (*contract.Pipeline, error) {
	if pipelineID != "" {
		if pipeline, err := pipelineByID(ctx, pipelineID); err != nil || pipeline != nil {
			return pipeline, err
		}
	} else if pipeline, err := defaultPipeline(ctx, recordType); err != nil || pipeline != nil {
		return pipeline, err
	}
	if err := ensurePipeline(access.With(ctx, access.System()), recordType); err != nil {
		return nil, err
	}
	return defaultPipeline(ctx, recordType)
}

package deals

import (
	"context"
	"encoding/json"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
)

const (
	rottingTrigger = "time.deal_rotting"
	fromStage      = "from_stage_id"
	toStage        = "to_stage_id"
)

func stageIn(content json.RawMessage, side string) string {
	var written map[string]json.RawMessage
	var stage workflow.Ref
	if json.Unmarshal(content, &written) == nil {
		_ = json.Unmarshal(written[side], &stage)
	}
	return stage.ID
}

func identifiers(keys ...string) map[string]any {
	properties := map[string]any{}
	for _, key := range keys {
		properties[key] = map[string]any{"type": "string", "format": "uuid"}
	}
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
}

var stageTrigger = &automation.Trigger{
	Key: stageEvent, Label: "Oportunidade mudou de etapa",
	Description: "A deal moved to another stage; `from_stage_id` and `to_stage_id` narrow the change",
	Options:     identifiers(fromStage, toStage),
	Supports:    automation.Of(kind),
	Listens:     func(event string) bool { return event == stageEvent },
	Candidates: func(_ context.Context, event *change.Event) ([]automation.Candidate, error) {
		if event.Record == nil {
			return nil, nil
		}
		moment := automation.MomentOf(stageEvent, event)
		moment.Changed, moment.Previous = automation.StageChange(event.Payload)
		return []automation.Candidate{{Record: *event.Record, Moment: moment}}, nil
	},
	Accepts: func(spec *automation.TriggerSpec, candidate *automation.Candidate) bool {
		for key, side := range map[string]string{fromStage: "from", toStage: "to"} {
			if wanted := spec.Text(key); wanted != "" && wanted != stageIn(candidate.Moment.Payload, side) {
				return false
			}
		}
		return true
	},
	References: func(spec *automation.TriggerSpec) (found []automation.SpecReference) {
		for _, key := range []string{fromStage, toStage} {
			if id := spec.Text(key); id != "" {
				found = append(found, automation.SpecReference{Path: "trigger." + key, Kind: workflow.Stages, ID: id})
			}
		}
		return found
	},
}

var (
	wonTrigger  = automation.OnRecordEvent(deals.Won, "Oportunidade ganha", "A deal was won", automation.Of(kind))
	lostTrigger = automation.OnRecordEvent(deals.Lost, "Oportunidade perdida", "A deal was lost", automation.Of(kind))
)

func rottingPlan(_ context.Context, spec *automation.TriggerSpec) (*automation.Plan, fault.Problems) {
	if problems := rottingOptions(spec); len(problems) > 0 {
		return nil, problems
	}
	return &automation.Plan{Due: &automation.Due{Field: workflow.RottingAtField, KeyField: workflow.EnteredColumn}}, nil
}

func rottingOptions(spec *automation.TriggerSpec) (problems fault.Problems) {
	for key := range spec.Options {
		problems.Check("trigger."+key, "is not an option of this trigger")
	}
	fields.SortProblems(problems)
	return problems
}

var rottingTime = &automation.Trigger{
	Key: rottingTrigger, Label: "Negócio parado na etapa", TimeBased: true,
	Description: "Runs once per stage entry when an open deal stays in a stage longer than the stage's `rotting_days`; stages without a limit never fire, and a new run only happens after the deal enters a stage again",
	Supports:    automation.Of(kind),
	Listens:     func(string) bool { return false },
	Candidates:  func(context.Context, *change.Event) ([]automation.Candidate, error) { return nil, nil },
	Check: func(spec *automation.TriggerSpec, set *fields.Set) fault.Problems {
		problems := rottingOptions(spec)
		for _, key := range []string{workflow.RottingAtField, workflow.EnteredColumn} {
			if set.Active(key) == nil {
				problems.Check("trigger.type", "is not available (it needs the field "+key+")")
			}
		}
		return problems
	},
	Filters: func(*automation.TriggerSpec) []automation.RecordFilter {
		return []automation.RecordFilter{{Path: "trigger", Filter: query.Where(workflow.RottingAtField, "is_not_empty", nil)}}
	},
}

var rottingPlanner = &automation.TimePlanner{
	Trigger: rottingTrigger, Plan: rottingPlan,
	CatchUp: &automation.CatchUp{Types: []string{kind}, Event: workflow.RottingTightened, EventKey: tightenedStage, Filter: workflow.CatchUpFilter},
}

func tightenedStage(event *change.Event) string {
	var written struct {
		StageID string `json:"stage_id"`
	}
	_ = json.Unmarshal(event.Payload, &written)
	return written.StageID
}

var moveAction = &automation.Action{
	Key: automation.MoveStage, Label: "Mover etapa",
	Description: "Moves the deal to a stage (stage requirements and lost reasons still apply)",
	Config: map[string]any{
		"type": "object", "properties": map[string]any{stageField: map[string]any{"type": "string", "format": "uuid"}}, "required": []string{stageField}, "additionalProperties": false,
	},
	Supports:    automation.Of(kind),
	Permissions: func(*record.Entity, map[string]any) []access.Permission { return []access.Permission{crm.UpdateDeals} },
	RetrySafe:   func(map[string]any) bool { return true },
	Check: func(ctx context.Context, validation *automation.Validation, config map[string]any) error {
		validation.OnlyKeys(config, stageField)
		id := automation.Text(config, stageField)
		if id == "" {
			validation.Problem(stageField, "is required")
			return nil
		}
		return validation.Reference(ctx, stageField, workflow.Stages, id)
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		id := automation.Text(config, stageField)
		if id == "" {
			return nil, fault.New(fault.Validation, "", "stage_id is required")
		}
		if _, err := moveToStage(ctx, step.Record.ID, moveRequest{StageID: id}); err != nil {
			return nil, err
		}
		return map[string]any{stageField: id}, nil
	},
}

type moveInput struct {
	ID string `json:"id"`
	moveRequest
}

type movePipelineInput struct {
	ID string `json:"id"`
	movePipelineRequest
}

var operations = []any{
	module.Handle(module.Operation[moveInput, record.Values]{Key: "deals.move_stage"}, module.Spec{
		Description: "Move a deal to a stage (a won/lost stage wins/loses it): { id, stage_id, lost_reason_id?, lost_reason_note?, fields? }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input moveInput) (record.Values, error) {
		return moveToStage(ctx, input.ID, input.moveRequest)
	}),
	module.Handle(module.Operation[movePipelineInput, record.Values]{Key: "deals.move_pipeline"}, module.Spec{
		Description: "Move a deal to another pipeline: { id, pipeline_id, stage_id?, lost_reason_id?, lost_reason_note?, fields? }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input movePipelineInput) (record.Values, error) {
		return moveToPipeline(ctx, input.ID, input.movePipelineRequest)
	}),
}

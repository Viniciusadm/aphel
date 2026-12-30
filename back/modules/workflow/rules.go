package workflow

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/fault"
	"aphel/module"
)

const (
	codeStageNotFound   = "pipeline_stage_not_found"
	codeReasonNotFound  = "lost_reason_not_found"
	codeStageHasRecords = "stage_has_records"
	codeClosingStages   = "closing_stages_required"
	codeDefaultRequired = "default_pipeline_required"
	codeHasRecords      = "pipeline_has_records"
	codePipelineLimit   = "pipeline_limit_reached"
	codeLastReason      = "last_lost_reason"

	mostStages     = 50
	mostPipelines  = 50
	mostReasons    = 100
	longestName    = 140
	mostRequired   = 30
	mostTeams      = 50
	longestRotting = 3650

	invalidPipeline = "invalid pipeline"
	invalidStage    = "invalid stage"
	invalidReason   = "invalid lost reason"
	invalidOrder    = "invalid order"

	canRead access.Permission = "workflow.read"
)

var (
	nameProblem    = fmt.Sprintf("must have between 1 and %d characters", longestName)
	rottingProblem = fmt.Sprintf("must be an integer between 1 and %d or null", longestRotting)
)

func stageMissing() error {
	return fault.New(fault.NotFound, codeStageNotFound, "pipeline stage was not found")
}

func reasonMissing() error {
	return fault.New(fault.NotFound, codeReasonNotFound, "lost reason was not found")
}

func requireReader(ctx context.Context) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if scope.Has(canRead) || scope.Has(access.SettingsManage) {
		return scope, nil
	}
	return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "missing one of the permissions records.read, settings.manage")
}

func tidyName(written string) (string, bool) {
	name := strings.TrimSpace(written)
	return name, name != "" && utf8.RuneCountInString(name) <= longestName
}

func checkName(written string, problems *fault.Problems) string {
	name, ok := tidyName(written)
	if !ok {
		problems.Check("name", nameProblem)
		return ""
	}
	return name
}

func validProbability(written int64) bool { return written >= 0 && written <= 100 }

func validRotting(written int64) bool { return written >= 1 && written <= longestRotting }

func checkProbability(written *int64, problems *fault.Problems) *int {
	if written == nil {
		return nil
	}
	if !validProbability(*written) {
		problems.Check("probability", "must be an integer between 0 and 100")
		return nil
	}
	probability := int(*written)
	return &probability
}

func checkRotting(written *int64, problems *fault.Problems) *int {
	if written == nil {
		return nil
	}
	if !validRotting(*written) {
		problems.Check("rotting_days", rottingProblem)
		return nil
	}
	days := int(*written)
	return &days
}

func usualProbability(kind contract.Kind, mapping *contract.Mapping) int {
	if kind == contract.Done && mapping.Probability {
		return 100
	}
	return 0
}

func tightened(before, after *int) bool {
	return after != nil && (before == nil || *after < *before)
}

func closes(known []contract.PipelineStage, mapping *contract.Mapping) bool {
	return !slices.ContainsFunc(mapping.RequiredKinds, func(kind contract.Kind) bool {
		return !slices.ContainsFunc(known, func(stage contract.PipelineStage) bool { return stage.Active && stage.Kind == kind })
	})
}

func kindNames(kinds []contract.Kind) string {
	names := make([]string, len(kinds))
	for index, kind := range kinds {
		names[index] = string(kind)
	}
	return strings.Join(names, ", ")
}

func checkClosing(known []contract.PipelineStage, mapping *contract.Mapping) error {
	if closes(known, mapping) {
		return nil
	}
	return fault.New(fault.Conflict, codeClosingStages, "a pipeline needs at least one active stage of each kind: "+kindNames(mapping.RequiredKinds))
}

func tidyKeys(written []string) []string {
	keys := []string{}
	for _, key := range written {
		if key = strings.TrimSpace(key); key != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func afterOpen(known []contract.PipelineStage) int {
	for index := len(known) - 1; index >= 0; index-- {
		if known[index].Kind == contract.Open {
			return index + 1
		}
	}
	return 0
}

func parseOrder(written, expected []string) ([]string, error) {
	ordered, seen := make([]string, 0, len(written)), map[string]bool{}
	for _, text := range written {
		if id, ok := clock.ParseID(text); ok && !seen[id] && slices.Contains(expected, id) {
			seen[id] = true
			ordered = append(ordered, id)
		}
	}
	if len(ordered) != len(written) || len(ordered) != len(expected) {
		return nil, wrongOrder()
	}
	return ordered, nil
}

func wrongOrder() error {
	return fault.Field(invalidOrder, "ids", "must list every item exactly once")
}

func mappingOf(ctx context.Context, recordType string) (*contract.Mapping, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	mapping, staged := contract.MappingOf(registry.Find(strings.TrimSpace(recordType)))
	if !staged {
		return nil, fault.Field("invalid record type", "record_type", "must be a record type that moves through stages")
	}
	return &mapping, nil
}

func matches(name string, search *string) bool {
	return search == nil || strings.Contains(strings.ToLower(name), strings.ToLower(strings.TrimSpace(*search)))
}

func pipelineRef(id string) *change.Ref { return &change.Ref{Type: contract.Pipelines, ID: id} }

func stageRef(id string) *change.Ref { return &change.Ref{Type: contract.Stages, ID: id} }

func reasonRef(id string) *change.Ref { return &change.Ref{Type: contract.LostReason, ID: id} }

func idsOf[T any](items []T, id func(*T) string) []string {
	ids := make([]string, len(items))
	for index := range items {
		ids[index] = id(&items[index])
	}
	return ids
}

func stageIDs(known []contract.PipelineStage) []string {
	return idsOf(known, func(stage *contract.PipelineStage) string { return stage.ID })
}

func pipelineIDs(known []contract.Pipeline) []string {
	return idsOf(known, func(pipeline *contract.Pipeline) string { return pipeline.ID })
}

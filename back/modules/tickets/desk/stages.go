package desk

import (
	"context"

	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/record"
)

func StagesOf(ctx context.Context, found ...record.Values) (map[string]workflow.PipelineStage, error) {
	var pipelines []string
	seen := map[string]bool{"": true}
	for _, ticket := range found {
		if id := ID(ticket, "pipeline_id"); !seen[id] {
			seen[id] = true
			pipelines = append(pipelines, id)
		}
	}
	if len(pipelines) == 0 {
		return nil, nil
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	stages, err := catalog.Stages(ctx, pipelines...)
	known := make(map[string]workflow.PipelineStage, len(stages))
	for _, stage := range stages {
		known[stage.ID] = stage
	}
	return known, err
}

func StageOf(ctx context.Context, id string) (*workflow.PipelineStage, []workflow.PipelineStage, error) {
	place, err := workflow.LocationOf(ctx, tickets.Ticket, id)
	if err != nil || place == nil {
		return nil, nil, err
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	stages, err := catalog.Stages(ctx, place.PipelineID)
	for index := range stages {
		if stages[index].ID == place.StageID {
			return &stages[index], stages, err
		}
	}
	return nil, stages, err
}

func Situation(kind workflow.Kind) string {
	if kind == workflow.Done {
		return "resolved"
	}
	return string(kind)
}

func StageNames(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	return catalog.StageNames(ctx, ids)
}

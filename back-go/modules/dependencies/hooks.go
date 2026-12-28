package dependencies

import (
	"context"
	"fmt"

	"aphel/change"
	"aphel/contracts/dependencies"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/record"
)

var guard = &record.Hooks{
	Validating: blockDone,
	Saved:      announceResolved,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, of change.Ref) error {
		return forget(ctx, tx, of)
	},
}

func arrival(ctx context.Context, write *record.Write) (moved *workflow.StageChange, catalog workflow.Catalog, to *workflow.PipelineStage, err error) {
	moved = workflow.ChangeOf(write)
	if moved == nil || moved.To == "" {
		return nil, nil, nil, nil
	}
	if catalog, err = workflow.CatalogOf(ctx); err != nil {
		return nil, nil, nil, err
	}
	to, err = catalog.Stage(ctx, moved.To)
	return moved, catalog, to, err
}

func blockDone(ctx context.Context, _ *database.Tx, write *record.Write) error {
	_, _, to, err := arrival(ctx, write)
	if err != nil || to == nil || to.Kind != workflow.Done {
		return err
	}
	targets, err := targetsOf(ctx, write.Record)
	if err != nil {
		return err
	}
	others := ends(targets, (*dependency).target)
	stages, err := stagesOf(ctx, others)
	if err != nil {
		return err
	}
	open := openAmong(stages, others)
	if open == 0 {
		return nil
	}
	mapping, _ := workflow.MappingOf(write.Entity)
	refusal := fault.Field("records this one depends on are still open", mapping.StageField, fmt.Sprintf("%d record(s) this one depends on must be done first", open))
	refusal.Code = dependencies.CodeOpen
	return refusal
}

func announceResolved(ctx context.Context, tx *database.Tx, write *record.Write) error {
	moved, catalog, to, err := arrival(ctx, write)
	if err != nil || to == nil || to.Kind == workflow.Open {
		return err
	}
	if moved.From != "" {
		from, err := catalog.Stage(ctx, moved.From)
		if err != nil || from != nil && !isOpen(from) {
			return err
		}
	}
	dependents, err := dependentsOf(ctx, write.Record)
	if err != nil || len(dependents) == 0 {
		return err
	}
	open, err := remaining(ctx, dependents, write.Record)
	if err != nil {
		return err
	}
	for index := range dependents {
		of := dependents[index].record()
		if err := change.Publish(ctx, tx, change.Mutation{Record: &of, Type: dependencies.Resolved, Payload: map[string]any{
			"dependency_id": dependents[index].ID, "depends_on": reference(write.Record), "stage_kind": to.Kind, "open_remaining": open[of],
		}}); err != nil {
			return err
		}
	}
	return nil
}

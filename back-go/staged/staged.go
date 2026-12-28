package staged

import (
	"context"
	"fmt"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
)

type Table struct {
	Kind string
}

type columns struct {
	entity   *record.Entity
	mapping  workflow.Mapping
	stage    string
	pipeline string
	entered  string
}

func (t Table) RecordType() string { return t.Kind }

func (t Table) columns(ctx context.Context) (*columns, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	entity, _ := app.Entity(t.Kind)
	mapping, staged := workflow.MappingOf(entity)
	if !staged {
		return nil, fmt.Errorf("%s has no stage mapping", t.Kind)
	}
	stage, pipeline := entity.Field(mapping.StageField), entity.Field(mapping.PipelineField)
	if stage == nil || pipeline == nil {
		return nil, fmt.Errorf("%s has no stage or pipeline field", t.Kind)
	}
	found := &columns{entity: entity, mapping: mapping, stage: stage.StoredIn(), pipeline: pipeline.StoredIn()}
	if entered := entity.Field(mapping.EnteredAtField); entered != nil {
		found.entered = entered.StoredIn()
	}
	return found, nil
}

func (c *columns) deleted() string {
	if c.entity.DeletedColumn == "" {
		return "FALSE"
	}
	return "r." + database.Quote(c.entity.DeletedColumn) + " IS NOT NULL"
}

func (c *columns) from() string { return " FROM " + database.Quote(c.entity.Table) + " r WHERE " }

func (t Table) Counts(ctx context.Context, stages []workflow.PipelineStage) (map[string]int, error) {
	registry, err := module.Registry(ctx)
	if err != nil || len(stages) == 0 {
		return nil, err
	}
	entity, err := registry.Require(t.Kind)
	if err != nil {
		return nil, err
	}
	known, err := t.columns(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(entity.Read)
	if err != nil {
		return nil, nil
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil || set.Active(known.mapping.StageField) == nil || set.Active(known.mapping.PipelineField) == nil {
		return nil, err
	}
	query := database.NewStatement("SELECT " + database.Column("r", known.stage) + ", COUNT(*)" + known.from() + database.Column("r", known.pipeline) + " IN ").
		AddList(pipelinesOf(stages)).Add(" AND ")
	entity.Live(query, scope, visible, "r")
	return Counted(ctx, query.Add(" GROUP BY "+database.Column("r", known.stage)))
}

func pipelinesOf(stages []workflow.PipelineStage) (ids []string) {
	seen := map[string]bool{}
	for _, stage := range stages {
		if !seen[stage.PipelineID] {
			seen[stage.PipelineID] = true
			ids = append(ids, stage.PipelineID)
		}
	}
	return ids
}

func Counted(ctx context.Context, query *database.Statement) (map[string]int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	_, err = database.Select(ctx, db, func(row database.Row) (none struct{}, err error) {
		var stage *string
		var count int
		if err := row.Scan(&stage, &count); err != nil || stage == nil {
			return none, err
		}
		counts[*stage] = count
		return none, nil
	}, query)
	return counts, err
}

func UsageIn(ctx context.Context, query *database.Statement) (map[string]workflow.Usage, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	usage := map[string]workflow.Usage{}
	_, err = database.Select(ctx, db, func(row database.Row) (none struct{}, err error) {
		var stage *string
		var found workflow.Usage
		if err := row.Scan(&stage, &found.Total, &found.Active); err != nil {
			return none, err
		}
		if stage == nil {
			stage = new(string)
		}
		usage[*stage] = found
		return none, nil
	}, query)
	return usage, err
}

func (t Table) Usage(ctx context.Context, pipelineID string, stageIDs []string) (map[string]workflow.Usage, error) {
	known, err := t.columns(ctx)
	if err != nil || pipelineID == "" && len(stageIDs) == 0 {
		return nil, err
	}
	stage := database.Column("r", known.stage)
	query := database.NewStatement("SELECT " + stage + ", COUNT(*), CAST(SUM(NOT " + known.deleted() + ") AS UNSIGNED)" + known.from())
	if pipelineID != "" {
		query.Add(database.Column("r", known.pipeline)+" = ?", pipelineID)
	} else {
		query.Add(stage + " IN ").AddList(stageIDs)
	}
	return UsageIn(ctx, query.Add(" GROUP BY "+stage))
}

func (t Table) Location(ctx context.Context, id string) (*workflow.Location, error) {
	known, err := t.columns(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (found [2]*string, err error) {
		return found, row.Scan(&found[0], &found[1])
	}, "SELECT "+database.Column("r", known.pipeline)+", "+database.Column("r", known.stage)+known.from()+"r.id = ? AND NOT ("+known.deleted()+")", id)
	if err != nil || found == nil || found[0] == nil || found[1] == nil {
		return nil, err
	}
	return &workflow.Location{PipelineID: *found[0], StageID: *found[1]}, nil
}

type held struct {
	id      string
	deleted bool
}

func (t Table) Move(ctx context.Context, tx *database.Tx, movement workflow.Movement) (int, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return 0, err
	}
	known, err := t.columns(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := database.All(ctx, tx, func(row database.Row) (found held, err error) {
		return found, row.Scan(&found.id, &found.deleted)
	}, "SELECT r.id, "+known.deleted()+known.from()+database.Column("r", known.stage)+" = ? ORDER BY r.id FOR UPDATE", movement.From.ID)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	now := clock.Now()
	if err := known.move(ctx, tx, movement, now); err != nil {
		return 0, err
	}
	for _, row := range rows {
		if row.deleted {
			continue
		}
		if err := announce(ctx, tx, known.entity, row.id, movement, now); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

func (c *columns) move(ctx context.Context, tx *database.Tx, movement workflow.Movement, now time.Time) error {
	query := database.NewStatement("UPDATE "+database.Quote(c.entity.Table)+" SET "+database.Quote(c.stage)+" = ?, "+database.Quote(c.pipeline)+" = ?, updated_at = ?",
		movement.To.ID, movement.TargetPipeline, now)
	if c.entered != "" {
		query.Add(", "+database.Quote(c.entered)+" = ?", now)
	}
	_, err := database.Run(ctx, tx, query.Add(" WHERE "+database.Quote(c.stage)+" = ?", movement.From.ID))
	return err
}

func announce(ctx context.Context, tx *database.Tx, entity *record.Entity, id string, movement workflow.Movement, now time.Time) error {
	subject := entity.Ref(id)
	moved := change.Mutation{Record: &subject, Type: entity.Events("stage_changed"), Payload: map[string]any{
		"from": movement.From, "to": movement.To, "stage_entered_at": clock.Micros(now),
	}}
	if err := change.Record(ctx, tx, moved); err != nil || movement.Pipelines == nil {
		return err
	}
	return change.Publish(ctx, tx, change.Mutation{Record: &subject, Type: entity.Events("pipeline_changed"), Payload: map[string]any{
		"from": movement.Pipelines[0], "to": movement.Pipelines[1], "from_stage": movement.From, "to_stage": movement.To,
	}})
}

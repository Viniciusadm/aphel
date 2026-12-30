package objects

import (
	"context"

	"aphel/access"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/objects"
	"aphel/staged"
	"aphel/tenant"
)

const (
	stagedKind = "objects.staged_records"
	stageKey   = "stage"

	stagedObjects = "o.module_key IS NULL AND JSON_CONTAINS_PATH(o.entity_definition, 'one', '$.traits.\"workflow.staged\"')"
	stagedFields  = " JOIN field_definitions f ON f.id = v.field_id AND f.is_system = FALSE AND f.`key` = '" + stageKey + "'" +
		" JOIN custom_objects o ON f.record_type = CONCAT('custom.', o.`key`) COLLATE utf8mb4_unicode_ci"
	stagedValues = " FROM custom_field_values v" + stagedFields +
		" JOIN custom_records r ON r.id = v.record_id AND r.object_id = o.id WHERE " + stagedObjects
)

type stagedRecords struct{}

var _ workflow.Source = stagedRecords{}

func (stagedRecords) RecordType() string { return stagedKind }

func (s stagedRecords) Counts(ctx context.Context, stages []workflow.PipelineStage) (map[string]int, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(stages))
	for index := range stages {
		ids[index] = stages[index].ID
	}
	total := map[string]int{}
	for _, entity := range registry.With(workflow.Staged) {
		if mapping, _ := workflow.MappingOf(entity); entity.Partition == nil || entity.Table != objects.RecordsTable || mapping.StageField != stageKey {
			continue
		}
		visible, err := scope.Visible(entity.Read)
		if err != nil {
			continue
		}
		set, err := fields.VisibleTo(ctx, scope, entity)
		if err != nil {
			return nil, err
		}
		stage := set.Active(stageKey)
		if stage == nil {
			continue
		}
		query := database.NewStatement("SELECT v.value_text, COUNT(*) FROM custom_records r JOIN custom_field_values v ON v.record_id = r.id AND v.field_id = ? WHERE v.value_text IN ", stage.Definition.ID).
			AddList(ids).Add(" AND ")
		entity.Live(query, scope, visible, "r")
		counts, err := staged.Counted(ctx, query.Add(" GROUP BY v.value_text"))
		if err != nil {
			return nil, err
		}
		for stageID, count := range counts {
			total[stageID] += count
		}
	}
	return total, nil
}

func (stagedRecords) Usage(ctx context.Context, _ string, stageIDs []string) (map[string]workflow.Usage, error) {
	if len(stageIDs) == 0 {
		return nil, nil
	}
	return staged.UsageIn(ctx, database.NewStatement("SELECT v.value_text, COUNT(*), CAST(SUM(r.deleted_at IS NULL) AS UNSIGNED)"+stagedValues+" AND v.value_text IN ").
		AddList(stageIDs).Add(" GROUP BY v.value_text"))
}

func (stagedRecords) Location(ctx context.Context, id string) (*workflow.Location, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found workflow.Location, err error) {
		return found, row.Scan(&found.PipelineID, &found.StageID)
	}, "SELECT s.pipeline_id, s.id"+
		" FROM custom_field_values v"+stagedFields+" JOIN custom_records r ON r.id = v.record_id AND r.object_id = o.id"+
		" JOIN workflow_stages s ON s.id = v.value_text WHERE "+stagedObjects+" AND r.deleted_at IS NULL AND r.id = ?", id)
}

func (stagedRecords) Move(ctx context.Context, tx *database.Tx, movement workflow.Movement) (int, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return 0, err
	}
	moved, err := database.Exec(ctx, tx, "UPDATE custom_field_values v"+stagedFields+" SET v.value_text = ? WHERE "+stagedObjects+" AND v.value_text = ?",
		movement.To.ID, movement.From.ID)
	return int(moved), err
}

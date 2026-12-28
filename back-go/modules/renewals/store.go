package renewals

import (
	"context"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/record"
	sqltable "aphel/table"
	"aphel/tenant"
)

var table = sqltable.New[settings]("pipeline_renewal_settings")

func saved(ctx context.Context, condition string, arguments ...any) ([]settings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := table.Select(ctx, db, condition+" ORDER BY pipeline_id", arguments...)
	for index := range found {
		found[index].Configured = true
	}
	return append([]settings{}, found...), err
}

func find(ctx context.Context, pipelineID string) (*settings, error) {
	found, err := saved(ctx, "WHERE pipeline_id = ?", pipelineID)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func enabled(ctx context.Context) ([]settings, error) { return saved(ctx, "WHERE is_enabled = TRUE") }

func (s *settings) save(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO pipeline_renewal_settings (pipeline_id, is_enabled, days_before, target_pipeline_id, target_stage_id,
title_prefix, owner_mode, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE is_enabled = VALUES(is_enabled), days_before = VALUES(days_before), target_pipeline_id = VALUES(target_pipeline_id),
target_stage_id = VALUES(target_stage_id), title_prefix = VALUES(title_prefix), owner_mode = VALUES(owner_mode), updated_by = VALUES(updated_by),
updated_at = VALUES(updated_at)`,
		s.PipelineID, s.Enabled, s.DaysBefore, s.TargetPipelineID, s.TargetStageID, s.Prefix, string(s.Owner), s.UpdatedBy, s.CreatedAt, s.UpdatedAt)
	return err
}

func processed(ctx context.Context, ids []string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT original_deal_id FROM deal_renewals WHERE original_deal_id IN ").AddList(ids))
}

func markRenewed(ctx context.Context, tx *database.Tx, original, renewal string, now clock.Moment) (bool, error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO deal_renewals (original_deal_id, renewal_deal_id, created_at) VALUES (?, ?, ?)", original, renewal, now)
	return added == 1, err
}

func forget(ctx context.Context, tx *database.Tx, kind, id string) error {
	if kind == workflow.Pipelines {
		_, err := database.Exec(ctx, tx, "DELETE FROM pipeline_renewal_settings WHERE pipeline_id = ? OR target_pipeline_id = ?", id, id)
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM pipeline_renewal_settings WHERE target_stage_id = ?", id)
	return err
}

var purged = &record.Hooks{
	Types: []string{crm.Deal},
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		if _, err := database.Exec(ctx, tx, "DELETE FROM deal_renewals WHERE original_deal_id = ?", subject.ID); err != nil {
			return err
		}
		_, err := database.Exec(ctx, tx, "UPDATE deal_renewals SET renewal_deal_id = NULL WHERE renewal_deal_id = ?", subject.ID)
		return err
	},
}

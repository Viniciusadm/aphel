package sla

import (
	"context"

	"aphel/change"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

var (
	policyTable = table.New[policy]("sla_policies")
	clockTable  = table.New[runningClock]("sla_clocks")
)

const ofRecord = "WHERE record_type = ? AND record_id = ?"

func selectPolicies(ctx context.Context, rest string, arguments ...any) ([]policy, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return policyTable.Select(ctx, db, rest, arguments...)
}

func activePolicies(ctx context.Context, tx *database.Tx, kind string) ([]policy, error) {
	return policyTable.Select(ctx, tx, "WHERE record_type = ? AND is_active = TRUE ORDER BY position, name", kind)
}

func findPolicy(ctx context.Context, id string) (*policy, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return policyTable.Find(ctx, db, id)
}

func counted(ctx context.Context, statement string, arguments ...any) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	count, err := database.First(ctx, db, database.Value[int], statement, arguments...)
	if count == nil {
		return 0, err
	}
	return *count, err
}

func countPolicies(ctx context.Context) (int, error) {
	return counted(ctx, "SELECT COUNT(*) FROM sla_policies")
}

func nameTaken(ctx context.Context, name, except string) (bool, error) {
	known, err := counted(ctx, "SELECT COUNT(*) FROM sla_policies WHERE name = ? AND id <> ?", name, except)
	return known > 0, err
}

func selectClocks(ctx context.Context, rest string, arguments ...any) ([]runningClock, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return clockTable.Select(ctx, db, rest, arguments...)
}

func clocksOf(ctx context.Context, subject change.Ref) ([]runningClock, error) {
	return selectClocks(ctx, ofRecord+" ORDER BY metric", subject.Type, subject.ID)
}

func lockClocks(ctx context.Context, tx *database.Tx, subject change.Ref) ([]runningClock, error) {
	return clockTable.Select(ctx, tx, ofRecord+" ORDER BY metric FOR UPDATE", subject.Type, subject.ID)
}

func dueClocks(ctx context.Context, limit int) ([]runningClock, error) {
	return selectClocks(ctx, "WHERE state = 'running' AND level <> 'breached' ORDER BY due_at LIMIT ?", limit)
}

func openClocks(ctx context.Context, kind string, limit int) ([]runningClock, error) {
	return selectClocks(ctx, "WHERE record_type = ? AND completed_at IS NULL AND state IN ('running', 'paused', 'breached') ORDER BY due_at LIMIT ?", kind, limit)
}

func forgetClocks(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM sla_clocks "+ofRecord, subject.Type, subject.ID)
	return err
}

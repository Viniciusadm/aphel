package privacy

import (
	"context"
	"time"

	"aphel/access"
	"aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/record"
	"aphel/table"
	"aphel/tenant"
)

var (
	policies = table.New[policy]("retention_policies")
	runs     = table.New[retentionRun]("retention_runs")
)

func everyPolicy(ctx context.Context) ([]policy, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return policies.Select(ctx, db, "ORDER BY created_at, id")
}

func findPolicy(ctx context.Context, id string) (*policy, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return policies.Find(ctx, db, id)
}

func countPolicies(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	count, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM retention_policies")
	if err != nil {
		return 0, err
	}
	return *count, nil
}

func (p *policy) savePreview(ctx context.Context, affected int64, now time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE retention_policies SET previewed_count = ?, previewed_at = ? WHERE id = ?", affected, now, p.ID)
	return err
}

func (p *policy) markRun(ctx context.Context, tx *database.Tx, now time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE retention_policies SET last_run_at = ? WHERE id = ?", now, p.ID)
	return err
}

func findRun(ctx context.Context, id string) (*retentionRun, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return runs.Find(ctx, db, id)
}

func listRuns(ctx context.Context, policyID string, page httpapi.Page) ([]shownRun, int, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	filter := database.NewStatement("WHERE TRUE")
	if policyID != "" {
		filter.Add(" AND policy_id = ?", policyID)
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM retention_runs ").Append(filter))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := runs.Where(ctx, db, filter.Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	shown := make([]shownRun, len(found))
	for index := range found {
		shown[index] = found[index].shown()
	}
	return shown, *total, err
}

func staleRuns(ctx context.Context, before time.Time) ([]retentionRun, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return runs.Select(ctx, db, "WHERE status IN ('queued', 'running') AND COALESCE(heartbeat_at, started_at, created_at) < ? ORDER BY created_at", before)
}

func unfinished(ctx context.Context, policyID string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[int], "SELECT 1 FROM retention_runs WHERE policy_id = ? AND status IN ('queued', 'running') LIMIT 1", policyID)
	return found != nil, err
}

func (r *retentionRun) touch(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "UPDATE retention_runs SET heartbeat_at = UTC_TIMESTAMP(6) WHERE id = ?", r.ID)
	return err
}

var logs = map[action]string{
	purgeAuditLogs:      "audit_logs WHERE occurred_at < ?",
	purgeSecurityEvents: "security_events WHERE occurred_at < ?",
	purgeDomainEvents:   "domain_events WHERE occurred_at < ? AND dispatched_at IS NOT NULL",
}

func purgeLogs(ctx context.Context, wanted action, threshold time.Time) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return database.Exec(ctx, db, "DELETE FROM "+logs[wanted]+" ORDER BY occurred_at LIMIT ?", threshold, logsAtOnce)
}

func addCandidates(ctx context.Context, s *database.Statement, wanted action, entity *record.Entity, threshold time.Time) error {
	if !retainable(entity) {
		return fault.New(fault.Validation, "retention_not_supported", "this record type cannot be archived")
	}
	s.Add(" FROM " + database.Quote(entity.Table) + " r WHERE " + database.Column("r", entity.DeletedColumn) + " IS NULL")
	entity.Parted(s, "r")
	archived := database.Column("r", entity.ArchivedColumn)
	if wanted == purgeArchived {
		s.Add(" AND "+archived+" IS NOT NULL AND "+archived+" < ?", threshold)
		return nil
	}
	s.Add(" AND "+archived+" IS NULL AND r.updated_at < ?", threshold)
	recent, err := privacy.RecencyFields(entity)
	if err != nil {
		return err
	}
	for _, key := range recent {
		known := entity.Field(key)
		if known == nil {
			return fault.New(fault.Configuration, "", "unknown retention recency field")
		}
		column := database.Column("r", known.StoredIn())
		s.Add(" AND ("+column+" IS NULL OR "+column+" < ?)", threshold)
	}
	sources, err := available(ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if source.Inactive != nil {
			if err := source.Inactive(ctx, s, entity.Type, threshold); err != nil {
				return err
			}
		}
	}
	return nil
}

func candidates(ctx context.Context, wanted action, entity *record.Entity, threshold time.Time) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT r.id")
	if err := addCandidates(ctx, s, wanted, entity, threshold); err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], s.Add(" ORDER BY r.updated_at, r.id LIMIT ?", recordsAtOnce))
}

func addOrphans(ctx context.Context, q database.Querier, s *database.Statement, threshold time.Time) error {
	references, err := files.ExistingReferences(ctx, q)
	if err != nil {
		return err
	}
	s.Add(" FROM files f WHERE f.created_at < ? AND "+files.Unreferenced(references, "f"), threshold)
	return nil
}

func orphanFiles(ctx context.Context, threshold time.Time) ([]*files.File, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT f.id, f.storage_key")
	if err := addOrphans(ctx, db, s, threshold); err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scanFile, s.Add(" ORDER BY f.created_at LIMIT ?", recordsAtOnce))
}

func countCandidates(ctx context.Context, wanted action, entity *record.Entity, threshold time.Time) (int64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	s := database.NewStatement("SELECT COUNT(*)")
	switch {
	case wanted.aboutRecords():
		err = addCandidates(ctx, s, wanted, entity, threshold)
	case wanted == purgeOrphanFiles:
		err = addOrphans(ctx, db, s, threshold)
	default:
		s.Add(" FROM "+logs[wanted], threshold)
	}
	if err != nil {
		return 0, err
	}
	count, err := database.SelectFirst(ctx, db, database.Value[int64], s)
	if err != nil {
		return 0, err
	}
	return *count, nil
}
